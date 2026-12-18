package lint

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// linter orchestrates rule checking across the spec tree.
type linter struct {
	opts    Options
	ruleSet map[string]checker
	// markers is the merge-conflict-marker precondition gate. It is kept out
	// of ruleSet on purpose: LintWithResult runs it before every rule and
	// fixer, regardless of --rules/--ignore, and stops there when it finds
	// anything (cli/spec/lint#req:merge-conflict-markers-gate-precedes-rules).
	markers checker
}

// checker is the interface for individual rule implementations.
type checker interface {
	check(specRoot string) ([]Violation, error)
	name() string
	severity() string
}

const checkerConcurrentMutationAttempts = 3

// checkWithTransientRemovalRetry restarts a read-only checker when a path
// disappears between directory enumeration and inspection. Atomic writers
// create exactly that short ENOENT window. Each retry starts the checker from
// scratch so partial findings are never combined across filesystem snapshots;
// persistent disappearance and every other error still fail closed.
func checkWithTransientRemovalRetry(c checker, specRoot string) ([]Violation, error) {
	attempts := 0
	for {
		violations, err := c.check(specRoot)
		attempts++
		if err == nil || !errors.Is(err, os.ErrNotExist) || attempts == checkerConcurrentMutationAttempts {
			return violations, err
		}
	}
}

// fixer is an optional interface that checkers may implement to support
// `specscore spec lint --fix`. A fixer mutates the spec tree to resolve
// the violations it would otherwise report. Fixes must be idempotent.
type fixer interface {
	fix(specRoot string) error
}

// planOwnedChecker is implemented by every checker whose check()/fix() reads
// or writes the Plan namespace — either the local spec/plans mirror under
// specRoot, or an externally-routed opts.PlansDir. It is the ONE place that
// decides "Plan-owned" (repo-config#req:plan-route-required / finding 2 of
// the PR #199 adversarial re-review, which found that oq-section,
// format-field and footer-format-mirror had been left out of the ad hoc
// per-checker if/else blocks this interface replaces): routeErrorChecker
// returns a strict no-op replacement — one that never reads or writes
// spec/plans, physical or externally routed — for registerPlanOwned to
// install instead when Plan routing is configured but broken.
//
// A NEW Plan-related checker must implement this interface and be
// registered via registerPlanOwned (not the bare registerChecker) to be
// protected the same way. Forgetting either half is exactly the gap the
// guard test in plan_owned_guard_test.go closes: it runs EVERY checker this
// linter ever registers against a broken-route fixture seeded with a stale
// local spec/plans/README.md (missing OQ section, missing format field,
// missing footer) and asserts the only finding is plan-route-unresolved, in
// both read-only and --fix modes, with the file byte-identical afterward —
// so a rule that reads spec/plans without going through this path fails the
// guard regardless of how it got wired into newLinter.
type planOwnedChecker interface {
	checker
	routeErrorChecker() checker
}

// registerPlanOwned registers a Plan-owned checker: c itself when routing is
// fine (routeBroken false), or c.routeErrorChecker()'s strict no-op when
// Plan routing is configured but broken. Returns whichever checker was
// actually registered, so a caller that also needs to register the same
// checker instance under a second rule name (oq-section's "oq-not-empty")
// can reuse the one that was actually wired in rather than risk
// re-registering the wrong (real vs. no-op) instance under that second name.
func (l *linter) registerPlanOwned(c planOwnedChecker, routeBroken bool) checker {
	var registered checker = c
	if routeBroken {
		registered = c.routeErrorChecker()
	}
	l.registerChecker(registered)
	return registered
}

// fixTargeter is an optional interface a fixer may implement to declare the
// `--fix=<target>` action names it answers to, when those differ from the rule
// names it is registered under (e.g. the plan checker answers to "no-source",
// not "P-001".."P-005"). Without it, a fixer's targets are its rule names.
type fixTargeter interface {
	fixTargets() []string
}

