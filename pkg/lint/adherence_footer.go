package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/specscore/specscore-cli/pkg/idea"
	"github.com/specscore/specscore-cli/pkg/plan"
	"github.com/specscore/specscore-cli/pkg/rule"
)

// docTypeTarget describes one document type subject to the adherence-footer
// check. The walk function enumerates the consumer paths defined for that
// Kind by the document types registry.
//
// statusBearing records the Status-concept classification mandated by
// artifact-frontmatter-convention REQ:status-concept-by-type: status-bearing
// types (Idea, Feature, Plan, Task, Decision) MUST mirror their body
// `**Status:**` into frontmatter `status:`; status-less types (the *-index
// READMEs, scenarios, properties, entities) MUST NOT. This per-type flag is the
// single source of truth the status-mirror rule consumes. (Sidekick-seeds are
// also status-bearing but have their own checker and are gated on the
// seed-lifecycle CLI, so they are not represented here.)
type docTypeTarget struct {
	description   string
	url           string
	severity      string
	statusBearing bool
	planArtifact  bool
	planOwned     string
	walk          func(specRoot string, fn func(path string, content []byte)) error
}

// docTypeTargets mirrors the Document-Kind and Index-Kind rows in the
// document types registry at spec/features/README.md. New Document/Index
// Kinds must be added here.
//
// Severity policy during the MVP rollout: feature READMEs stay at "error"
// (pre-existing behavior), new consumer-layer checks ship at "warn" per
// the adherence-footer-and-doc-type-registry Idea's MVP gate, then
// transition to "error" after a cycle of clean runs.
var docTypeTargets = []docTypeTarget{
	{
		description:   "feature README",
		url:           "https://specscore.org/feature-specification",
		severity:      "error",
		statusBearing: true,
		walk:          walkFeatureReadmesExcludingIndex,
	},
	{
		description: "features-index README",
		url:         "https://specscore.org/features-index-specification",
		severity:    "warn",
		walk:        walkFeaturesIndex,
	},
	{
		description:   "Idea file",
		url:           "https://specscore.org/idea-specification",
		severity:      "warn",
		statusBearing: true,
		walk:          walkIdeaFiles,
	},
	{
		description: "plans-index README",
		url:         "https://specscore.org/plans-index-specification",
		severity:    "warn",
		walk:        walkPlansIndex,
		planOwned:   "index",
	},
	{
		description: "ideas-index README",
		url:         "https://specscore.org/ideas-index-specification",
		severity:    "warn",
		walk:        walkIdeasIndex,
	},
	{
		description:   "Plan artifact",
		url:           "https://specscore.org/plan-specification",
		severity:      "warn",
		statusBearing: true,
		planArtifact:  true,
		planOwned:     "artifact",
		walk:          walkPlanArtifacts,
	},
	{
		description:   "Task README",
		url:           "https://specscore.org/task-specification",
		severity:      "warn",
		statusBearing: true,
		planOwned:     "task",
		walk:          walkTaskReadmes,
	},
	{
		description: "Scenario file",
		url:         "https://specscore.org/scenario-specification",
		severity:    "warn",
		walk:        walkScenarioFiles,
	},
	{
		description: "scenarios-index README",
		url:         "https://specscore.org/scenarios-index-specification",
		severity:    "warn",
		walk:        walkScenariosIndexes,
	},
	{
		description:   "Decision file",
		url:           "https://specscore.org/decision-specification",
		severity:      "error",
		statusBearing: true,
		walk:          walkDecisionFiles,
	},
	{
		description: "decisions-index README",
		url:         "https://specscore.org/decisions-index-specification",
		severity:    "warn",
		walk:        walkDecisionsIndex,
	},
	{
		description: "Property file",
		url:         "https://specscore.org/property-specification",
		severity:    "warn",
		walk:        walkPropertyFiles,
	},
	{
		description: "Entity file",
		url:         "https://specscore.org/entity-specification",
		severity:    "warn",
		walk:        walkEntityFiles,
	},
	{
		description:   "Lesson README",
		url:           "https://specscore.org/lesson-specification",
		severity:      "error",
		statusBearing: true,
		walk:          walkLessonReadmes,
	},
	{
		description: "lessons-index README",
		url:         "https://specscore.org/lessons-index-specification",
		severity:    "error",
		walk:        walkLessonsIndex,
	},
	{
		description:   "Rule detail README",
		url:           rule.FormatURL,
		severity:      "error",
		statusBearing: true,
		walk:          walkRuleDetailReadmes,
	},
	{
		description: "rules-index README",
		url:         rule.IndexFormatURL,
		severity:    "error",
		walk:        walkRulesIndex,
	},
}

