package cli

// Differential test: specscore-cli's `change-status` commands against the
// executable Lean model in formal/ (lifecycle-oracle). See formal/PILOT.md for
// the pilot record, the findings this test produced and every exclusion.
//
// Three comparisons, all fed from the same staged fixtures:
//
//  1. the whole table: every kind's statuses, `--to` targets, initial status,
//     initial-only and terminal statuses, legal arcs and their note/successor
//     requirements, flags, status surface and source-case handling;
//  2. an exhaustive pair sweep: every (kind, from, to) the two vocabularies
//     know, plus "bogus", under each kind's flag variants and state shapes,
//     run through the real command on a copy of a staged project;
//  3. seeded random multi-step sequences on one project per kind
//     (LIFECYCLE_SEED, LIFECYCLE_CASES).
//
// Per case it compares allowed/refused, the exit code, the success line's
// from/to, the status left on disk and the effects observed in the tree diff.
// Reasons are compared by exit class only: the CLI reports a message, not a
// reason name. A mismatch passes only when a narrow entry in lcKnownMismatches
// (tied to a PILOT.md finding) claims it; an entry that claims nothing fails.
//
// Gated on SPECSCORE_LIFECYCLE_ORACLE: unset, the test skips; set to a missing
// file, it fails. LIFECYCLE_EVIDENCE=<path> writes a conformance record.

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/specscore/specscore-cli/pkg/issue"
	"github.com/specscore/specscore-cli/pkg/lesson"
	"github.com/specscore/specscore-cli/pkg/lifecycle"
	"github.com/specscore/specscore-cli/pkg/sidekick"
	"github.com/spf13/cobra"
)

// lcCase is one change-status invocation on a fixture.
type lcCase struct {
	Fx          int    // index into the fixture list
	Label       string // flag variant
	To          string
	Note        *string
	Successor   *string
	Evidence    *string
	Repo        *string
	Commit      *string
	Branch      *string
	Severity    *string
	Reason      *string
	Notes       *string
	AmendedFrom *string // model-only input (no on-disk form; see F-07)
	Seq         int     // sequence number for random sequences, -1 in the sweep
	Step        int
}

// lcRequestFor builds the oracle request for a case whose artifact is at from.
// Every state input comes from the fixture as staged.
func lcRequestFor(fx lcFixture, c lcCase, from string, state lcState) lcRequest {
	r := lcRequest{Op: "transition", Kind: fx.Kind, From: from, To: c.To,
		Note: c.Note, Successor: c.Successor, Evidence: c.Evidence, Repo: c.Repo, Commit: c.Commit,
		Branch: c.Branch, Severity: c.Severity, Reason: c.Reason, Notes: c.Notes, AmendedFrom: c.AmendedFrom}
	if c.Successor != nil {
		r.SuccessorExists = lcBool(fx.Successor != "" && strings.TrimSpace(*c.Successor) == fx.Successor)
	}
	switch fx.Kind {
	case "idea":
		r.IdeaType, r.PromotesTo, r.FeatureStatuses = state.IdeaType, state.PromotesTo, state.FeatureStatuses
	case "issue":
		r.CurrentSeverity = state.CurrentSeverity
	case "lesson":
		r.ReceiptDisproved, r.ControlNamesMechanism = state.ReceiptDisproved, state.ControlNamesMechanism
	}
	return r
}

// lcVariant is a named flag set; to is the case's --to value.
type lcVariant struct {
	Label string
	Apply func(c *lcCase, fx lcFixture)
}

func lcVariants(kind string) []lcVariant {
	note := func(s string) func(*lcCase, lcFixture) { return func(c *lcCase, _ lcFixture) { c.Note = lcStr(s) } }
	unsupportedSucc := lcVariant{"successor-flag", func(c *lcCase, _ lcFixture) { c.Successor = lcStr("lc-other") }}
	switch kind {
	case "plan", "decision", "lesson":
		missing := "lc-missing"
		if kind == "decision" {
			missing = "9999-lc-missing"
		}
		return []lcVariant{
			{"bare", func(*lcCase, lcFixture) {}},
			{"note", note("lc reason")},
			{"blank-note", note("   ")},
			{"note+succ", func(c *lcCase, fx lcFixture) { c.Note, c.Successor = lcStr("lc reason"), lcStr(fx.Successor) }},
			{"succ-only", func(c *lcCase, fx lcFixture) { c.Successor = lcStr(fx.Successor) }},
			{"note+missing-succ", func(c *lcCase, _ lcFixture) { c.Note, c.Successor = lcStr("lc reason"), lcStr(missing) }},
			{"evidence-flag", func(c *lcCase, _ lcFixture) { c.Evidence = lcStr("x") }},
		}
	case "seed":
		return []lcVariant{
			{"bare", func(*lcCase, lcFixture) {}},
			{"note", note("lc reason")},
			{"blank-note", note("   ")},
			unsupportedSucc,
		}
	case "task":
		return []lcVariant{
			{"bare", func(*lcCase, lcFixture) {}},
			{"note", note("  lc why  ")},
			{"evidence", func(c *lcCase, _ lcFixture) { c.Evidence = lcStr(" a1b2c3d, ,https://example.com/pr/1 ") }},
			{"commit", func(c *lcCase, _ lcFixture) { c.Commit = lcStr("a1b2c3d") }},
			{"repo+commit+branch", func(c *lcCase, _ lcFixture) {
				c.Repo, c.Commit, c.Branch = lcStr("example/repo"), lcStr("a1b2c3d"), lcStr("main")
			}},
			{"repo-only", func(c *lcCase, _ lcFixture) { c.Repo = lcStr("example/repo") }},
			{"note+evidence+commit", func(c *lcCase, _ lcFixture) {
				c.Note, c.Evidence, c.Commit = lcStr("lc why"), lcStr("a,b"), lcStr("a1b2c3d")
			}},
			unsupportedSucc,
		}
	case "issue":
		return []lcVariant{
			{"bare", func(*lcCase, lcFixture) {}},
			{"sev", func(c *lcCase, _ lcFixture) { c.Severity = lcStr("high") }},
			{"bad-sev", func(c *lcCase, _ lcFixture) { c.Severity = lcStr("urgent") }},
			{"reason", func(c *lcCase, _ lcFixture) { c.Reason = lcStr("duplicate") }},
			{"bad-reason", func(c *lcCase, _ lcFixture) { c.Severity, c.Reason = lcStr("high"), lcStr("meh") }},
			{"sev+reason", func(c *lcCase, _ lcFixture) { c.Severity, c.Reason = lcStr("high"), lcStr("duplicate") }},
			{"sev+reason+notes", func(c *lcCase, _ lcFixture) {
				c.Severity, c.Reason, c.Notes = lcStr("high"), lcStr("wont-fix"), lcStr("lc notes")
			}},
			{"sev+notes", func(c *lcCase, _ lcFixture) { c.Severity, c.Notes = lcStr("high"), lcStr("lc notes") }},
			{"note-flag", note("x")},
		}
	default: // idea, feature: no --note, no --successor
		return []lcVariant{
			{"bare", func(*lcCase, lcFixture) {}},
			{"note-flag", note("x")},
			unsupportedSucc,
		}
	}
}