func newLinter(opts Options) *linter {
	projectRoot := opts.effectiveProjectRoot()
	l := &linter{
		opts:    opts,
		ruleSet: make(map[string]checker),
	}

	// routeBroken means Plan routing is configured for this project but
	// failed to resolve. Every Plan-owned checker below is registered via
	// registerPlanOwned, the ONE place that decides "Plan-owned" — see its
	// doc comment and the planOwnedChecker interface (finding 2 of the PR
	// #199 adversarial re-review). Each such checker is switched to its
	// "route error" construction, a strict no-op that never reads or writes
	// the local spec/plans tree — see finding 1 / repo-config#req:plan-route-required
	// and plan_route_error.go, whose checker is registered unconditionally
	// below and is the only one of this group that actually emits, naming
	// opts.PlanRouteError.
	routeBroken := opts.PlanRouteError != ""
	l.markers = newMergeConflictMarkerChecker(projectRoot, opts.PlansDir, routeBroken)

	l.registerPlanOwned(newReadmeExistsChecker(opts.PlansDir).(planOwnedChecker), routeBroken)
	oqChecker := l.registerPlanOwned(newOQSectionChecker(projectRoot, opts.PlansDir).(planOwnedChecker), routeBroken)
	l.ruleSet["oq-not-empty"] = oqChecker
	l.registerChecker(newIndexEntriesChecker())
	l.registerChecker(newConfigScopeChecker(projectRoot))
	l.registerPlanOwned(newPlanHierarchyChecker(opts.PlansDir).(planOwnedChecker), routeBroken)
	l.registerPlanOwned(newPlanROIChecker(opts.PlansDir).(planOwnedChecker), routeBroken)
	l.registerPlanOwned(newPlanIndexChecker(opts.PlansDir), routeBroken)
	l.registerPlanOwned(newFormatFieldChecker(projectRoot, opts.PlansDir).(planOwnedChecker), routeBroken)
	l.registerPlanOwned(newAdherenceFooterChecker(projectRoot, opts.PlansDir).(planOwnedChecker), routeBroken)
	l.registerPlanOwned(newStatusMirrorChecker(projectRoot, opts.PlansDir).(planOwnedChecker), routeBroken)
	l.registerPlanOwned(newFooterFormatMirrorChecker(projectRoot, opts.PlansDir).(planOwnedChecker), routeBroken)
	l.registerChecker(newStudioToolbarChecker(projectRoot))
	l.registerChecker(newDogfoodVersionChecker(opts.CLIVersion, projectRoot))
	l.registerChecker(newImplementsReferenceChecker())
	l.registerChecker(newImplementationMatrixChecker())
	l.registerChecker(newOtherPlatformsChecker())
	l.registerChecker(newLifecycleLockLitterChecker())
	l.registerChecker(newPlanRouteErrorChecker(opts.PlanRouteError))

	// Register idea checker under every idea-* rule name.
	ic := newIdeaChecker()
	ic.fix = opts.fixRequested(ideaRuleNames...)
	for _, n := range ideaRuleNames {
		l.ruleSet[n] = ic
	}

	// Register feature-index checker (feature-index-row-sync).
	l.registerChecker(newFeatureIndexChecker())

	// Register task-index checker (task-index-row-sync) — the flat
	// project-root tasks/README.md board, which lives outside spec/, so it
	// needs projectRoot rather than deriving everything from specRoot.
	l.registerChecker(newTaskIndexChecker(projectRoot))

	// Register sidekick-seed checker.
	l.registerChecker(newSidekickSeedChecker())

	// Register grade checker under all four grade-* rule IDs (one checker,
	// many rule names; per-rule filtering via Violation.Rule in lint()).
	grc := newGradeChecker(projectRoot)
	for _, n := range gradeRuleNames {
		l.ruleSet[n] = grc
	}

	// Register parked checker under both parked-* rule IDs (one checker,
	// two rule names/severities; per-violation filtering via Violation.Rule).
	pkc := newParkedChecker(projectRoot)
	for _, n := range parkedRuleNames {
		l.ruleSet[n] = pkc
	}

	// Register plan-rules checker under all rule IDs (P-001..P-007).
	// The single checker emits violations for all rules; deduping by
	// pointer identity in lint() ensures it runs once per pass.
	var pc *planRulesChecker
	if routeBroken {
		pc = newPlanRulesCheckerRouteError()
	} else {
		pc = newPlanRulesChecker(opts.PlansDir)
		pc.fixNoSource = slices.Contains(opts.FixTargets, FixTargetNoSource)
		pc.fixP007 = opts.fixRequested("P-007")
		pc.fixP006Legacy = opts.fixRequested("P-006")
		pc.fixP004Legacy = opts.fixRequested("P-004")
	}
	for _, n := range []string{"P-001", "P-002", "P-003", "P-004", "P-005", "P-006", "P-007", "P-008", "P-009", "P-010"} {
		l.ruleSet[n] = pc
	}

	// Register the feature-rules checker (feature-source-ideas-required).
	frc := newFeatureRulesChecker()
	frc.autofix = opts.fixRequested("feature-source-ideas-required")
	l.ruleSet["feature-source-ideas-required"] = frc

	// Register the opt-in storage-layout checker under its rule IDs. It is
	// off unless specscore.yaml sets storage_layout.required: true, or the
	// caller names one of its rules in --rules, or its fix in --fix=. Its fix
	// is opt-in (like no-source): only --fix=feature-storage-layout runs it.
	slc := newStorageLayoutChecker(projectRoot,
		slices.ContainsFunc(opts.Rules, func(n string) bool { return slices.Contains(storageLayoutRuleNames, n) }),
		opts.Fix && slices.Contains(opts.FixTargets, storageLayoutRule))
	for _, n := range storageLayoutRuleNames {
		l.ruleSet[n] = slc
	}

	// Register the opt-in AC-test-coverage checker. It is off unless
	// specscore.yaml sets ac_test_coverage.required: true, or the caller
	// names it in --rules. It reads Plans' Deferred AC Coverage lists, so it
	// is Plan-owned (a no-op under a broken Plan route).
	l.registerPlanOwned(newACTestCoverageChecker(projectRoot, opts.PlansDir,
		slices.Contains(opts.Rules, acTestCoverageRule)), routeBroken)

	// Register the AC-heading-format checker.
	l.registerChecker(newACHeadingFormatChecker())

	// Register OpenFlange and MeaningGraph reference checkers.
	l.registerChecker(newOpenFlangeReferencesChecker(projectRoot, opts.Offline))
	l.registerChecker(newMeaningReferencesChecker(projectRoot, opts.Offline))

	// Register decision-rules checker under all D-* rule IDs.
	dc := newDecisionRulesChecker()
	dc.fixLegacy = opts.fixRequested("D-status-values")
	for _, n := range decisionRuleIDs {
		l.ruleSet[n] = dc
	}

	// Register decision immutability checker.
	dimm := newDecisionImmutabilityChecker()
	for _, n := range decisionImmutabilityRuleIDs {
		l.ruleSet[n] = dimm
	}

	// Register decisions-index checker under all DI-* rule IDs.
	dic := newDecisionsIndexChecker()
	dic.autofix = opts.fixRequested(decisionsIndexRuleIDs...)
	for _, n := range decisionsIndexRuleIDs {
		l.ruleSet[n] = dic
	}

	// Register issue-rules checker under all 15 rule IDs (I-001..I-015).
	// Same pattern as plan-rules: one checker, many rule IDs; per-rule
	// filtering happens via the Violation.Rule field in lint().
	ic2 := newIssueRulesChecker()
	for _, n := range issueRuleIDs {
		l.ruleSet[n] = ic2
	}

	// Register property checker under every property-* rule name.
	prc := newPropertyChecker()
	prc.autofix = opts.fixRequested(propertyRuleNames...)
	for _, n := range propertyRuleNames {
		l.ruleSet[n] = prc
	}

	// Register entity checker under every entity-* rule name.
	ec := newEntityChecker()
	ec.autofix = opts.fixRequested(entityRuleNames...)
	for _, n := range entityRuleNames {
		l.ruleSet[n] = ec
	}

	// Register lesson-rules checker under all rule IDs (L-001..L-004).
	lc := newLessonRulesChecker(projectRoot)
	lc.fixIndex = opts.fixRequested(lessonRuleIDs...)
	for _, n := range lessonRuleIDs {
		l.ruleSet[n] = lc
	}

	// Register rule-rules checker under all rule IDs (R-001..R-011).
	rc := newRuleRulesChecker(projectRoot)
	rc.autofix = opts.fixRequested(ruleRuleIDs...)
	for _, n := range ruleRuleIDs {
		l.ruleSet[n] = rc
	}

	// Register Epic & Effort rules checker under EP-001..EP-005 and EF-001..EF-006.
	efc := newEffortRulesChecker()
	for _, n := range effortRuleIDs {
		l.ruleSet[n] = efc
	}

	// Register custom checkers
	for _, c := range customCheckers {
		l.ruleSet[c.Name()] = &customCheckerAdapter{c}
	}

	return l
}

