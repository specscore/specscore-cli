package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/exitcode"
	"github.com/specscore/specscore-cli/pkg/projectdef"
)

const creditsFeature = "# Feature: Credits\n\n#### REQ: no-overdraft\n\n#### REQ: paid-first\n\n## Acceptance Criteria\n\n### AC: total\n"

// formalizesProject lays out a Lean proposition file the way the wallet example
// does and returns the project root. Lines are built by concatenation so this
// file carries no real citation.
func formalizesProject(t *testing.T, lean string, config string) string {
	t.Helper()
	root := t.TempDir()
	if err := projectdef.WriteSpecConfig(root, projectdef.SpecConfig{Project: &projectdef.ProjectConfig{Host: "github.com", Org: "acme", Repo: "credits"}}); err != nil {
		t.Fatal(err)
	}
	if config != "" {
		if err := os.WriteFile(filepath.Join(root, projectdef.SpecConfigFile), []byte(projectdef.SchemaHeader+"\n\nproject:\n  host: github.com\n  org: acme\n  repo: credits\n"+config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("spec/features/credits/README.md", creditsFeature)
	write("lean/lean-toolchain", "leanprover/lean4:v4.36.0\n")
	write("lean/Properties.lean", lean)
	return root
}

func leanDoc(targets ...string) string {
	var b strings.Builder
	for i, target := range targets {
		b.WriteString("/-- Proposition.\n-- specscore:" + "formalizes " + target + "\n-/\ntheorem t" + string(rune('a'+i)) + " : True := trivial\n\n")
	}
	return b.String()
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestCodeDeps_CheckFormalizesListsReverseIndex(t *testing.T) {
	root := formalizesProject(t, leanDoc("feature/credits#req:paid-first", "feature/credits#req:paid-first", "feature/credits#ac:total"), "")
	withCwd(t, root)
	out, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	if err != nil {
		t.Fatalf("live formalizes links must pass --check: %v", err)
	}
	want := "spec/features/credits#ac:total\nspec/features/credits#req:paid-first\n\n" +
		"formalizes:\n  spec/features/credits#ac:total\n    lean/Properties.lean:12\n" +
		"  spec/features/credits#req:paid-first\n    lean/Properties.lean:2\n    lean/Properties.lean:7\n"
	if out != want {
		t.Fatalf("output =\n%s\nwant\n%s", out, want)
	}

	// --type plan and --type doc leave the Feature-only index out.
	out, _, err = runCode(t, "deps", "--path=lean/*.lean", "--type=plan")
	if err != nil || strings.Contains(out, "formalizes:") {
		t.Fatalf("--type plan: %q %v", out, err)
	}
	out, _, err = runCode(t, "deps", "--path=lean/*.lean", "--type=feature")
	if err != nil || !strings.Contains(out, "formalizes:") {
		t.Fatalf("--type feature: %q %v", out, err)
	}
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestCodeDeps_CheckRejectsUnresolvableFormalizesTargets(t *testing.T) {
	root := formalizesProject(t, leanDoc("feature/credits#req:missing", "plan/credits#req:x", "feature/credits"), "")
	withCwd(t, root)
	_, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	if err == nil {
		t.Fatal("unresolvable formalizes targets must fail --check")
	}
	var exitErr *exitcode.Error
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState {
		t.Fatalf("exit code: %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"req:missing", "lean/Properties.lean:", "formalizes target must be a REQ or an AC"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("diagnostic %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "unknown source relation") {
		t.Fatalf("formalizes is a known relation: %s", msg)
	}
}

// A tree with no formalizes directive prints exactly what it did before.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestCodeDeps_NoFormalizesOutputUnchanged(t *testing.T) {
	root := formalizesProject(t, "theorem t : True := trivial\n-- specscore:"+"implements feature/credits#req:paid-first\n", "")
	withCwd(t, root)
	out, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	if err != nil || out != "spec/features/credits#req:paid-first\n" {
		t.Fatalf("output = %q, err = %v", out, err)
	}
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formal-config-errors-fail-check
func TestCodeDeps_CheckFailsOnMalformedFormalBlock(t *testing.T) {
	lean := leanDoc("feature/credits#req:paid-first")
	for name, block := range map[string]string{
		"unknown provider": "formal:\n  lean5:\n    projects: [lean]\n",
		"empty block":      "formal:\n",
		"empty projects":   "formal:\n  lean4:\n    projects: []\n",
		"missing dir":      "formal:\n  lean4:\n    projects: [nope]\n",
		"dotdot":           "formal:\n  lean4:\n    projects: ['../x']\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := formalizesProject(t, lean, block)
			withCwd(t, root)
			_, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
			var exitErr *exitcode.Error
			if err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState {
				t.Fatalf("malformed block must fail with exit 4: %v", err)
			}
			if !strings.Contains(err.Error(), "specscore.yaml: invalid formal block: formal") {
				t.Fatalf("error does not name the formal entry: %v", err)
			}
		})
	}
}

// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formal-config-errors-fail-check
func TestCodeDeps_CheckAcceptsWellFormedAndAbsentFormalBlock(t *testing.T) {
	lean := leanDoc("feature/credits#req:paid-first")
	for name, block := range map[string]string{
		"absent":      "",
		"well formed": "formal:\n  lean4:\n    projects: [lean]\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := formalizesProject(t, lean, block)
			withCwd(t, root)
			if _, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Outside a project, and with another config problem, the formal check stays
// out of the way: the existing diagnostics apply.
func TestCodeDeps_CheckFormalConfigIgnoresNonFormalProblems(t *testing.T) {
	dir := t.TempDir()
	withCwd(t, dir)
	if _, _, err := runCode(t, "deps", "--check"); err != nil {
		t.Fatalf("no files, no project: %v", err)
	}
	root := formalizesProject(t, leanDoc("feature/credits#req:paid-first"), "")
	if err := os.WriteFile(filepath.Join(root, projectdef.SpecConfigFile), []byte("no header\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	withCwd(t, root)
	if err := checkFormalConfig(); err != nil {
		t.Fatalf("a non-formal config error is not the formal check's to report: %v", err)
	}
}