// adherenceFooterChecker verifies that every SpecsCore document of a
// Document or Index Kind carries the adherence footer URL corresponding
// to its document type, as required by the Adherence Footer feature.
type adherenceFooterChecker struct {
	projectRoot, plansDir string
	// skipPlans excludes every plan-owned docTypeTarget (the plans index,
	// Plan artifacts, embedded task READMEs) from check()/fix() entirely,
	// without ever reading them — set only when Plan routing is configured
	// but failed to resolve (finding 1 / repo-config#req:plan-route-required),
	// so these targets never fall back to the possibly-stale local plans
	// tree the way an empty plansDir normally would (walkDocTarget's
	// plansDir=="" branch). Non-plan-owned targets (Features, Ideas,
	// Decisions, ...) are unaffected.
	skipPlans bool
}

var adherenceFooterURLPattern = regexp.MustCompile(`^https://specscore\.(?:org|md)/[a-z0-9-]+-specification$`)

func newAdherenceFooterChecker(projectRoot ...string) checker {
	var root string
	if len(projectRoot) > 0 {
		root = projectRoot[0]
	}
	var plans string
	if len(projectRoot) > 1 {
		plans = projectRoot[1]
	}
	return &adherenceFooterChecker{projectRoot: root, plansDir: plans}
}

// newAdherenceFooterCheckerSkipPlans returns an adherence-footer checker
// configured for a configured-but-broken Plan route: see skipPlans.
func newAdherenceFooterCheckerSkipPlans(projectRoot string) checker {
	return &adherenceFooterChecker{projectRoot: projectRoot, skipPlans: true}
}

func (c *adherenceFooterChecker) name() string     { return "adherence-footer" }
func (c *adherenceFooterChecker) severity() string { return "error" }

// routeErrorChecker implements planOwnedChecker: see linter.go's
// registerPlanOwned, the ONE place that decides which checker to register
// when Plan routing is configured but broken.
func (c *adherenceFooterChecker) routeErrorChecker() checker {
	return newAdherenceFooterCheckerSkipPlans(c.projectRoot)
}

func (c *adherenceFooterChecker) check(specRoot string) ([]Violation, error) {
	var violations []Violation
	for _, t := range docTypeTargets {
		target := t
		err := walkDocTarget(target, specRoot, c.plansDir, c.skipPlans, func(path string, content []byte) {
			s := string(content)
			if strings.Contains(s, target.url) {
				return
			}
			relPath, _ := filepath.Rel(specRoot, path)
			if legacy := legacyFormatURL(target.url); legacy != target.url && strings.Contains(s, legacy) {
				violations = append(violations, Violation{
					File:     relPath,
					Line:     0,
					Severity: "warning",
					Rule:     "adherence-footer",
					Message:  fmt.Sprintf("adherence footer uses legacy domain %q; migrate to %q (run `specscore spec lint --fix`)", legacy, target.url),
				})
				return
			}
			violations = append(violations, Violation{
				File:     relPath,
				Line:     0,
				Severity: target.severity,
				Rule:     "adherence-footer",
				Message:  fmt.Sprintf("missing required adherence footer: URL %q not found in %s", target.url, target.description),
			})
		})
		if err != nil {
			return nil, err
		}
	}
	return violations, nil
}