// lcStageAll stages every template the sweep runs on.
func lcStageAll(t *testing.T, base string) []lcFixture {
	t.Helper()
	var fx []lcFixture
	for _, s := range []string{"Draft", "In Review", "Approved", "Rejected", "Stale"} {
		fx = append(fx, lcIdeaFixture(t, base, "fr-none-"+s, s, "feature-request", "none", "", true))
	}
	fx = append(fx, lcIdeaFixture(t, base, "fr-none-lowercase-draft", "draft", "feature-request", "none", "", false))
	for _, s := range []string{"Draft", "In Review", "Approved", "Specifying", "Specified", "Implementing", "Implemented", "Rejected", "Stale"} {
		fx = append(fx, lcIdeaFixture(t, base, "fr-cross-"+s, s, "feature-request", "cross-repo", "", true))
		fx = append(fx, lcIdeaFixture(t, base, "cr-"+s, s, "change-request", "none", "", true))
	}
	for _, fs := range []string{"Draft", "In Review", "Approved", "Implementing", "Stable"} {
		fx = append(fx, lcIdeaFixture(t, base, "fr-local-feature-"+fs, "Approved", "feature-request", "local", fs, true))
	}
	for _, s := range []string{"Draft", "In Review", "Approved", "Implementing", "Stable", "Amending", "Rejected", "Deprecated", "Planned"} {
		fx = append(fx, lcFeatureFixture(t, base, s, true))
	}
	fx = append(fx, lcFeatureFixture(t, base, "draft", false))
	for _, s := range []string{"Draft", "In Review", "Approved", "Executing", "Blocked", "Implemented", "Failed"} {
		fx = append(fx, lcPlanFixture(t, base, s, true))
	}
	for _, s := range []string{"Rejected", "Withdrawn", "Superseded", "Deprecated"} {
		fx = append(fx, lcPlanFixture(t, base, s, true))
	}
	fx = append(fx, lcPlanFixture(t, base, "draft", false))
	fx = append(fx, lcPlanCoordinatedFixture(t, base))
	for _, s := range []string{"Draft", "In Review", "Approved"} {
		fx = append(fx, lcDecisionFixture(t, base, s, true))
	}
	for _, s := range []string{"Rejected", "Superseded", "Deprecated", "draft"} {
		fx = append(fx, lcDecisionFixture(t, base, s, false))
	}
	fx = append(fx, lcDecisionFixtureIn(t, base, "Approved", true, true))
	fx = append(fx, lcSeedFixture(t, base, "queued", true))
	for _, s := range []string{"Queued", "Implemented", "Rejected", "Stale", "promoted", "deprecated"} {
		fx = append(fx, lcSeedFixture(t, base, s, false))
	}
	for _, s := range []string{"planning", "queued", "in_progress", "blocked", "complete", "failed", "aborted", "Queued"} {
		fx = append(fx, lcTaskFixture(t, base, s))
	}
	for _, s := range []string{"open", "investigating", "resolved", "rejected"} {
		fx = append(fx, lcIssueFixture(t, base, s, ""), lcIssueFixture(t, base, s, "medium"))
	}
	fx = append(fx, lcIssueFixture(t, base, "open", "unset"), lcIssueFixture(t, base, "Open", "medium"))
	for _, s := range []string{"Recorded", "Stated", "Enforced", "Withdrawn", "Superseded"} {
		fx = append(fx, lcLessonFixture(t, base, s, "plain"))
	}
	fx = append(fx,
		lcLessonFixture(t, base, "Enforced", "disproved"),
		lcLessonFixture(t, base, "Stated", "free-text-control"),
		lcLessonFixture(t, base, "Enforced", "free-text-control"))
	return fx
}

