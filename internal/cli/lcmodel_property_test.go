package cli

// Property tests of the `change-status` commands on production code alone (no
// Lean model). They run in every `go test`, unlike the differential test. The
// properties come from the shared lifecycle-transitions contract
// (spec/features/cli/lifecycle-transitions) and from each command's own help:
//
//   - no matrix has a self-loop (REQ not-idempotent);
//   - every status is reachable from the status `<kind> new` writes, unless it
//     has no predecessor at all (a legacy or initial-only value) or a Plan's
//     lint-derived execution band;
//   - a terminal status refuses every --to, and any refusal writes nothing
//     (exit != 0 leaves the tree byte-identical);
//   - every --to value a command's --note help calls reason-required is
//     refused (exit 2) without a note or with a blank one, and accepted with
//     one, from every status that has an arc to it;
//   - an allowed transition repeated verbatim is refused with exit 4 and
//     writes nothing (re-running on the current status is not idempotent).

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/lifecycle"
	"github.com/specscore/specscore-cli/pkg/plan"
)

// TestLifecycleModelProperty_Matrix checks the matrix-only properties.
func TestLifecycleModelProperty_Matrix(t *testing.T) {
	lcIsolate(t)
	for _, kind := range lcKinds {
		edges := lcProdEdges(kind)
		next := map[string][]string{}
		var noPredecessor []string
		for _, e := range edges {
			next[e.Status] = e.Next
			if len(e.Previous) == 0 {
				noPredecessor = append(noPredecessor, e.Status)
			}
			if slices.Contains(e.Next, e.Status) {
				t.Errorf("%s: self-loop %s → %s (REQ not-idempotent)", kind, e.Status, e.Status)
			}
		}
		initial := lcInitialStatus(t, kind)
		start := initial
		// A seed's `new` writes lowercase `queued`; its matrix spells it Queued
		// and the command reads it case-insensitively (cli/sidekick/change-status).
		for s := range next {
			if strings.EqualFold(s, initial) {
				start = s
			}
		}
		if _, ok := next[start]; !ok {
			t.Errorf("%s: `new` writes %q, which the matrix does not know", kind, initial)
			continue
		}
		reached := map[string]bool{start: true}
		queue := []string{start}
		for len(queue) > 0 {
			s := queue[0]
			queue = queue[1:]
			for _, n := range next[s] {
				if !reached[n] {
					reached[n] = true
					queue = append(queue, n)
				}
			}
		}
		for _, e := range edges {
			switch {
			case reached[e.Status], slices.Contains(noPredecessor, e.Status):
			case kind == "plan" && plan.IsExecutionBandStatus(lifecycle.Status(e.Status)):
			default:
				t.Errorf("%s: status %q is unreachable from %q (the `new` status)", kind, e.Status, start)
			}
		}
	}
}

// lcPropertyFixtures stages one checked template per (kind, status) plus the
// unchecked terminal ones the refusal property needs.
func lcPropertyFixtures(t *testing.T, base string) []lcFixture {
	t.Helper()
	var fx []lcFixture
	for _, s := range []string{"Draft", "In Review", "Approved", "Rejected", "Stale"} {
		fx = append(fx, lcIdeaFixture(t, base, "fr-none-"+s, s, "feature-request", "none", "", true))
	}
	for _, s := range []string{"Specifying", "Specified", "Implementing", "Implemented"} {
		fx = append(fx, lcIdeaFixture(t, base, "fr-cross-"+s, s, "feature-request", "cross-repo", "", true))
	}
	for _, s := range []string{"Draft", "In Review", "Approved", "Implementing", "Stable", "Amending", "Rejected", "Deprecated", "Planned"} {
		fx = append(fx, lcFeatureFixture(t, base, s, true))
	}
	for _, s := range []string{"Draft", "In Review", "Approved", "Executing", "Blocked", "Implemented", "Failed"} {
		fx = append(fx, lcPlanFixture(t, base, s, true))
	}
	for _, s := range []string{"Rejected", "Withdrawn", "Superseded", "Deprecated"} {
		fx = append(fx, lcPlanFixture(t, base, s, false))
	}
	for _, s := range []string{"Draft", "In Review", "Approved"} {
		fx = append(fx, lcDecisionFixture(t, base, s, true))
	}
	for _, s := range []string{"Rejected", "Superseded", "Deprecated"} {
		fx = append(fx, lcDecisionFixture(t, base, s, false))
	}
	fx = append(fx, lcSeedFixture(t, base, "queued", true))
	for _, s := range []string{"Implemented", "Rejected", "Stale"} {
		fx = append(fx, lcSeedFixture(t, base, s, false))
	}
	for _, s := range []string{"planning", "queued", "in_progress", "blocked", "complete", "failed", "aborted"} {
		fx = append(fx, lcTaskFixture(t, base, s))
	}
	for _, s := range []string{"open", "investigating", "resolved", "rejected"} {
		fx = append(fx, lcIssueFixture(t, base, s, "medium"))
	}
	for _, s := range []string{"Recorded", "Stated", "Enforced", "Withdrawn", "Superseded"} {
		fx = append(fx, lcLessonFixture(t, base, s, "plain"))
	}
	return fx
}