// fix enforces a canonical adherence footer per document type.
// If a trailing adherence-footer block exists with a wrong
// https://specscore.md/*-specification URL, the URL is rewritten in-place.
// Otherwise, when the required URL is missing, the canonical footer is
// appended.
func (c *adherenceFooterChecker) fix(specRoot string) error {
	for _, t := range docTypeTargets {
		target := t
		var writeErr error
		err := walkDocTarget(target, specRoot, c.plansDir, c.skipPlans, func(path string, content []byte) {
			if writeErr != nil {
				return
			}
			s := string(content)

			rewritten, replaced := rewriteTrailingAdherenceFooterURL(s, target.url)
			if replaced {
				if rewritten != s {
					if err := writeLintFile(c.projectRoot, specRoot, path, content, []byte(rewritten), 0o644); err != nil {
						writeErr = err
					}
				}
				return
			}

			if strings.Contains(s, target.url) {
				return
			}
			if !strings.HasSuffix(s, "\n") {
				s += "\n"
			}
			s += "\n---\n*This document follows the " + target.url + "*\n"
			if err := writeLintFile(c.projectRoot, specRoot, path, content, []byte(s), 0o644); err != nil {
				writeErr = err
			}
		})
		if err != nil {
			return err
		}
		if writeErr != nil {
			return writeErr
		}
	}
	return nil
}

func rewriteTrailingAdherenceFooterURL(content, targetURL string) (string, bool) {
	body, trailingNewlines := splitTrailingNewlines(content)
	lines := strings.Split(body, "\n")
	if len(lines) < 2 {
		return content, false
	}
	if lines[len(lines)-2] != "---" {
		return content, false
	}

	const prefix = "*This document follows the "
	const suffix = "*"

	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, prefix) || !strings.HasSuffix(last, suffix) {
		return content, false
	}

	currentURL := strings.TrimSuffix(strings.TrimPrefix(last, prefix), suffix)
	if !adherenceFooterURLPattern.MatchString(currentURL) {
		return content, false
	}

	lines[len(lines)-1] = prefix + targetURL + suffix
	return strings.Join(lines, "\n") + trailingNewlines, true
}

func splitTrailingNewlines(s string) (body, trailingNewlines string) {
	i := len(s)
	for i > 0 && s[i-1] == '\n' {
		i--
	}
	return s[:i], s[i:]
}

// walkIdeaFiles invokes fn for every Idea file under specRoot/ideas/*.md,
// skipping README.md (the ideas index) and the archived/ subtree.
func walkIdeaFiles(specRoot string, fn func(path string, content []byte)) error {
	ideasDir := idea.ResolveIdeasDir(specRoot)
	return walkMatchingFiles(ideasDir, func(path string, depth int, name string) bool {
		if depth != 1 {
			return false
		}
		if name == "README.md" {
			return false
		}
		return strings.HasSuffix(name, ".md")
	}, fn)
}

// walkPlansIndex invokes fn for specRoot/plans/README.md if present.
func walkPlansIndex(specRoot string, fn func(path string, content []byte)) error {
	return walkPlansIndexDir(filepath.Join(specRoot, "plans"), fn)
}