func (l *linter) registerChecker(c checker) {
	l.ruleSet[c.name()] = c
}

func (l *linter) isRuleEnabled(ruleName string) bool {
	if len(l.opts.Rules) > 0 {
		return slices.Contains(l.opts.Rules, ruleName)
	}

	if len(l.opts.Ignore) > 0 {
		return !slices.Contains(l.opts.Ignore, ruleName)
	}

	return true
}

// fix invokes every enabled checker that implements the fixer interface,
// mutating the spec tree to resolve the violations those checkers report.
// Fix failures are aggregated but do not stop subsequent fixers from running.
// It also collects every Reconciliation reported by a fixer that rewrote a
// derived index row from an artifact file (see reconciler) — this is the
// mechanism that keeps such rewrites loud rather than silent.
func (l *linter) fix() ([]Reconciliation, error) {
	// checker -> the rule names it is registered under.
	ruleNamesByChecker := map[checker][]string{}
	for ruleName, c := range l.ruleSet {
		ruleNamesByChecker[c] = append(ruleNamesByChecker[c], ruleName)
	}
	unscoped := l.opts.fixUnscoped()

	// l.ruleSet is a map, whose iteration order Go randomizes on every run.
	// Some fixers depend on another fixer's output within the SAME pass — the
	// plan-index-sync fixer reads each Plan's **Status:**, which the P-007
	// execution-band-rollup fixer (part of the plan-rules checker) may itself
	// rewrite in this same call. Iterating rule names in sorted order makes
	// which checker runs first deterministic across runs (P-0xx sorts before
	// plan-index-sync ASCII-wise, so the rollup always lands before the index
	// reads it), rather than depending on map-iteration luck.
	sortedRuleNames := make([]string, 0, len(l.ruleSet))
	for ruleName := range l.ruleSet {
		sortedRuleNames = append(sortedRuleNames, ruleName)
	}
	sort.Strings(sortedRuleNames)

	seen := make(map[checker]bool)
	var firstErr error
	var reconciled []Reconciliation
	for _, ruleName := range sortedRuleNames {
		c := l.ruleSet[ruleName]
		if seen[c] {
			continue
		}
		seen[c] = true
		f, ok := c.(fixer)
		if !ok {
			continue
		}
		// Respect --rules / --ignore: at least one rule name must be enabled.
		enabled := false
		for _, ruleName := range ruleNamesByChecker[c] {
			if l.isRuleEnabled(ruleName) {
				enabled = true
				break
			}
		}
		if !enabled {
			continue
		}
		// Respect --fix=<targets>: when the pass is scoped, run only fixers an
		// explicit target names. A fixer's targets default to its rule names,
		// overridden via fixTargeter (e.g. the plan checker -> "no-source").
		if !unscoped {
			targets := ruleNamesByChecker[c]
			if ft, ok := c.(fixTargeter); ok {
				targets = ft.fixTargets()
			}
			inScope := slices.ContainsFunc(targets, func(t string) bool {
				return slices.Contains(l.opts.FixTargets, t)
			})
			if !inScope {
				continue
			}
		}
		if err := f.fix(l.opts.SpecRoot); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("fixer %s: %v", c.name(), err)
		}
		if rc, ok := c.(reconciler); ok {
			reconciled = append(reconciled, rc.takeReconciliations()...)
		}
	}
	return reconciled, firstErr
}

