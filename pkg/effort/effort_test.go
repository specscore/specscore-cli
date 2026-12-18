package effort

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validEpicDoc = `---
format: https://specscore.org/epic-specification
status: Active
---

# Epic: Sneat Dev MVP

**Lifecycle:** Active
**Execution:** running
**Readiness:** ready
**Attention:** none
**Parent:** —
**Depends on:** —
**Projects:** sneat-dev, specscore
**Stage:** M1
**Date:** 2026-12-06
**Owner:** @alex
`

const validEffortDoc = `---
format: https://specscore.org/effort-specification
status: Active
---

# Effort: Specs Core Alignment

**Type:** feature
**Lifecycle:** Active
**Execution:** running
**Readiness:** ready
**Attention:** informational
**Epic:** sneat-dev-mvp
**Parent:** —
**Depends on:** —
**Projects:** specscore
**Stage:** M1
**Date:** 2026-12-06
**Owner:** @alex
`

func TestParseAndDiscover(t *testing.T) {
	specRoot := t.TempDir()

	// Standalone compatibility (I3): missing directories return empty, no error.
	if epics, err := Discover(specRoot, "epic"); err != nil || len(epics) != 0 {
		t.Fatalf("Discover empty epic = (%v, %v), want empty nil", epics, err)
	}
	if efforts, err := Discover(specRoot, "effort"); err != nil || len(efforts) != 0 {
		t.Fatalf("Discover empty effort = (%v, %v), want empty nil", efforts, err)
	}

	// Seed valid epic, hidden dir, empty dir without README, and two valid efforts (to exercise sort).
	for _, p := range []string{
		filepath.Join(specRoot, "epics", ".hidden"),
		filepath.Join(specRoot, "epics", "no-readme"),
		filepath.Join(specRoot, "epics", "sneat-dev-mvp"),
		filepath.Join(specRoot, "efforts", "specs-core-alignment"),
		filepath.Join(specRoot, "efforts", "alpha-effort"),
	} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(specRoot, "epics", "sneat-dev-mvp", "README.md"), []byte(validEpicDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specRoot, "efforts", "specs-core-alignment", "README.md"), []byte(validEffortDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specRoot, "efforts", "alpha-effort", "README.md"), []byte(validEffortDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	epics, err := Discover(specRoot, "epic")
	if err != nil || len(epics) != 1 {
		t.Fatalf("Discover epics = (%d, %v), want 1 nil", len(epics), err)
	}
	efforts, err := Discover(specRoot, "effort")
	if err != nil || len(efforts) != 2 || efforts[0].Slug != "alpha-effort" {
		t.Fatalf("Discover efforts = (%d, %v), want 2 sorted nil", len(efforts), err)
	}
	if findings := Validate(epics, efforts); len(findings) != 0 {
		t.Fatalf("Validate valid artifacts = %v, want 0", findings)
	}
	if epics[0].Title != "Sneat Dev MVP" || len(epics[0].Projects) != 2 || epics[0].Stage != "M1" {
		t.Fatalf("unexpected epic parse: %+v", epics[0])
	}
	if efforts[0].EffortType != "feature" || efforts[0].Epic != "sneat-dev-mvp" || efforts[0].Owner != "@alex" {
		t.Fatalf("unexpected effort parse: %+v", efforts[0])
	}
}

func TestDiscoverErrors(t *testing.T) {
	// Regular file where directory is expected causes ReadDir error.
	f := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Discover(f, "effort"); err == nil {
		t.Fatal("expected ReadDir error on non-directory specRoot")
	}

	// Directory named README.md causes ReadFile error.
	specRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(specRoot, "efforts", "broken", "README.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Discover(specRoot, "effort"); err == nil {
		t.Fatal("expected ReadFile error when README.md is a directory")
	}
}

func TestParseEdgeCases(t *testing.T) {
	raw := "# Plain Title Without Prefix\n**Completed by:** @alex\n**Completed at:** 2026-12-06\n**Depends on:** a, -, b\n"
	a := Parse("effort", "plain", "efforts/plain/README.md", []byte(raw))
	if a.Title != "Plain Title Without Prefix" || a.TitlePrefix != "" {
		t.Fatalf("unexpected title parse: %+v", a)
	}
	if a.CompletedBy != "@alex" || a.CompletedAt != "2026-12-06" || len(a.DependsOn) != 2 {
		t.Fatalf("unexpected fields: %+v", a)
	}
}

func TestValidateInvariantsAndCycles(t *testing.T) {
	epics := []Artifact{
		{
			Kind: "epic", Slug: "BAD_SLUG", File: "epics/BAD_SLUG/README.md",
			Format: "https://example.com/wrong", TitlePrefix: "Plan",
			Lifecycle: "Bogus", Execution: "bad", Readiness: "nope", Attention: "loud",
			Parent: "missing-epic", DependsOn: []string{"missing-dep"},
		},
		{
			Kind: "epic", Slug: "ep-a", File: "epics/ep-a/README.md",
			Format: EpicFormatURL, TitlePrefix: "Epic",
			Lifecycle: "Completed", Execution: "idle", Readiness: "ready", Attention: "none",
			Parent: "ep-b", DependsOn: []string{"ep-b"},
		},
		{
			Kind: "epic", Slug: "ep-b", File: "epics/ep-b/README.md",
			Format: EpicFormatURL, TitlePrefix: "Epic",
			Lifecycle: "Active", Execution: "running", Readiness: "ready", Attention: "none",
			Parent: "ep-a", DependsOn: []string{"ep-a"},
		},
		{
			Kind: "epic", Slug: "ep-ok", File: "epics/ep-ok/README.md",
			Format: EpicFormatURL, TitlePrefix: "Epic",
			Lifecycle: "Active", Execution: "idle", Readiness: "ready", Attention: "none",
			Parent: "ep-b",
		},
	}

	efforts := []Artifact{
		{
			Kind: "effort", Slug: "BAD_EF", File: "efforts/BAD_EF/README.md",
			Format: "wrong", TitlePrefix: "Task", EffortType: "invalid",
			Lifecycle: "Bad", Execution: "bad", Readiness: "bad", Attention: "bad",
			Epic: "unknown-epic", Parent: "unknown-parent", DependsOn: []string{"unknown-dep"},
		},
		{
			Kind: "effort", Slug: "ef-a", File: "efforts/ef-a/README.md",
			Format: EffortFormatURL, TitlePrefix: "Effort", EffortType: "feature",
			Lifecycle: "Completed", Execution: "idle", Readiness: "ready", Attention: "none",
			Parent: "ef-b", DependsOn: []string{"ef-b"},
		},
		{
			Kind: "effort", Slug: "ef-b", File: "efforts/ef-b/README.md",
			Format: EffortFormatURL, TitlePrefix: "Effort", EffortType: "bugfix",
			Lifecycle: "Active", Execution: "running", Readiness: "ready", Attention: "none",
			Parent: "ef-a", DependsOn: []string{"ef-c"},
		},
		{
			Kind: "effort", Slug: "ef-c", File: "efforts/ef-c/README.md",
			Format: EffortFormatURL, TitlePrefix: "Effort", EffortType: "ops",
			Lifecycle: "Active", Execution: "idle", Readiness: "ready", Attention: "none",
			DependsOn: []string{"ef-a", "ef-b"},
		},
	}

	findings := Validate(epics, efforts)
	rules := map[string]bool{}
	for _, f := range findings {
		rules[f.Rule] = true
	}
	for _, want := range []string{
		"epic-immutable-type", "epic-separated-state", "epic-parent-acyclic", "epic-depends-acyclic", "epic-explicit-completion",
		"effort-immutable-type", "effort-valid-type", "effort-separated-state", "effort-parent-acyclic", "effort-depends-acyclic", "effort-explicit-completion",
	} {
		if !rules[want] {
			t.Errorf("expected finding for rule %s; got rules=%v findings=%v", want, rules, findings)
		}
	}

	// Non-cyclic parent chain and non-cyclic diamond dep graph return false for cycles.
	linear := map[string]Artifact{
		"root":     {Slug: "root"},
		"left":     {Slug: "left", DependsOn: []string{"root"}},
		"right":    {Slug: "right", DependsOn: []string{"root"}},
		"child":    {Slug: "child", Parent: "root", DependsOn: []string{"left", "right"}},
		"dangling": {Slug: "dangling", Parent: "ghost"},
	}
	if hasParentCycle("child", linear) || hasParentCycle("dangling", linear) {
		t.Fatal("expected no parent cycle on linear/dangling chains")
	}
	if hasDepCycle("child", linear) {
		t.Fatal("expected no dep cycle on diamond DAG")
	}
}

func TestComputeProgressAndCompletionSuggestion(t *testing.T) {
	parent := Artifact{
		Kind: "effort", Slug: "parent", Lifecycle: "Active", Stage: "M1",
		DependsOn: []string{"prereq"},
	}
	prereqOpen := Artifact{Kind: "effort", Slug: "prereq", Lifecycle: "Active"}
	childDone := Artifact{Kind: "effort", Slug: "c1", Parent: "parent", Lifecycle: "Completed", CompletedBy: "@alex", CompletedAt: "2026-12-06"}

	// Blocked by open prerequisite -> completion NOT suggested.
	p1 := ComputeProgress(parent, []Artifact{parent, prereqOpen, childDone}, 2, 3)
	if p1.ChildTotal != 1 || p1.ChildCompleted != 1 || len(p1.ActiveBlockers) != 1 || p1.CompletionSuggested {
		t.Fatalf("unexpected blocked progress: %+v", p1)
	}

	// Prerequisite completed -> completion IS suggested, while parent lifecycle stays Active (E15).
	prereqDone := Artifact{Kind: "effort", Slug: "prereq", Lifecycle: "Completed"}
	p2 := ComputeProgress(parent, []Artifact{parent, prereqDone, childDone}, 2, 3)
	if !p2.CompletionSuggested || p2.VerifiedOutcomes != 2 || p2.NonStaleACs != 3 || p2.Stage != "M1" {
		t.Fatalf("unexpected ready-to-complete progress: %+v", p2)
	}
	if parent.Lifecycle != "Active" {
		t.Fatalf("ComputeProgress must never mutate parent lifecycle, got %q", parent.Lifecycle)
	}
	if !strings.Contains(EffortFormatURL, "effort-specification") {
		t.Fatal("unexpected format URL")
	}
}