func walkPlansIndexDir(plansDir string, fn func(path string, content []byte)) error {
	path := filepath.Join(plansDir, "README.md")
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("plan index must not be a symbolic link: %s", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	fn(path, content)
	return nil
}

// walkIdeasIndex invokes fn for specRoot/ideas/README.md if present.
func walkIdeasIndex(specRoot string, fn func(path string, content []byte)) error {
	path := filepath.Join(idea.ResolveIdeasDir(specRoot), "README.md")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	fn(path, content)
	return nil
}

func walkLessonsIndex(specRoot string, fn func(path string, content []byte)) error {
	path := filepath.Join(specRoot, "lessons", "README.md")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	fn(path, content)
	return nil
}

func walkLessonReadmes(specRoot string, fn func(path string, content []byte)) error {
	root := filepath.Join(specRoot, "lessons")
	return walkMatchingFiles(root, func(path string, depth int, name string) bool {
		if name != "README.md" || depth != 2 {
			return false
		}
		return path != filepath.Join(root, "README.md")
	}, fn)
}

// walkRulesIndex invokes fn for specRoot/rules/README.md if present.
func walkRulesIndex(specRoot string, fn func(path string, content []byte)) error {
	path := filepath.Join(specRoot, "rules", "README.md")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	fn(path, content)
	return nil
}

// walkRuleDetailReadmes invokes fn for every spec/rules/<slug>/README.md,
// excluding the index at spec/rules/README.md — which, unusually, is both the
// index and the primary artifact for every inline rule, and so carries its own
// rules-index URL.
func walkRuleDetailReadmes(specRoot string, fn func(path string, content []byte)) error {
	root := filepath.Join(specRoot, "rules")
	return walkMatchingFiles(root, func(path string, depth int, name string) bool {
		if name != "README.md" || depth != 2 {
			return false
		}
		return path != filepath.Join(root, "README.md")
	}, fn)
}

// walkFeaturesIndex invokes fn for specRoot/features/README.md if present.
// This file is an Index-Kind document (features-index), not a Feature README,
// and is checked against the features-index-specification URL.
func walkFeaturesIndex(specRoot string, fn func(path string, content []byte)) error {
	path := filepath.Join(specRoot, "features", "README.md")
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	fn(path, content)
	return nil
}

// walkFeatureReadmesExcludingIndex walks feature READMEs but skips the root
// spec/features/README.md (which is an Index-Kind document, not a Feature).
// Used by the feature-specification adherence-footer check so the root index
// isn't flagged for missing feature-specification — its footer is
// features-index-specification, handled by walkFeaturesIndex.
func walkFeatureReadmesExcludingIndex(specRoot string, fn func(path string, content []byte)) error {
	rootIndex := filepath.Join(specRoot, "features", "README.md")
	return walkFeatureReadmes(specRoot, func(path string, content []byte) {
		if path == rootIndex {
			return
		}
		fn(path, content)
	})
}

// walkPlanArtifacts invokes fn for every Plan shape the current contract
// supports: a canonical flat spec/plans/<slug>.md artifact and the historical
// directory-form README. Keeping the pair in one walker prevents status- and
// frontmatter rules from silently protecting only the legacy shape.
func walkPlanArtifacts(specRoot string, fn func(path string, content []byte)) error {
	return walkPlanArtifactsDir(filepath.Join(specRoot, "plans"), fn)
}

func walkPlanArtifactsDir(plansDir string, fn func(path string, content []byte)) error {
	if err := walkFlatPlanFilesDir(plansDir, fn); err != nil {
		return err
	}
	return walkPlanReadmesDir(plansDir, fn)
}

// walkFlatPlanFiles invokes fn for direct .md children of spec/plans, except
// README.md (the plans index). Nested markdown belongs to a directory-form
// Plan, Task, or other sub-artifact and is handled by its dedicated walker.
func walkFlatPlanFiles(specRoot string, fn func(path string, content []byte)) error {
	return walkFlatPlanFilesDir(filepath.Join(specRoot, "plans"), fn)
}

func walkFlatPlanFilesDir(plansDir string, fn func(path string, content []byte)) error {
	entries, err := os.ReadDir(plansDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == "README.md" || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("plan must not be a symbolic link: %s", filepath.Join(plansDir, entry.Name()))
		}
		path := filepath.Join(plansDir, entry.Name())
		parsed, parseErr := plan.Parse(path)
		if parseErr != nil {
			return parseErr
		}
		if !parsed.HasPlanTitle {
			continue
		}
		content, readErr := readFlatPlanFile(path)
		if readErr != nil {
			return readErr
		}
		fn(path, content)
	}
	return nil
}

// readFlatPlanFile is injectable so the walker can be tested when an entry
// disappears or becomes unreadable between directory enumeration and reading.
var readFlatPlanFile = os.ReadFile

// walkPlanReadmes invokes fn for every Plan README under specRoot/plans/**/README.md,
// excluding specRoot/plans/README.md (which is the plans-index, walked separately)
// and any README.md inside a reserved _-prefixed directory.
func walkPlanReadmes(specRoot string, fn func(path string, content []byte)) error {
	return walkPlanReadmesDir(filepath.Join(specRoot, "plans"), fn)
}