// lint runs all enabled checkers and returns violations.
// A checker runs if any of the rule names it is registered under are
// enabled.  Individual violations are then filtered so only violations
// whose Rule field matches an enabled rule are returned.
func (l *linter) lint() ([]Violation, error) {
	var violations []Violation

	// Deduplicate checkers (the same checker may be registered under
	// multiple rule names).
	seen := make(map[checker]bool)
	for _, c := range l.ruleSet {
		if seen[c] {
			continue
		}
		seen[c] = true

		// Run checker if any of its registered rule names are enabled.
		enabled := false
		for ruleName, rc := range l.ruleSet {
			if rc == c && l.isRuleEnabled(ruleName) {
				enabled = true
				break
			}
		}
		if !enabled {
			continue
		}

		v, err := checkWithTransientRemovalRetry(c, l.opts.SpecRoot)
		if err != nil {
			return nil, fmt.Errorf("checker %s: %v", c.name(), err)
		}

		// Keep only violations whose rule is enabled and which do not target a
		// reserved benchmark-fixture subtree.
		for _, vi := range v {
			if l.isRuleEnabled(vi.Rule) && !isReservedFixturePath(vi.File) {
				violations = append(violations, vi)
			}
		}
	}

	return violations, nil
}

// reservedFeatureSubtree is the name of the per-feature subtree that holds
// benchmark tooling and its committed fixture workspace (questions.jsonl,
// run.sh, testdata/fixture/). Like `_tests`, it lives under a feature directory but is
// not itself a spec artifact, so the structural rules do not apply to it and a
// parent index need not list it (cli/studio/answers#req:benchmark-file,
// #req:exit-gate-fixture-and-sneat).
const reservedFeatureSubtree = "benchmark"