// lcNoteRequiredTargets parses a change-status command's --note help for the
// targets it calls reason-required ("required for --to=withdrawn and
// --to=superseded").
func lcNoteRequiredTargets(t *testing.T, kind string) []string {
	t.Helper()
	f := lcChangeStatusCommand(t, kind).Flags().Lookup("note")
	if f == nil {
		return nil
	}
	usage := f.Usage
	i := strings.Index(usage, "required for")
	if i < 0 {
		return nil
	}
	clause := usage[i:]
	if j := strings.IndexAny(clause, ";)"); j >= 0 {
		clause = clause[:j]
	}
	var out []string
	for _, m := range regexp.MustCompile(`--to=([A-Za-z_ ]+?)(?:,|\s+and|$)`).FindAllStringSubmatch(clause, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

// lcFirstAllowed runs the kind's flag variants for (fixture, to) in order and
// returns the first that production accepts, discovering the flags a
// transition needs without transcribing any rule.
func lcFirstAllowed(t *testing.T, fx lcFixture, to, work string) (lcCase, lcObs, bool) {
	t.Helper()
	for _, v := range lcVariants(fx.Kind) {
		c := lcCase{Label: v.Label, To: to, Seq: -1}
		v.Apply(&c, fx)
		if o := lcRun(t, fx, c, work); o.Exit == 0 {
			return c, o, true
		}
	}
	return lcCase{}, lcObs{}, false
}

func TestLifecycleModelProperty_Behavior(t *testing.T) {
	// About three minutes: it stages ~60 projects and runs every --to against
	// each. The lifecycle-differential workflow runs it; the module-wide
	// `go test ./...` skips it unless asked.
	if testing.Short() || os.Getenv("LIFECYCLE_PROPERTIES") != "1" {
		t.Skip("set LIFECYCLE_PROPERTIES=1 to run the behavioural lifecycle properties")
	}
	lcIsolate(t)
	fixtures := lcPropertyFixtures(t, t.TempDir())
	work := filepath.Join(t.TempDir(), "work")

	for _, fx := range fixtures {
		next := map[string][]string{}
		var statuses []string
		for _, e := range lcProdEdges(fx.Kind) {
			next[e.Status] = e.Next
			statuses = append(statuses, e.Status)
		}
		// Refusals write nothing; terminal statuses refuse everything.
		// The seed verb matches the on-disk status case-insensitively (its ACs;
		// `sidekick new` writes `queued`, F-14); the other verbs match exactly.
		terminal := len(next[fx.From]) == 0
		if fx.Kind == "seed" {
			for st, n := range next {
				if strings.EqualFold(st, fx.From) && len(n) > 0 {
					terminal = false
				}
			}
		}
		for _, to := range append(slices.Clone(statuses), "bogus") {
			for _, v := range lcVariants(fx.Kind) {
				c := lcCase{Label: v.Label, To: to, Seq: -1}
				v.Apply(&c, fx)
				o := lcRun(t, fx, c, work)
				if o.Exit != 0 && o.TreeChanged {
					t.Errorf("%s/%s --to=%s (%s): refused with exit %d but changed the tree", fx.Kind, fx.Shape, to, v.Label, o.Exit)
				}
				if terminal && o.Exit == 0 {
					t.Errorf("%s/%s is terminal but --to=%s (%s) was accepted", fx.Kind, fx.Shape, to, v.Label)
				}
			}
		}
		if !fx.Checked {
			continue
		}
		// Reason-required targets, per the command's own --note help.
		for _, target := range lcNoteRequiredTargets(t, fx.Kind) {
			canonical := ""
			for _, n := range next[fx.From] {
				if strings.EqualFold(n, target) {
					canonical = n
				}
			}
			if canonical == "" {
				continue
			}
			ok, okObs, found := lcFirstAllowed(t, fx, canonical, work)
			if !found {
				t.Errorf("%s/%s → %s: no flag variant is accepted", fx.Kind, fx.Shape, canonical)
				continue
			}
			if ok.Note == nil || strings.TrimSpace(*ok.Note) == "" {
				t.Errorf("%s/%s → %s: accepted without a note, though --note help calls it required (%s)", fx.Kind, fx.Shape, canonical, okObs.Stdout)
				continue
			}
			for _, note := range []*string{nil, lcStr("   ")} {
				c := ok
				c.Note = note
				if o := lcRun(t, fx, c, work); o.Exit != 2 || o.TreeChanged {
					t.Errorf("%s/%s → %s with note %v: exit %d (changed=%v), want 2 and no write", fx.Kind, fx.Shape, canonical, note, o.Exit, o.TreeChanged)
				}
			}
		}
		// Every legal arc: repeating the accepted call is refused (exit 4) and
		// writes nothing.
		for _, to := range next[fx.From] {
			c, _, found := lcFirstAllowed(t, fx, to, work)
			if !found {
				// Plan/Idea arcs whose preconditions this fixture does not meet
				// (e.g. an Idea's derived band without a promoting Feature).
				continue
			}
			first := lcRun(t, fx, c, work)
			if first.Exit != 0 {
				t.Errorf("%s/%s → %s: accepted once, refused (%d) on a fresh copy", fx.Kind, fx.Shape, to, first.Exit)
				continue
			}
			artifact := fx.Artifact
			for _, e := range first.Effects {
				if dir, ok := strings.CutPrefix(e, "relocate|"); ok {
					artifact = dir + pathBase(fx.Artifact)
				}
			}
			if artifact != fx.Artifact {
				continue // relocated: a repeat resolves no artifact (exit 3), outside this property
			}
			again := lcRunOn(t, fx, c, work, artifact)
			if again.Exit != 4 || again.TreeChanged {
				t.Errorf("%s/%s → %s repeated: exit %d (changed=%v), want 4 and no write", fx.Kind, fx.Shape, to, again.Exit, again.TreeChanged)
			}
		}
	}
}