// lcToValues is every --to value tried for a kind: both vocabularies (the
// model's statuses, targets and derived targets; production's recognized
// statuses), each in canonical spelling, plus an unknown value.
func lcToValues(kind string, model lcKindTable) []string {
	set := map[string]bool{"bogus": true}
	for _, s := range slices.Concat(model.Statuses, model.Targets, model.DerivedTargets, lcProdStatuses(kind)) {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// lcProdStatuses is production's recognized status vocabulary for a kind, as
// its `<kind> transitions` query reports it.
func lcProdStatuses(kind string) []string {
	var out []string
	for _, e := range lcProdEdges(kind) {
		out = append(out, e.Status)
	}
	return out
}

type lcEdge struct {
	Status         string
	Previous, Next []string
}

// lcProdEdges is production's bidirectional matrix for a kind: the same data
// `specscore <kind> transitions` prints.
func lcProdEdges(kind string) []lcEdge {
	var out []lcEdge
	conv := func(ss []lifecycle.Status) []string {
		r := make([]string, len(ss))
		for i, s := range ss {
			r[i] = string(s)
		}
		return r
	}
	switch kind {
	case "seed":
		for _, e := range sidekick.BidirectionalMatrix() {
			out = append(out, lcEdge{string(e.Status), conv(e.Previous), conv(e.Next)})
		}
	case "issue":
		for _, e := range issue.BidirectionalMatrix() {
			out = append(out, lcEdge{e.Status, e.Previous, e.Next})
		}
	default:
		for _, e := range lifecycle.BidirectionalMatrix(lifecycle.Kind(kind)) {
			out = append(out, lcEdge{string(e.Status), conv(e.Previous), conv(e.Next)})
		}
	}
	return out
}

// lcOutcome is one compared case.
type lcOutcome struct {
	Fx     lcFixture
	Case   lcCase
	From   string
	Req    lcRequest
	Model  lcResult
	Prod   lcObs
	Facets []string // what differs; empty = agreement
	Known  string   // the lcKnownMismatches ids that claim it, joined by "+"
}

// lcModelEffects renders the oracle's effects in lcObs's canonical form.
func lcModelEffects(m lcResult) (effects, taskFields []string, indexes []*string, hasIndex bool) {
	for _, e := range m.Effects {
		switch e.Effect {
		case "status-rewrite":
			effects = append(effects, "status-rewrite|"+e.Surface+"|"+e.From+"|"+e.To)
		case "relocate":
			effects = append(effects, "relocate|"+e.Dir)
		case "set-frontmatter":
			effects = append(effects, "set-frontmatter|"+e.Key+"|"+e.Value)
		case "superseded-by":
			effects = append(effects, "superseded-by|"+e.Successor)
		case "resolution-note":
			effects = append(effects, "resolution-note|"+strings.TrimSpace(e.Text))
		case "task-field":
			taskFields = append(taskFields, "task-field|"+e.Field+"|"+e.Value)
		case "index-sync":
			indexes, hasIndex = append(indexes, e.Index), true
		default:
			effects = append(effects, "unknown-effect|"+e.Effect)
		}
	}
	sort.Strings(effects)
	return effects, taskFields, indexes, hasIndex
}

// lcIndexedKinds are the kinds whose successful transition syncs an index entry
// that carries the artifact's status. Seeds have no index (a relocated seed
// changes no README), Tasks sync none, and the Issue index lists no rows.
var lcIndexedKinds = []string{"idea", "feature", "plan", "decision", "lesson"}

// lcCompare lists every facet on which production and the model disagree, plus
// the facets on which production breaks its own success invariants. The
// production-side checks run whenever production accepted, so a mismatch on
// allowance can never hide a wrong status or an unexplained write.
func lcCompare(fx lcFixture, req lcRequest, m lcResult, o lcObs, table lcKindTable) []string {
	var f []string
	switch o.Exit {
	case 0, 2, 4, 10:
	default:
		// The model has no such outcome: an environmental failure or a fixture
		// bug. Never bucketed as a refusal.
		f = append(f, fmt.Sprintf("unmodelled-exit-%d", o.Exit))
	}
	prodAllowed := o.Exit == 0
	if m.Allowed != prodAllowed {
		f = append(f, "allowed")
	}
	if m.Exit != o.Exit {
		f = append(f, "exit")
	}
	// A refusal (argument, state, not-found or contention exits) must write
	// nothing. Exit 10 is a post-mutation failure: compensating verbs roll the
	// artifact back (so it must be byte-identical, and anything else left
	// behind is reported as rollback-residue, F-34), while Task and Plan
	// transaction-profile verbs retain the commit by design
	// (lifecycle-transitions#req:rollback-on-lint-failure).
	switch {
	case o.Exit == 10 && (fx.Kind == "task" || fx.Kind == "plan"):
	case o.Exit == 10:
		if slices.Contains(o.Changed, fx.Artifact) {
			f = append(f, "wrote-on-refusal")
		} else if o.TreeChanged {
			f = append(f, "rollback-residue")
		}
	case o.Exit != 0 && o.TreeChanged:
		f = append(f, "wrote-on-refusal")
	}
	if !prodAllowed {
		return f
	}

	// Production's own success invariants, model or no model.
	// The success line names the canonical spelling, so a seed read as
	// `queued` reports `Queued`.
	if !strings.EqualFold(o.SuccessFrom, req.From) || !strings.EqualFold(o.SuccessTo, req.To) {
		f = append(f, "success-line")
	}
	if o.Status != o.SuccessTo {
		f = append(f, "status")
	}
	if o.StatusSplit {
		f = append(f, "status-split")
	}
	if o.StatusLost {
		f = append(f, "status-field-missing")
	}
	if o.ArtifactMissed {
		f = append(f, "artifact-missing")
	}
	if len(o.Other) > 0 {
		f = append(f, "other-files")
	}
	if o.NoteGlued {
		f = append(f, "note-footer-glued")
	}
	if slices.Contains(lcIndexedKinds, fx.Kind) && o.Status != "" && !o.OwnerRow {
		f = append(f, "index-row")
	}
	if !m.Allowed {
		// The model refuses, so it says nothing about this arc. Hold
		// production to the effects the model gives any arc into the same
		// target (relocation, frontmatter, successor), plus the note and
		// successor the request carried, so an exception for the allowance
		// can never hide a missing effect.
		if want := lcTargetEffects(table, req, o); !slices.Equal(want, o.Effects) {
			f = append(f, "target-effects")
		}
		return lcUniq(f)
	}

	// Agreement on success: compare what was done with what the model says.
	if o.SuccessFrom != m.From || o.SuccessTo != m.To {
		f = append(f, "success-line")
	}
	if o.Status != m.Status {
		f = append(f, "status")
	}
	effects, taskFields, indexes, hasIndex := lcModelEffects(m)
	if req.CurrentSeverity != nil && req.Severity != nil && *req.CurrentSeverity == *req.Severity {
		// Effects are observed as a tree diff, so re-setting the severity an
		// Issue already has is invisible (PILOT.md, Exclusions).
		effects = slices.DeleteFunc(effects, func(e string) bool { return e == "set-frontmatter|severity|"+*req.Severity })
	}
	if !slices.Equal(effects, o.Effects) {
		f = append(f, "effects")
	}
	if !slices.Equal(taskFields, o.TaskFields) {
		f = append(f, "task-fields")
	}
	if hasIndex {
		for _, ix := range indexes {
			if ix != nil && !slices.Contains(o.Indexes, *ix) {
				f = append(f, "index")
			}
		}
	} else if len(o.Indexes) > 0 {
		f = append(f, "index")
	}
	return lcUniq(f)
}

// lcTargetEffects is what an accepted transition into o.SuccessTo must do when
// the model has no such arc: the effects of a model arc into that target, with
// the source replaced, or a bare status rewrite when the model has none; plus
// a Resolution note and a successor link when the request carried them and
// the kind records them.
func lcTargetEffects(table lcKindTable, req lcRequest, o lcObs) []string {
	var want []string
	found := false
	for _, a := range table.Transitions {
		if a.To != o.SuccessTo || found {
			continue
		}
		found = true
		for _, e := range a.Effects {
			switch e.Effect {
			case "status-rewrite":
				want = append(want, "status-rewrite|"+e.Surface+"|"+o.SuccessFrom+"|"+e.To)
			case "relocate":
				want = append(want, "relocate|"+e.Dir)
			case "set-frontmatter":
				want = append(want, "set-frontmatter|"+e.Key+"|"+e.Value)
			}
		}
	}
	if !found {
		want = append(want, "status-rewrite|"+table.StatusSurface+"|"+o.SuccessFrom+"|"+o.SuccessTo)
	}
	if table.NoteFlag == "resolution" && !lcBlankPtr(req.Note) {
		want = append(want, "resolution-note|"+strings.TrimSpace(*req.Note))
	}
	if table.SuccessorFlag && req.Successor != nil && strings.TrimSpace(*req.Successor) != "" {
		for _, a := range table.Transitions {
			if a.To == o.SuccessTo && a.SuccessorRequired {
				want = append(want, "superseded-by|"+strings.TrimSpace(*req.Successor))
				break
			}
		}
	}
	sort.Strings(want)
	return want
}

func lcUniq(f []string) []string {
	out := []string{}
	for _, x := range f {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func TestLifecycleModelDifferential(t *testing.T) {
	oracle := lcOraclePath(t)
	if oracle == "" {
		t.Skipf("%s is not set; build formal/'s lifecycle-oracle and set it to run the differential test", lcOracleEnv)
	}
	started := time.Now()
	seed := lcEnvUint(t, "LIFECYCLE_SEED", uint64(time.Now().UnixNano()))
	seqCases := int(lcEnvUint(t, "LIFECYCLE_CASES", 300))
	if seqCases > 100_000 {
		t.Fatalf("LIFECYCLE_CASES=%d is above the 100,000 limit", seqCases)
	}
	t.Logf("seed=%d sequence steps=%d (rerun with LIFECYCLE_SEED=%d)", seed, seqCases, seed)
	lcIsolate(t)

	tables := lcOracleTables(t, oracle)
	for _, k := range lcKinds {
		if _, ok := tables[k]; !ok {
			t.Fatalf("oracle list has no %s table", k)
		}
	}
	base := t.TempDir()
	fixtures := lcStageAll(t, base)
	work := filepath.Join(t.TempDir(), "work")

	// --- 2. exhaustive pair sweep --------------------------------------------
	var cases []lcCase
	for i, fx := range fixtures {
		tos := lcToValues(fx.Kind, tables[fx.Kind])
		for _, to := range tos {
			for _, v := range lcVariants(fx.Kind) {
				c := lcCase{Fx: i, Label: v.Label, To: to, Seq: -1}
				v.Apply(&c, fx)
				cases = append(cases, c)
			}
			if to != "bogus" {
				// --to is matched case-insensitively (every verb spec).
				c := lcCase{Fx: i, Label: "upper-to", To: strings.ToUpper(to), Seq: -1}
				cases = append(cases, c)
			}
		}
		if fx.Kind == "feature" && fx.From == "Amending" {
			for _, band := range []string{"Approved", "Stable"} {
				for _, to := range []string{"Approved", "Stable"} {
					cases = append(cases, lcCase{Fx: i, Label: "amended-from-" + band, To: to, AmendedFrom: lcStr(band), Seq: -1})
				}
			}
		}
	}
	outcomes := make([]lcOutcome, 0, len(cases)+seqCases)
	for _, c := range cases {
		fx := fixtures[c.Fx]
		o := lcRun(t, fx, c, work)
		outcomes = append(outcomes, lcOutcome{Fx: fx, Case: c, From: fx.From, Req: lcRequestFor(fx, c, fx.From, fx.State), Prod: o})
	}
	sweepCount := len(outcomes)

	// --- 3. seeded random sequences -------------------------------------------
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	outcomes = append(outcomes, lcSequences(t, rng, seqCases, fixtures, tables, filepath.Join(t.TempDir(), "seq"))...)

	// Ask the model about every case at once.
	reqs := make([]lcRequest, len(outcomes))
	for i := range outcomes {
		reqs[i] = outcomes[i].Req
	}
	answers := lcOracleTransitions(t, oracle, reqs)
	for i := range outcomes {
		outcomes[i].Model = answers[i]
		if !answers[i].Allowed && !strings.EqualFold(answers[i].Status, outcomes[i].From) {
			t.Fatalf("harness bug: oracle reports status %q left on disk for a refused case whose source is %q", answers[i].Status, outcomes[i].From)
		}
		outcomes[i].Facets = lcCompare(outcomes[i].Fx, outcomes[i].Req, answers[i], outcomes[i].Prod, tables[outcomes[i].Fx.Kind])
	}

	// --- 1. whole-table comparison ---------------------------------------------
	tableDiffs := lcCompareTables(t, tables, fixtures, outcomes[:sweepCount])

	// --- classification ---------------------------------------------------------
	hits := map[string]int{}
	entryHits := map[int]int{}
	var unexpected []string
	mismatches := 0
	for i := range outcomes {
		o := &outcomes[i]
		if len(o.Facets) == 0 {
			continue
		}
		mismatches++
		// Each facet must be claimed by an entry whose condition holds and
		// whose every claimed facet is present: an entry never absorbs a
		// facet it does not name, and every facet needs an owner.
		var ids []string
		var entries []int
		claimed := map[string]bool{}
		for ki, k := range lcKnownMismatches {
			if !k.Match(o) || !lcSubset(k.Facets, o.Facets) {
				continue
			}
			entries = append(entries, ki)
			if !slices.Contains(ids, k.ID) {
				ids = append(ids, k.ID)
			}
			for _, fc := range k.Facets {
				claimed[fc] = true
			}
		}
		all := true
		for _, fc := range o.Facets {
			all = all && claimed[fc]
		}
		if !all {
			unexpected = append(unexpected, lcDescribe(o))
			continue
		}
		o.Known = strings.Join(ids, "+")
		for _, id := range ids {
			hits[id]++
		}
		for _, ki := range entries {
			entryHits[ki]++
		}
	}
	tableHits := map[string]int{}
	var unexpectedTable []string
	for _, d := range tableDiffs {
		id, ok := lcKnownTableDiffs[d]
		if !ok {
			unexpectedTable = append(unexpectedTable, d)
			continue
		}
		tableHits[id]++
	}
	var stale []string
	for ki, k := range lcKnownMismatches {
		if entryHits[ki] == 0 {
			stale = append(stale, k.ID+" ("+k.Summary+")")
		}
	}
	for d, id := range lcKnownTableDiffs {
		if !slices.Contains(tableDiffs, d) {
			stale = append(stale, id+" table: "+d)
		}
	}
	lcDump(t, outcomes, tableDiffs)

	result := "pass"
	if len(unexpected)+len(unexpectedTable)+len(stale) > 0 {
		result = "fail"
	}
	lcWriteEvidence(t, lcEvidence{
		seed: seed, sweep: sweepCount, sequence: len(outcomes) - sweepCount, fixtures: len(fixtures),
		mismatches: mismatches, expected: hits, tableDiffs: len(tableDiffs), tableExpected: tableHits,
		unexpected: len(unexpected) + len(unexpectedTable), stale: len(stale), result: result,
		seconds: time.Since(started).Seconds(),
	})
	t.Logf("fixtures=%d sweep=%d sequence-steps=%d mismatches=%d (all expected: %v) table-diffs=%d", len(fixtures), sweepCount,
		len(outcomes)-sweepCount, mismatches, len(unexpected) == 0, len(tableDiffs))
	for _, d := range unexpectedTable {
		t.Errorf("unexpected table difference: %s", d)
	}
	for i, d := range unexpected {
		if i == 40 {
			t.Errorf("... and %d more unexpected mismatches", len(unexpected)-40)
			break
		}
		t.Errorf("unexpected mismatch: %s", d)
	}
	for _, s := range stale {
		t.Errorf("stale exclusion (no longer mismatches; remove it and update PILOT.md): %s", s)
	}
}

// lcDescribe renders one mismatch for a failure message.
func lcDescribe(o *lcOutcome) string {
	req, _ := json.Marshal(o.Req)
	return fmt.Sprintf("[%s] fixture %s/%s variant %s: facets %v\n  request: %s\n  model:   allowed=%v exit=%d reason=%s status=%s effects=%v\n  cli:     exit=%d status=%s line=%q effects=%v fields=%v indexes=%v other=%v\n  stderr:  %s",
		o.Fx.Kind, o.Fx.Kind, o.Fx.Shape, o.Case.Label, o.Facets, req,
		o.Model.Allowed, o.Model.Exit, o.Model.Reason, o.Model.Status, o.Model.Effects,
		o.Prod.Exit, o.Prod.Status, strings.TrimSpace(o.Prod.Stdout), o.Prod.Effects, o.Prod.TaskFields, o.Prod.Indexes, o.Prod.Other,
		lcFirstLine(o.Prod.Stderr)) + fmt.Sprintf("\n  edits:   %v owner=%s row=%v split=%v lost=%v glued=%v", o.Prod.OtherEdits, o.Prod.OwnerIndex, o.Prod.OwnerRow, o.Prod.StatusSplit, o.Prod.StatusLost, o.Prod.NoteGlued)
}

func lcFirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// lcDump writes every mismatch as JSON lines to LIFECYCLE_DUMP, for triage.
func lcDump(t *testing.T, outcomes []lcOutcome, tableDiffs []string) {
	path := os.Getenv("LIFECYCLE_DUMP")
	if path == "" {
		return
	}
	var b strings.Builder
	for _, d := range tableDiffs {
		line, _ := json.Marshal(map[string]any{"table": d, "known": lcKnownTableDiffs[d]})
		b.Write(line)
		b.WriteByte('\n')
	}
	for i := range outcomes {
		o := &outcomes[i]
		if len(o.Facets) == 0 {
			continue
		}
		line, _ := json.Marshal(map[string]any{
			"kind": o.Fx.Kind, "fixture": o.Fx.Shape, "variant": o.Case.Label, "seq": o.Case.Seq, "facets": o.Facets, "known": o.Known,
			"request": o.Req, "model": o.Model,
			"cli": map[string]any{"exit": o.Prod.Exit, "status": o.Prod.Status, "line": strings.TrimSpace(o.Prod.Stdout),
				"effects": o.Prod.Effects, "fields": o.Prod.TaskFields, "indexes": o.Prod.Indexes, "other": o.Prod.Other, "changed": o.Prod.Changed,
				"stderr": strings.TrimSpace(o.Prod.Stderr), "edits": o.Prod.OtherEdits, "owner": o.Prod.OwnerIndex, "row": o.Prod.OwnerRow, "lost": o.Prod.StatusLost,
				"split": o.Prod.StatusSplit, "glued": o.Prod.NoteGlued},
		})
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Errorf("write %s: %v", path, err)
	}
}

// lcSequences runs seeded random multi-step sequences, one fresh project per
// sequence, starting from each kind's initial-status template. Each step's
// source status and state inputs are re-read from disk. A sequence ends when
// the artifact is relocated (a seed or a Decision disposition): the next call
// would be file-not-found (exit 3), which the model does not cover.
func lcSequences(t *testing.T, rng *rand.Rand, steps int, fixtures []lcFixture, tables map[string]lcKindTable, work string) []lcOutcome {
	t.Helper()
	start := map[string]int{}
	for i, fx := range fixtures {
		if _, ok := start[fx.Kind]; ok || !fx.Checked {
			continue
		}
		switch {
		case fx.Kind == "idea" && fx.Shape == "fr-none-Draft",
			fx.Kind == "feature" && fx.From == "Draft",
			fx.Kind == "plan" && fx.From == "Draft",
			fx.Kind == "decision" && fx.From == "Draft",
			fx.Kind == "seed" && fx.From == "queued",
			fx.Kind == "task" && fx.From == "planning",
			fx.Kind == "issue" && fx.Shape == "open-sev-absent",
			fx.Kind == "lesson" && fx.Shape == "Recorded-plain":
			start[fx.Kind] = i
		}
	}
	for _, k := range lcKinds {
		if _, ok := start[k]; !ok {
			t.Fatalf("no sequence start template for %s", k)
		}
	}
	var out []lcOutcome
	for seq := 0; len(out) < steps; seq++ {
		kind := lcKinds[rng.IntN(len(lcKinds))]
		fx := fixtures[start[kind]]
		if err := os.RemoveAll(work); err != nil {
			t.Fatal(err)
		}
		if err := lcCopyTree(fx.Dir, work); err != nil {
			t.Fatal(err)
		}
		artifact := fx.Artifact
		tos := lcToValues(kind, tables[kind])
		variants := lcVariants(kind)
		length := 3 + rng.IntN(6)
		for step := 0; step < length && len(out) < steps; step++ {
			raw, err := os.ReadFile(filepath.Join(work, filepath.FromSlash(artifact)))
			if err != nil {
				t.Fatalf("sequence %d step %d: artifact unreadable: %v", seq, step, err)
			}
			from, _ := lcStatusOf(raw)
			state := fx.State
			switch kind {
			case "issue":
				state.CurrentSeverity = nil
				if s, ok := lcFrontmatter(raw)["severity"]; ok && s != "" {
					state.CurrentSeverity = lcStr(s)
				}
			case "lesson":
				rs := lesson.ReadReceiptState(raw)
				state.ReceiptDisproved = lcBool(rs.Current != "" && slices.Contains(rs.Recorded, rs.Current))
			}
			to := tos[rng.IntN(len(tos))]
			if to == "bogus" && rng.IntN(4) != 0 {
				to = tos[rng.IntN(len(tos))]
			}
			v := variants[rng.IntN(len(variants))]
			c := lcCase{Fx: start[kind], Label: v.Label, To: to, Seq: seq, Step: step}
			v.Apply(&c, fx)
			o := lcRunOn(t, fx, c, work, artifact)
			out = append(out, lcOutcome{Fx: fx, Case: c, From: from, Req: lcRequestFor(fx, c, from, state), Prod: o})
			if o.Exit == 0 && slices.ContainsFunc(o.Effects, func(e string) bool { return strings.HasPrefix(e, "relocate|") }) {
				break
			}
			if o.ArtifactMissed {
				break
			}
		}
	}
	return out
}

// lcCompareTables compares every kind's whole table. Production's side comes
// from its own matrices (`<kind> transitions` data), its `new` verbs, its
// command flags and what the sweep observed, never from a transcription.
func lcCompareTables(t *testing.T, tables map[string]lcKindTable, fixtures []lcFixture, sweep []lcOutcome) []string {
	t.Helper()
	var diffs []string
	setDiff := func(kind, what string, model, prod []string) {
		for _, s := range model {
			if !slices.Contains(prod, s) {
				diffs = append(diffs, fmt.Sprintf("%s %s: model has %q, production does not", kind, what, s))
			}
		}
		for _, s := range prod {
			if !slices.Contains(model, s) {
				diffs = append(diffs, fmt.Sprintf("%s %s: production has %q, model does not", kind, what, s))
			}
		}
	}
	// Index the sweep by (fixture shape, canonical to, variant).
	type key struct{ fx, to, label string }
	seen := map[key]lcObs{}
	for _, o := range sweep {
		seen[key{o.Fx.Kind + "/" + o.Fx.Shape, o.Case.To, o.Case.Label}] = o.Prod
	}
	for _, kind := range lcKinds {
		m := tables[kind]
		edges := lcProdEdges(kind)
		var statuses, initialOnly, terminal, arcs []string
		for _, e := range edges {
			statuses = append(statuses, e.Status)
			if len(e.Previous) == 0 {
				initialOnly = append(initialOnly, e.Status)
			}
			if len(e.Next) == 0 {
				terminal = append(terminal, e.Status)
			}
			for _, n := range e.Next {
				arcs = append(arcs, e.Status+" → "+n)
			}
		}
		var modelArcs []string
		for _, a := range m.Transitions {
			modelArcs = append(modelArcs, a.From+" → "+a.To)
		}
		setDiff(kind, "statuses", m.Statuses, statuses)
		setDiff(kind, "initial-only", m.InitialOnly, initialOnly)
		setDiff(kind, "terminal", m.Terminal, terminal)
		setDiff(kind, "arcs", modelArcs, arcs)

		// --to targets: a value is a production target when some sweep case
		// passing it got past argument recognition (any exit but 2).
		var targets, derivedTargets []string
		for _, s := range statuses {
			accepted := false
			for _, o := range sweep {
				if o.Fx.Kind == kind && o.Case.To == s && o.Prod.Exit != 2 {
					accepted = true
					break
				}
			}
			if accepted {
				targets = append(targets, s)
			} else {
				derivedTargets = append(derivedTargets, s)
			}
		}
		// The model's non-settable-but-recognized set is its derivedTargets;
		// production's is every recognized status that no case could set.
		setDiff(kind, "targets", m.Targets, targets)
		var modelRecognizedNonTargets []string
		for _, s := range m.Statuses {
			if !slices.Contains(m.Targets, s) {
				modelRecognizedNonTargets = append(modelRecognizedNonTargets, s)
			}
		}
		setDiff(kind, "recognized-but-not-settable", modelRecognizedNonTargets, derivedTargets)

		if initial := lcInitialStatus(t, kind); initial != m.Initial {
			diffs = append(diffs, fmt.Sprintf("%s initial: model %q, production `new` writes %q", kind, m.Initial, initial))
		}

		// Flags, from the real command.
		cmd := lcChangeStatusCommand(t, kind)
		noteFlag := "none"
		if cmd.Flags().Lookup("note") != nil {
			noteFlag = "resolution"
			for _, o := range sweep {
				if o.Fx.Kind == kind && o.Prod.Exit == 0 && slices.ContainsFunc(o.Prod.TaskFields, func(f string) bool { return strings.HasPrefix(f, "task-field|Note|") }) {
					noteFlag = "task-field"
					break
				}
			}
		}
		if noteFlag != m.NoteFlag {
			diffs = append(diffs, fmt.Sprintf("%s noteFlag: model %q, production %q", kind, m.NoteFlag, noteFlag))
		}
		if succ := cmd.Flags().Lookup("successor") != nil; succ != m.SuccessorFlag {
			diffs = append(diffs, fmt.Sprintf("%s successorFlag: model %v, production %v", kind, m.SuccessorFlag, succ))
		}

		// Status surface and source-case handling, as observed.
		surface, caseInsensitive := "", false
		for _, fx := range fixtures {
			if fx.Kind != kind {
				continue
			}
			raw, _ := os.ReadFile(filepath.Join(fx.Dir, filepath.FromSlash(fx.Artifact)))
			if _, s := lcStatusOf(raw); surface == "" && fx.Checked {
				surface = s
			}
			if !slices.Contains(statuses, fx.From) && slices.ContainsFunc(statuses, func(s string) bool { return strings.EqualFold(s, fx.From) }) {
				for _, o := range sweep {
					if o.Fx.Kind == kind && o.Fx.Shape == fx.Shape && o.Prod.Exit == 0 {
						caseInsensitive = true
						break
					}
				}
			}
		}
		if surface != m.StatusSurface {
			diffs = append(diffs, fmt.Sprintf("%s statusSurface: model %q, production %q", kind, m.StatusSurface, surface))
		}
		if caseInsensitive != m.FromCaseInsensitive {
			diffs = append(diffs, fmt.Sprintf("%s fromCaseInsensitive: model %v, production %v", kind, m.FromCaseInsensitive, caseInsensitive))
		}

		// Per-arc note and successor requirements, observed: a flag is required
		// on an arc when some allowed run carried it and the same run without it
		// was refused with exit 2.
		for _, a := range m.Transitions {
			var noteReq, succReq, any, staged bool
			for _, fx := range fixtures {
				// The seed verb reads its source case-insensitively (`new` writes
				// `queued`); the other verbs match exactly.
				sameFrom := fx.From == a.From || (kind == "seed" && strings.EqualFold(fx.From, a.From))
				if fx.Kind != kind || !sameFrom || !fx.Checked {
					continue
				}
				staged = true
				get := func(label string) (lcObs, bool) {
					o, ok := seen[key{kind + "/" + fx.Shape, a.To, label}]
					return o, ok
				}
				allowed := func(label string) bool { o, ok := get(label); return ok && o.Exit == 0 }
				refused2 := func(label string) bool { o, ok := get(label); return ok && o.Exit == 2 }
				for _, l := range []string{"bare", "note", "note+succ", "sev", "sev+reason", "commit"} {
					if allowed(l) {
						any = true
					}
				}
				if (allowed("note") && refused2("bare")) || (allowed("note+succ") && refused2("succ-only")) {
					noteReq = true
				}
				if allowed("note+succ") && refused2("note") {
					succReq = true
				}
			}
			if !any {
				// A model arc production lacks is reported by the arc diff. An arc
				// both have must be exercised: no assertion may vanish because no
				// variant happened to succeed.
				if lcProdArc(kind, a.From, a.To) {
					if !staged {
						diffs = append(diffs, fmt.Sprintf("%s %s → %s: no checked fixture stages the source status", kind, a.From, a.To))
					} else if why, ok := lcArcPrerequisites[kind+" "+a.From+" → "+a.To]; !ok {
						diffs = append(diffs, fmt.Sprintf("%s %s → %s: no tested variant succeeds on a shared arc", kind, a.From, a.To))
					} else {
						_ = why
					}
				}
				continue
			}
			if noteReq != a.NoteRequired {
				diffs = append(diffs, fmt.Sprintf("%s %s → %s noteRequired: model %v, production %v", kind, a.From, a.To, a.NoteRequired, noteReq))
			}
			if succReq != a.SuccessorRequired {
				diffs = append(diffs, fmt.Sprintf("%s %s → %s successorRequired: model %v, production %v", kind, a.From, a.To, a.SuccessorRequired, succReq))
			}
		}
	}
	sort.Strings(diffs)
	return diffs
}

// lcChangeStatusCommand finds `<kind> change-status` in the real command tree.
func lcChangeStatusCommand(t *testing.T, kind string) *cobra.Command {
	t.Helper()
	root, _ := newRootCommand()
	for _, group := range root.Commands() {
		if group.Name() != lcVerb[kind] {
			continue
		}
		for _, c := range group.Commands() {
			if c.Name() == "change-status" {
				return c
			}
		}
	}
	t.Fatalf("no %s change-status command", lcVerb[kind])
	return nil
}

// lcEvidence is the conformance record's content.
type lcEvidence struct {
	seed                               uint64
	sweep, sequence, fixtures          int
	mismatches, tableDiffs, unexpected int
	stale                              int
	expected, tableExpected            map[string]int
	result                             string
	seconds                            float64
}

// lcWriteEvidence writes the conformance record when LIFECYCLE_EVIDENCE names
// a file, in the shape the pilot's other lanes use.
func lcWriteEvidence(t *testing.T, e lcEvidence) {
	path := os.Getenv("LIFECYCLE_EVIDENCE")
	if path == "" {
		return
	}
	pin, err := os.ReadFile(filepath.Join("..", "..", "formal", "lean-toolchain"))
	if err != nil {
		t.Errorf("read the Lean toolchain pin: %v", err)
		return
	}
	// The commit actually checked out and tested (a PR's merge commit in CI);
	// the PR head, when known, is recorded separately.
	commit := ""
	if out, err := exec.Command("git", "rev-parse", "HEAD").Output(); err == nil {
		commit = strings.TrimSpace(string(out))
	}
	exclusions := []string{}
	for _, k := range lcKnownMismatches {
		exclusions = append(exclusions, fmt.Sprintf("%s [%s]: %s", k.ID, k.Class, k.Summary))
	}
	ev := map[string]any{
		"method": "differential",
		"implementation": map[string]any{
			"name":    "go:specscore-cli change-status",
			"commit":  commit,
			"pr_head": os.Getenv("LIFECYCLE_PR_HEAD"),
			"paths":   []string{"internal/cli", "pkg/lifecycle", "pkg/idea", "pkg/feature", "pkg/plan", "pkg/decision", "pkg/sidekick", "pkg/issue", "pkg/lesson", "pkg/task"},
		},
		"reference_model": map[string]any{
			"provider":     "lean4",
			"project":      "formal",
			"toolchain":    strings.TrimPrefix(strings.TrimSpace(string(pin)), "leanprover/lean4:v"),
			"executable":   "lifecycle-oracle",
			"declarations": []string{"SpecscoreLifecycle.transition", "SpecscoreLifecycle.specOf"},
		},
		"generator": "staged fixtures per (kind, status, state shape); exhaustive (from, --to, flag variant) sweep through the real cobra command; " +
			"whole-table comparison; seeded random multi-step sequences",
		"seed":                       e.seed,
		"cases":                      e.sweep + e.sequence,
		"sweep_cases":                e.sweep,
		"sequence_steps":             e.sequence,
		"fixtures":                   e.fixtures,
		"mismatches":                 e.mismatches,
		"expected_mismatches":        e.expected,
		"table_differences":          e.tableDiffs,
		"expected_table_differences": e.tableExpected,
		"unexpected_mismatches":      e.unexpected,
		"stale_exclusions":           e.stale,
		"exclusions":                 exclusions,
		"compared":                   "allowed/refused, exit code, success line, status on disk, effects from the tree diff (reasons by exit class only)",
		"result":                     e.result,
		"seconds":                    e.seconds,
		"establishes":                "agreement with the model on the generated inputs, except the listed findings",
		"doesNotProve":               "correctness of change-status on all inputs",
	}
	b, err := json.MarshalIndent(ev, "", "  ")
	if err == nil {
		err = os.WriteFile(path, append(b, '\n'), 0o644)
	}
	if err != nil {
		t.Errorf("write evidence: %v", err)
	}
}

func lcSubset(sub, of []string) bool {
	for _, x := range sub {
		if !slices.Contains(of, x) {
			return false
		}
	}
	return true
}

// lcKnown is one expected mismatch: a confirmed finding (PILOT.md) and the
// narrow set of cases it explains.
type lcKnown struct {
	ID      string // PILOT.md finding id
	Class   string // model-bug, spec-ambiguity or production-bug
	Summary string
	Facets  []string                // the facets it explains; all must be present
	Match   func(o *lcOutcome) bool // the condition that explains them
}

// lcProdArc reports whether production's matrix has from → to.
func lcProdArc(kind, from, to string) bool {
	for _, e := range lcProdEdges(kind) {
		// `--to` is normalized by every verb; the on-disk source is matched
		// case-insensitively by the seed verb only (F-18).
		if e.Status != from && (kind != "seed" || !strings.EqualFold(e.Status, from)) {
			continue
		}
		for _, n := range e.Next {
			if strings.EqualFold(n, to) {
				return true
			}
		}
	}
	return false
}

func lcBlankPtr(p *string) bool { return p == nil || strings.TrimSpace(*p) == "" }

func lcToIs(o *lcOutcome, targets ...string) bool {
	for _, t := range targets {
		if strings.EqualFold(o.Req.To, t) {
			return true
		}
	}
	return false
}

// lcKnownMismatches lists every confirmed mismatch, each with the narrowest
// predicate that explains it; see PILOT.md, Findings and Exclusions. An entry
// that matches nothing fails the test (stale exclusion).
var lcKnownMismatches = []lcKnown{
	{
		ID: "F-25", Class: "spec-ambiguity", Facets: []string{"allowed", "exit"},
		Summary: "decision change-status requires --note on its legal arcs into Rejected, Superseded and Deprecated; no verb spec designates them reason-required (F-20)",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "decision" && o.Model.Allowed && o.Prod.Exit == 2 && lcBlankPtr(o.Req.Note) &&
				lcToIs(o, "Rejected", "Superseded", "Deprecated") && lcProdArc("decision", o.From, o.Req.To) &&
				strings.Contains(o.Prod.Stderr, "requires a reason")
		},
	},
	{
		ID: "F-36", Class: "production-bug", Facets: []string{"exit"},
		Summary: "decision change-status answers an illegal pair into Rejected, Superseded or Deprecated with 2 (missing note) instead of 4 (lifecycle-transitions#req:state-machine-strictness)",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "decision" && o.Model.Reason == "invalid-transition" && o.Prod.Exit == 2 && lcBlankPtr(o.Req.Note) &&
				lcToIs(o, "Rejected", "Superseded", "Deprecated") && !lcProdArc("decision", o.From, o.Req.To) &&
				strings.Contains(o.Prod.Stderr, "requires a reason") && !o.Prod.TreeChanged
		},
	},
	{
		ID: "F-26", Class: "production-bug", Facets: []string{"allowed", "exit"},
		Summary: "decision matrix drift: production accepts Draft → Approved, Draft → Rejected (skipping review) and In Review → Draft, which decision#status-lifecycle does not have (F-19)",
		Match: func(o *lcOutcome) bool {
			if o.Fx.Kind != "decision" || o.Model.Reason != "invalid-transition" || o.Prod.Exit != 0 {
				return false
			}
			return (o.From == "Draft" && lcToIs(o, "Approved", "Rejected")) || (o.From == "In Review" && lcToIs(o, "Draft"))
		},
	},
	{
		// Draft → Rejected exists only in production (F-26) and is
		// reason-required there (F-25): without a note production says 2 where
		// the model, lacking the arc, says 4.
		ID: "F-26", Class: "production-bug", Facets: []string{"exit"},
		Summary: "decision Draft → Rejected without a note: production's extra arc is reason-required (2); the model lacks the arc (4)",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "decision" && o.From == "Draft" && lcToIs(o, "Rejected") && o.Model.Reason == "invalid-transition" &&
				o.Prod.Exit == 2 && lcBlankPtr(o.Req.Note) && strings.Contains(o.Prod.Stderr, "requires a reason") && !o.Prod.TreeChanged
		},
	},
	{
		ID: "F-27", Class: "model-bug", Facets: []string{"exit"},
		Summary: "on a pair the issue or seed matrix lacks, the model answers the missing argument (2); the verb specs require 4 for any other pair, which production gives",
		Match: func(o *lcOutcome) bool {
			if o.Model.Exit != 2 || o.Prod.Exit != 4 || lcProdArc(o.Fx.Kind, o.From, o.Req.To) || o.Prod.TreeChanged {
				return false
			}
			switch o.Fx.Kind {
			case "issue":
				return (o.Model.Reason == "severity-required" || o.Model.Reason == "rejection-reason-required") &&
					strings.Contains(o.Prod.Stderr, "invalid transition")
			case "seed":
				return o.Model.Reason == "note-required" && strings.Contains(o.Prod.Stderr, "is not a legal source")
			}
			return false
		},
	},
	{
		ID: "F-37", Class: "model-bug", Facets: []string{"exit"},
		Summary: "decision: on an illegal pair with an unresolvable --successor the model answers 2; production checks the matrix first (4), as state-machine-strictness reads (plan and lesson check the successor first, F-17)",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "decision" && o.Model.Reason == "successor-unresolved" && o.Prod.Exit == 4 &&
				!lcProdArc("decision", o.From, o.Req.To) && strings.Contains(o.Prod.Stderr, "invalid transition") && !o.Prod.TreeChanged
		},
	},
	{
		ID: "F-28", Class: "production-bug", Facets: []string{"exit"},
		Summary: "feature --to=draft and --to=planned exit 2; the REQ lists both as recognized values and the matrix text gives `Approved → Draft` as exit 4",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "feature" && lcToIs(o, "Draft", "Planned") && o.Model.Reason == "invalid-transition" &&
				o.Prod.Exit == 2 && strings.Contains(o.Prod.Stderr, "is not a legal target") && !o.Prod.TreeChanged
		},
	},
	{
		ID: "F-29", Class: "spec-ambiguity", Facets: []string{"exit"},
		Summary: "idea --to=draft exits 2 (not user-settable), as the Flags table says; the model follows the REQ and answers 4 (F-21)",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "idea" && lcToIs(o, "Draft") && o.Model.Reason == "invalid-transition" &&
				o.Prod.Exit == 2 && strings.Contains(o.Prod.Stderr, "is not a user-settable Idea target") && !o.Prod.TreeChanged
		},
	},
	{
		ID: "F-30", Class: "production-bug (spec contradiction)", Facets: []string{"allowed", "exit"},
		Summary: "a feature-request Idea with a local promoted Feature cannot reach Rejected or Stale: the post-sync derivation restores the band status and the verb exits 10, against the verb's ACs (exit 0)",
		Match: func(o *lcOutcome) bool {
			if o.Fx.Kind != "idea" || o.Req.IdeaType != "feature-request" || o.Req.PromotesTo != "local" ||
				!lcToIs(o, "Rejected", "Stale") || !o.Model.Allowed || o.Prod.Exit != 10 || o.Prod.TreeChanged {
				return false
			}
			want := "requested \"" + o.Model.To + "\" but still reads **Status:** \"" + o.From + "\""
			return strings.Contains(o.Prod.Stderr, "transition did not persist") && strings.Contains(o.Prod.Stderr, want)
		},
	},
	{
		ID: "F-35", Class: "production-bug", Facets: []string{"allowed", "exit"},
		Summary: "decision → Superseded with an Approved, committed successor exits 10: the verb writes **Supersedes:** on the successor and its own immutability lint (against HEAD) rejects it",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "decision" && strings.HasSuffix(o.Fx.Shape, "-committed") && lcToIs(o, "Superseded") &&
				o.Model.Allowed && o.Prod.Exit == 10 && !o.Prod.TreeChanged &&
				strings.Contains(o.Prod.Stderr, "D-immutability-once-accepted") && strings.Contains(o.Prod.Stderr, "**Supersedes:**")
		},
	},
	{
		ID: "F-07", Class: "spec-ambiguity", Facets: []string{"allowed", "exit"},
		Summary: "amendedFrom is a model-only input: production cannot know a Feature's entry band and allows Amending → Stable",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "feature" && o.Req.AmendedFrom != nil && o.Model.Reason == "amending-band-mismatch" && o.Prod.Exit == 0
		},
	},
	{
		ID: "F-32", Class: "model-bug", Facets: []string{"exit", "unmodelled-exit-1"},
		Summary: "a Plan whose on-disk status is miscased (`draft`) fails the specified preflight lint (exit 1, P-006) before any transition logic; the model has no lint-dirty input",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "plan" && o.From == "draft" && o.Prod.Exit == 1 && !o.Prod.TreeChanged &&
				strings.Contains(o.Prod.Stderr, "preflight lint failed") && strings.Contains(o.Prod.Stderr, "P-006")
		},
	},
	{
		ID: "F-33", Class: "model-bug", Facets: []string{"other-files"},
		Summary: "decision → Superseded also writes **Supersedes:** <predecessor> on the successor (decision#req:supersedes-bidirectional); the model has no such effect",
		Match: func(o *lcOutcome) bool {
			if o.Fx.Kind != "decision" || !lcToIs(o, "Superseded") || o.Prod.Exit != 0 || o.Req.Successor == nil {
				return false
			}
			succ := "spec/decisions/" + strings.TrimSpace(*o.Req.Successor) + ".md"
			return slices.Equal(o.Prod.OtherEdits, []string{succ + "|-**Supersedes:** —|+**Supersedes:** " + o.Fx.ID})
		},
	},
	{
		ID: "F-31", Class: "production-bug", Facets: []string{"note-footer-glued"},
		Summary: "a new ## Resolution note is followed directly by the footer line, with no blank line, so Markdown renders the footer inside the note's paragraph",
		Match: func(o *lcOutcome) bool {
			return o.Prod.Exit == 0 && !lcBlankPtr(o.Req.Note) && slices.Contains([]string{"decision", "plan", "lesson"}, o.Fx.Kind)
		},
	},
	{
		ID: "X-1", Class: "out-of-scope", Facets: []string{"allowed"},
		Summary: "coordination-branch refusal of a legal Plan arc (see the X-1 entry below)",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "plan" && o.Fx.Shape == "Approved-coordinated" && o.Model.Allowed && o.Prod.Exit == 1
		},
	},
	{
		ID: "X-1", Class: "out-of-scope", Facets: []string{"exit", "unmodelled-exit-1"},
		Summary: "a Plan with a **Coordination:** branch the invocation is not on is refused with Conflict (1), legal arc or not (plan#coordination-branch); the model has no coordination input (PILOT.md scope)",
		Match: func(o *lcOutcome) bool {
			return o.Fx.Kind == "plan" && o.Fx.Shape == "Approved-coordinated" && o.Prod.Exit == 1 &&
				!o.Prod.TreeChanged && strings.Contains(o.Prod.Stderr, "is coordinated on example/elsewhere@plans")
		},
	},
}