const proposalsFeatureSubtree = "proposals"

func isReservedFeatureChild(name string) bool {
	return name == reservedFeatureSubtree || name == proposalsFeatureSubtree
}

func isFeatureProposalsContainer(relPath string) bool {
	parts := strings.Split(filepath.ToSlash(relPath), "/")
	return len(parts) >= 3 && parts[0] == "features" && parts[len(parts)-1] == proposalsFeatureSubtree
}

// isReservedFixturePath reports whether a spec-root-relative path lives inside a
// per-feature `benchmark/` subtree — the committed benchmark tooling and fixture
// workspace (hand-authored miniature repo checkouts a benchmark runner indexes
// offline). These are not spec artifacts of THIS repo, so the structural rules
// (readme-exists, oq-section, studio-toolbar, status-mirror, …) do not apply.
// The exclusion mirrors the `ideas/seeds` precedent in readme-exists: a
// documented, path-scoped skip for a known non-spec subtree.
func isReservedFixturePath(relPath string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(relPath), "/") {
		if seg == reservedFeatureSubtree {
			return true
		}
	}
	return false
}

// FixTargetNames returns the sorted set of valid `--fix=<target>` action names:
// every fixer-backed rule name (both fixer-interface and check-time fixers) plus
// the opt-in "no-source" action. It excludes the "all" sentinel, which is always
// valid. Used by the CLI to validate `--fix=<targets>` and to render help.
func FixTargetNames() []string {
	set := map[string]bool{FixTargetNoSource: true}

	l := newLinter(Options{})
	ruleNamesByChecker := map[checker][]string{}
	for ruleName, c := range l.ruleSet {
		ruleNamesByChecker[c] = append(ruleNamesByChecker[c], ruleName)
	}
	seen := map[checker]bool{}
	for _, c := range l.ruleSet {
		if seen[c] {
			continue
		}
		seen[c] = true
		if _, ok := c.(fixer); !ok {
			continue
		}
		if ft, ok := c.(fixTargeter); ok {
			for _, n := range ft.fixTargets() {
				set[n] = true
			}
			continue
		}
		for _, n := range ruleNamesByChecker[c] {
			set[n] = true
		}
	}

	// Check-time fixers apply fixes during check() rather than via the fixer
	// interface, so they aren't discoverable by the type assertion above.
	for _, n := range ideaRuleNames {
		set[n] = true
	}
	for _, n := range entityRuleNames {
		set[n] = true
	}

	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ValidateFixTargets rejects any target that is neither the "all" sentinel nor a
// known fix-target name. Empty input is valid (no targets).
func ValidateFixTargets(targets []string) error {
	valid := map[string]bool{FixTargetAll: true}
	for _, n := range FixTargetNames() {
		valid[n] = true
	}
	for _, t := range targets {
		if !valid[t] {
			return fmt.Errorf("unknown --fix target %q (known targets: %s)",
				t, strings.Join(FixTargetNames(), ", "))
		}
	}
	return nil
}

// customCheckerAdapter adapts the public Checker interface to the internal checker interface.
type customCheckerAdapter struct {
	c Checker
}

func (a *customCheckerAdapter) name() string     { return a.c.Name() }
func (a *customCheckerAdapter) severity() string { return a.c.Severity() }
func (a *customCheckerAdapter) check(specRoot string) ([]Violation, error) {
	return a.c.Check(specRoot)
}

// walkSpecDirs returns subdirectory paths under specRoot, skipping hidden dirs
// except .github (whose children are traversed but .github itself is skipped).
func walkSpecDirs(specRoot string, fn func(dirPath, relPath string) error) error {
	return filepath.Walk(specRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		if strings.HasPrefix(info.Name(), ".") {
			if info.Name() == ".github" {
				return nil // traverse children but skip .github itself
			}
			return filepath.SkipDir
		}
		relPath, _ := filepath.Rel(specRoot, path)
		if relPath == "." {
			relPath = filepath.Base(specRoot)
		}
		return fn(path, relPath)
	})
}
