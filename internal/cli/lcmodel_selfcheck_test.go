package cli

import (
	"slices"
	"testing"
)

// TestLifecycleModelHarnessSelfCheck is a negative control for the
// comparator: each case breaks one production effect and checks that the
// facet that guards it fires. It needs no oracle.
func TestLifecycleModelHarnessSelfCheck(t *testing.T) {
	note, index := "duplicate of D-2", "spec/decisions/README.md"
	table := lcKindTable{
		Kind: "decision", NoteFlag: "resolution", StatusSurface: "body", SuccessorFlag: true,
		Transitions: []lcArc{{From: "In Review", To: "Rejected", Effects: []lcEffect{
			{Effect: "status-rewrite", Surface: "body", From: "In Review", To: "Rejected"},
			{Effect: "relocate", Dir: "spec/decisions/archived/"},
			{Effect: "index-sync", Index: &index},
		}}},
	}
	fx := lcFixture{Kind: "decision", ID: "D-1", Artifact: "spec/decisions/D-1.md", From: "Draft"}
	req := lcRequest{From: "Draft", To: "Rejected", Note: &note}
	refused := lcResult{Allowed: false, Exit: 4}
	good := lcObs{
		SuccessFrom: "Draft", SuccessTo: "Rejected", Status: "Rejected", OwnerRow: true,
		Effects: []string{"relocate|spec/decisions/archived/", "resolution-note|" + note, "status-rewrite|body|Draft|Rejected"},
	}

	// The allowance mismatch (F-26) is all a correct write produces.
	if got := lcCompare(fx, req, refused, good, table); !slices.Equal(got, []string{"allowed", "exit"}) {
		t.Fatalf("correct write: facets %v, want [allowed exit]", got)
	}
	breakers := map[string]func(o *lcObs){
		"target-effects": func(o *lcObs) { // Resolution note dropped
			o.Effects = []string{"relocate|spec/decisions/archived/", "status-rewrite|body|Draft|Rejected"}
		},
		"status-field-missing": func(o *lcObs) { o.StatusLost = true },
		"index-row":            func(o *lcObs) { o.OwnerRow = false },
	}
	for facet, brk := range breakers {
		o := good
		o.Effects = slices.Clone(good.Effects)
		brk(&o)
		if got := lcCompare(fx, req, refused, o, table); !slices.Contains(got, facet) {
			t.Errorf("%s: facets %v lack it", facet, got)
		}
	}

	const idx = "spec/decisions/README.md"
	rows := map[string]bool{
		"| ID | Title | Status |\n|---|---|---|\n| [D-1](D-1.md) | x | Rejected |\n":                                true,
		"| ID | Title | Status |\n|---|---|---|\n| [D-10](D-10.md) | x | Rejected |\n":                              false, // another artifact
		"| ID | Title | Status |\n|---|---|---|\n| [D-1](D-1.md) | Rejected | Draft |\n":                            false, // status in the wrong column
		"- 2026-12-11 — [D-1](archived/D-1.md) — Rejected — dup\n":                                                  false, // link targets another path
		"| ID | Title | Status |\n|---|---|---|\n| [D-1](other/D-1.md) | x | Rejected |\n":                          false,
		"| ID | Title | Status |\n|---|---|---|\n| [D-1](D-1.md) | x | Rejected (old) |\n":                          false,
		"| ID | Title | Status |\n|---|---|---|\n| [D-1](D-1.md) | x | Rejected |\n| [D-2](D-2.md) | y | Draft |\n": true,
	}
	for content, want := range rows {
		if got := lcHasIndexRow([]byte(content), idx, "spec/decisions/D-1.md", "Rejected"); got != want {
			t.Errorf("lcHasIndexRow(%q) = %v, want %v", content, got, want)
		}
	}
	if !lcHasIndexRow([]byte("- 2026-12-11 — [D-1](D-1.md) — Rejected — dup\n"), "spec/decisions/archived/README.md", "spec/decisions/archived/D-1.md", "Rejected") {
		t.Error("archive list item not matched")
	}
	// Observer level: a transition that drops the frontmatter `status:` (or
	// the body line) while the other surface carries the new status is caught
	// by lcObserve itself, not only by the comparator.
	const art = "spec/ideas/seeds/s.md"
	sfx := lcFixture{Kind: "seed", ID: "s", Artifact: art, From: "queued"}
	before := map[string][]byte{art: []byte("---\nstatus: queued\n---\n\n# S\n\n**Status:** queued\n")}
	for name, next := range map[string]string{
		"frontmatter dropped": "---\n---\n\n# S\n\n**Status:** Rejected\n",
		"body dropped":        "---\nstatus: Rejected\n---\n\n# S\n",
	} {
		o := lcObserve(sfx, art, before, map[string][]byte{art: []byte(next)}, 0, "s: queued → Rejected\n", "")
		if !o.StatusLost {
			t.Errorf("%s: StatusLost not set", name)
		}
	}
	kept := lcObserve(sfx, art, before, map[string][]byte{art: []byte("---\nstatus: Rejected\n---\n\n# S\n\n**Status:** Rejected\n")}, 0, "s: queued → Rejected\n", "")
	if kept.StatusLost || kept.StatusSplit {
		t.Errorf("both fields kept: lost=%v split=%v", kept.StatusLost, kept.StatusSplit)
	}
	if got := lcOwnerIndex("spec/plans/p/README.md"); got != "spec/plans/README.md" {
		t.Errorf("owner of a directory README = %s", got)
	}
}