func walkPlanReadmesDir(plansDir string, fn func(path string, content []byte)) error {
	info, err := os.Stat(plansDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	return filepath.Walk(plansDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if path != plansDir && strings.HasPrefix(info.Name(), "_") {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Name() != "README.md" {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("plan must not be a symbolic link: %s", path)
		}
		// Skip the plans-index itself (handled by walkPlansIndex).
		if path == filepath.Join(plansDir, "README.md") {
			return nil
		}
		// Skip task READMEs — tasks/<slug>/README.md is a Task, not a Plan.
		if filepath.Base(filepath.Dir(filepath.Dir(path))) == "tasks" {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		fn(path, content)
		return nil
	})
}

// walkTaskReadmes invokes fn for every Task README under
// specRoot/plans/**/tasks/*/README.md.
func walkTaskReadmes(specRoot string, fn func(path string, content []byte)) error {
	return walkTaskReadmesDir(filepath.Join(specRoot, "plans"), fn)
}

func walkTaskReadmesDir(plansDir string, fn func(path string, content []byte)) error {
	info, err := os.Stat(plansDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	return filepath.Walk(plansDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || info.Name() != "README.md" {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("plan task must not be a symbolic link: %s", path)
		}
		// A Task README lives at plans/**/tasks/<slug>/README.md. Check that
		// the grandparent directory is "tasks".
		if filepath.Base(filepath.Dir(filepath.Dir(path))) != "tasks" {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		fn(path, content)
		return nil
	})
}

// skipPlanOwned, when true, makes every plan-owned target (planOwned != "")
// a complete no-op — no filesystem access at all — regardless of plansDir.
// It is set only when Plan routing is configured but failed to resolve
// (finding 1 / repo-config#req:plan-route-required): the plansDir=="" branch
// below is reserved for the "no route configured at all" default and must
// not also cover "a route is configured and broken", which must never read
// the possibly-stale local plans tree that default falls back to.
func walkDocTarget(target docTypeTarget, specRoot, plansDir string, skipPlanOwned bool, fn func(path string, content []byte)) error {
	if skipPlanOwned && target.planOwned != "" {
		return nil
	}
	if plansDir == "" || target.planOwned == "" {
		return target.walk(specRoot, fn)
	}
	switch target.planOwned {
	case "index":
		return walkPlansIndexDir(plansDir, fn)
	case "artifact":
		return walkPlanArtifactsDir(plansDir, fn)
	case "task":
		return walkTaskReadmesDir(plansDir, fn)
	default:
		return fmt.Errorf("unknown plan-owned document type %q", target.planOwned)
	}
}

// walkScenariosIndexes invokes fn for every scenarios index at
// specRoot/features/**/_tests/README.md.
func walkScenariosIndexes(specRoot string, fn func(path string, content []byte)) error {
	featuresDir := filepath.Join(specRoot, "features")
	info, err := os.Stat(featuresDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	return filepath.Walk(featuresDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || info.Name() != "README.md" {
			return nil
		}
		// README.md must be directly inside a `_tests` directory.
		if filepath.Base(filepath.Dir(path)) != "_tests" {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		fn(path, content)
		return nil
	})
}

// walkScenarioFiles invokes fn for every scenario markdown file under
// specRoot/features/**/_tests/*.md, excluding README.md (which is an index,
// not a scenario).
func walkScenarioFiles(specRoot string, fn func(path string, content []byte)) error {
	featuresDir := filepath.Join(specRoot, "features")
	info, err := os.Stat(featuresDir)
	if err != nil || !info.IsDir() {
		return nil
	}
	return filepath.Walk(featuresDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(info.Name(), ".md") {
			return nil
		}
		if info.Name() == "README.md" {
			return nil
		}
		// Path must include a segment named _tests.
		parent := filepath.Base(filepath.Dir(path))
		if parent != "_tests" {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		fn(path, content)
		return nil
	})
}

// walkPropertyFiles invokes fn for every *.property.md file under
// specRoot/features/, skipping hidden and underscore-prefixed directories.
func walkPropertyFiles(specRoot string, fn func(path string, content []byte)) error {
	featuresDir := filepath.Join(specRoot, "features")
	return walkMatchingFiles(featuresDir, func(_ string, _ int, name string) bool {
		return strings.HasSuffix(name, ".property.md")
	}, fn)
}

// walkMatchingFiles enumerates files under root, invoking fn for each file
// where match returns true. depth is measured relative to root (1 = direct
// child). Subdirectories are walked but match is only consulted for files.
func walkMatchingFiles(root string, match func(path string, depth int, name string) bool, fn func(path string, content []byte)) error {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if path != root && strings.HasPrefix(info.Name(), "_") {
				return filepath.SkipDir
			}
			// Also skip archived/ for ideas.
			if info.Name() == "archived" && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		depth := strings.Count(rel, string(filepath.Separator)) + 1
		if !match(path, depth, info.Name()) {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		fn(path, content)
		return nil
	})
}
