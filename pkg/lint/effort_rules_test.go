package lint

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/effort"
)

func TestEffortRulesChecker_ValidAndNeverAutoCompletes(t *testing.T) {
	specRoot := t.TempDir()
	parentPath := filepath.Join(specRoot, "efforts", "parent-effort", "README.md")
	childPath := filepath.Join(specRoot, "efforts", "child-effort", "README.md")
	for _, p := range []string{filepath.Dir(parentPath), filepath.Dir(childPath)} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	parentDoc := `---
format: https://specscore.org/effort-specification
status: Active
---

# Effort: Parent Effort

**Type:** feature
**Lifecycle:** Active
**Execution:** idle
**Readiness:** ready
**Attention:** none
**Epic:** —
**Parent:** —
**Depends on:** —
**Projects:** —
**Stage:** M1
**Date:** 2026-12-06
**Owner:** @alex
`
	childDoc := `---
format: https://specscore.org/effort-specification
status: Completed
---

# Effort: Child Effort

**Type:** feature
**Lifecycle:** Completed
**Execution:** idle
**Readiness:** ready
**Attention:** none
**Epic:** —
**Parent:** parent-effort
**Depends on:** —
**Projects:** —
**Stage:** M1
**Date:** 2026-12-06
**Owner:** @alex
**Completed by:** @alex
**Completed at:** 2026-12-06
`
	if err := os.WriteFile(parentPath, []byte(parentDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childPath, []byte(childDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	c := newEffortRulesChecker()
	if c.name() != "effort-immutable-type" || c.severity() != "error" {
		t.Fatalf("unexpected checker metadata: %s/%s", c.name(), c.severity())
	}

	violations, err := Lint(Options{SpecRoot: specRoot, Rules: effortRuleIDs, Fix: true})
	if err != nil {
		t.Fatalf("Lint: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations, got %v", violations)
	}

	// E15 invariant: lint --fix MUST NEVER auto-complete parent-effort even though all children are Completed.
	after, err := os.ReadFile(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), "**Lifecycle:** Active") {
		t.Fatalf("E15 violated: parent-effort was auto-mutated by lint --fix:\n%s", string(after))
	}
}

func TestEffortRulesChecker_ReportsViolationsAndErrors(t *testing.T) {
	specRoot := t.TempDir()
	// Empty spec tree returns nil, nil (standalone I3).
	c := newEffortRulesChecker()
	if v, err := c.check(specRoot); err != nil || len(v) != 0 {
		t.Fatalf("empty check = (%v, %v), want nil nil", v, err)
	}

	badPath := filepath.Join(specRoot, "efforts", "broken", "README.md")
	if err := os.MkdirAll(filepath.Dir(badPath), 0o755); err != nil {
		t.Fatal(err)
	}
	badDoc := `---
format: https://specscore.org/effort-specification
status: Completed
---

# Effort: Broken

**Type:** bogus
**Lifecycle:** Completed
**Execution:** idle
**Readiness:** ready
**Attention:** none
`
	if err := os.WriteFile(badPath, []byte(badDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := c.check(specRoot)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if len(v) < 2 {
		t.Fatalf("expected EF-002 and EF-006 violations, got %v", v)
	}

	// Discover errors propagate cleanly for both epic and effort calls.
	orig := effortDiscoverFn
	t.Cleanup(func() { effortDiscoverFn = orig })

	effortDiscoverFn = func(_, kind string) ([]effort.Artifact, error) {
		if kind == "epic" {
			return nil, errors.New("epic read fail")
		}
		return nil, nil
	}
	if _, err := c.check(specRoot); err == nil {
		t.Fatal("expected epic discover error")
	}

	effortDiscoverFn = func(_, kind string) ([]effort.Artifact, error) {
		if kind == "effort" {
			return nil, errors.New("effort read fail")
		}
		return nil, nil
	}
	if _, err := c.check(specRoot); err == nil {
		t.Fatal("expected effort discover error")
	}
}