// lcArcPrerequisites lists the arcs both matrices have that no sweep variant
// can take on the staged fixtures, each with the prerequisite it needs. The
// table check and the repeat property fail on any other arc with no success.
var lcArcPrerequisites = map[string]string{
	"idea Approved → Specifying": "a feature-request Idea enters the derived band only with a promoting Feature (cli/idea/change-status#req:derived-band-precondition); the Approved fixtures promote nothing",
}

// lcKnownTableDiffs maps an exact table difference to its finding id.
var lcKnownTableDiffs = map[string]string{
	"decision Approved → Deprecated noteRequired: model false, production true":     "F-25",
	"decision Approved → Superseded noteRequired: model false, production true":     "F-25",
	"decision In Review → Rejected noteRequired: model false, production true":      "F-25",
	`decision arcs: production has "Draft → Approved", model does not`:              "F-26",
	`decision arcs: production has "Draft → Rejected", model does not`:              "F-26",
	`decision arcs: production has "In Review → Draft", model does not`:             "F-26",
	`decision initial-only: model has "Draft", production does not`:                 "F-26",
	`feature recognized-but-not-settable: production has "Draft", model does not`:   "F-28",
	`feature recognized-but-not-settable: production has "Planned", model does not`: "F-28",
	`feature targets: model has "Draft", production does not`:                       "F-28",
	`feature targets: model has "Planned", production does not`:                     "F-28",
	`idea recognized-but-not-settable: production has "Draft", model does not`:      "F-29",
	`idea targets: model has "Draft", production does not`:                          "F-29",
}
