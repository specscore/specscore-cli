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
	for name, tc := range map[string]struct{ block, want string }{
		"unknown provider": {"formal:\n  lean5:\n    projects: [lean]\n", "invalid formal block: formal.lean5: unknown formal provider"},
		"empty block":      {"formal:\n", "invalid formal block: formal: is empty"},
		"empty projects":   {"formal:\n  lean4:\n    projects: []\n", "invalid formal block: formal.lean4.projects: must be a non-empty list"},
		"missing dir":      {"formal:\n  lean4:\n    projects: [nope]\n", `invalid formal block: formal.lean4.projects[0]: "nope" does not exist`},
		"dotdot":           {"formal:\n  lean4:\n    projects: ['../x']\n", `invalid formal block: formal.lean4.projects[0]: "../x" contains a ` + "`..`" + ` segment`},
		// An extension yaml cannot decode generically must not hide a merged null.
		"extension key":         {"x-build-matrix:\n  ? [linux, amd64]\n  : release\ndefaults: &defaults {formal: null}\n<<: *defaults\n", "invalid formal block: formal: is empty"},
		"top-level complex key": {"? [linux, amd64]\n: release\ndefaults: &defaults {formal: {lean4: {projects: [missing-proofs]}}}\n<<: *defaults\n", "invalid formal block: formal.lean4.projects[0]: \"missing-proofs\" does not exist"},
		"duplicate formal key":  {"formal: {lean4: {projects: [lean]}}\nformal: null\n", "invalid formal block: formal: duplicate key"},
		"null item":             {"formal:\n  lean4:\n    projects: [lean, null]\n", "invalid formal block: formal.lean4.projects[1]: must be a non-empty string path, not null"},
	} {
		t.Run(name, func(t *testing.T) {
			root := formalizesProject(t, lean, tc.block)
			withCwd(t, root)
			_, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
			var exitErr *exitcode.Error
			if err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState {
				t.Fatalf("malformed block must fail with exit 4: %v", err)
			}
			if !strings.Contains(err.Error(), "specscore.yaml: "+tc.want) {
				t.Fatalf("error %q lacks %q", err, tc.want)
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
	if err := checkFormalConfigs(root, nil); err != nil {
		t.Fatalf("a non-formal config error is not the formal check's to report: %v", err)
	}
}

// A missing REQ is reported with the line of its own directive, even when
// other citations in the file fail too (review finding 3).
func TestCodeDeps_CheckMissingFormalizesTargetNamesItsLine(t *testing.T) {
	root := formalizesProject(t, leanDoc("feature/credits#req:missing"), "")
	withCwd(t, root)
	_, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	if err == nil || !strings.Contains(err.Error(), "lean/Properties.lean:2: specscore:spec/features/credits#REQ:missing") && !strings.Contains(err.Error(), "lean/Properties.lean:2: ") {
		t.Fatalf("diagnostic must carry the directive line: %v", err)
	}
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A malformed formal: block in a project nested below the working directory
// fails --check, from the repository root as from inside the project (review
// finding 1).
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formal-config-errors-fail-check
func TestCodeDeps_CheckFailsOnMalformedFormalBlockOfNestedProject(t *testing.T) {
	root := writeNestedMonorepo(t)
	writeFiles(t, root, map[string]string{
		"examples/w/specscore.yaml":      projectdef.SchemaHeader + "\n\nproject:\n  title: W\nformal:\n  lean5:\n    projects: [lean]\n",
		"examples/w/lean/lean-toolchain": "x\n",
		"examples/w/lean/P.lean":         "theorem t : True := trivial\n",
	})
	withCwd(t, root)
	_, _, err := runCode(t, "deps", "--check", "--path", "examples/w/lean/*.lean")
	var exitErr *exitcode.Error
	if err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState {
		t.Fatalf("from the repository root: want exit 4, got %v", err)
	}
	for _, want := range []string{"examples/w/specscore.yaml", "invalid formal block: formal.lean5: unknown formal provider"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("diagnostic %q lacks %q", err, want)
		}
	}
	withCwd(t, filepath.Join(root, "examples", "w"))
	_, _, err = runCode(t, "deps", "--check")
	if err == nil || !strings.Contains(err.Error(), "formal.lean5: unknown formal provider") {
		t.Fatalf("from inside the project: %v", err)
	}
	// A well-formed block in the nested project passes from the root.
	writeFiles(t, root, map[string]string{"examples/w/specscore.yaml": projectdef.SchemaHeader + "\n\nproject:\n  title: W\nformal:\n  lean4:\n    projects: [examples/w/lean]\n"})
	withCwd(t, root)
	if _, _, err := runCode(t, "deps", "--check", "--path", "examples/w/lean/*.lean"); err != nil {
		t.Fatalf("well-formed nested block: %v", err)
	}
}

// Links that name one REQ share one row however they are spelled; the same
// spelling in two nested projects is two rows (review finding 5).
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestCodeDeps_FormalizesIndexGroupsByResolvedTarget(t *testing.T) {
	root := writeNestedMonorepo(t)
	line := func(target string) string { return "-- specscore:" + "formalizes " + target + "\n" }
	writeFiles(t, root, map[string]string{
		"examples/x/specscore.yaml":                 "project:\n  title: X\n",
		"examples/x/spec/features/credit/README.md": "# Feature: Credit\n\n#### REQ: paid\n",
		"examples/w/lean/A.lean":                    line("feature/credit#req:paid") + line("https://specscore.org/github.com/acme/mono/examples/w/spec/features/credit#req:paid"),
		"examples/x/lean/A.lean":                    line("feature/credit#req:paid"),
	})
	withCwd(t, root)
	out, _, err := runCode(t, "deps", "--check", "--path", "examples/**/*.lean")
	if err != nil {
		t.Fatal(err)
	}
	index := out[strings.Index(out, "formalizes:"):]
	if strings.Count(index, "#req:paid\n") != 2 {
		t.Fatalf("want two rows (one per project), got:\n%s", index)
	}
	if !strings.Contains(index, "examples/w/lean/A.lean:1\n    examples/w/lean/A.lean:2\n") || !strings.Contains(index, "examples/x/lean/A.lean:1\n") {
		t.Fatalf("the two spellings in w must share a row:\n%s", index)
	}
}

// A checkout that holds only nested projects (no specscore.yaml or spec/features
// at its root) still fails --check on a nested malformed block (review round 3).
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formal-config-errors-fail-check
func TestCodeDeps_CheckNestedFormalBlockWithNoRootProject(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"examples/w/specscore.yaml":      projectdef.SchemaHeader + "\n\nformal:\n  lean5:\n    projects: [lean]\n",
		"examples/w/lean/lean-toolchain": "x\n",
		"examples/w/lean/P.lean":         "theorem t : True := trivial\n",
	})
	withCwd(t, root)
	_, _, err := runCode(t, "deps", "--check", "--path", "examples/w/lean/*.lean")
	var exitErr *exitcode.Error
	if err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState {
		t.Fatalf("want exit 4, got %v", err)
	}
	if !strings.Contains(err.Error(), "examples/w/specscore.yaml: invalid formal block: formal.lean5: unknown formal provider") {
		t.Fatalf("diagnostic: %v", err)
	}
}

// A missing target of formalizes directives is named with the line of each of
// them; a legacy citation of the same anchor keeps the old one-per-file format,
// so projects that never opt in see the output they always saw (review round 4).
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:formalizes-links-checked-and-indexed
func TestCodeDeps_CheckMissingTargetNamesFormalizesLines(t *testing.T) {
	root := formalizesProject(t, "-- specscore:feature/credits#req:missing\n"+leanDoc("feature/credits#req:missing", "feature/credits#req:missing"), "")
	withCwd(t, root)
	_, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	if err == nil || !strings.Contains(err.Error(), "lean/Properties.lean:3,8: specscore:spec/features/credits#req:missing: ") {
		t.Fatalf("the formalizes lines are listed in one diagnostic: %v", err)
	}
	if strings.Count(err.Error(), "req:missing") != 1 {
		t.Fatalf("one diagnostic per file and target: %v", err)
	}
}

// Without a formalizes directive the diagnostic is the one it always was.
func TestCodeDeps_CheckLegacyMissingTargetKeepsOldDiagnostic(t *testing.T) {
	root := formalizesProject(t, "-- specscore:feature/credits#req:missing\n-- specscore:feature/credits#req:missing\n", "")
	withCwd(t, root)
	_, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	want := "source citation validation failed:\nlean/Properties.lean: specscore:spec/features/credits#req:missing: "
	if err == nil || !strings.HasPrefix(err.Error(), want) || strings.Count(err.Error(), "req:missing") != 1 {
		t.Fatalf("legacy diagnostic changed: %v", err)
	}
}

// A legacy comment is read as on origin/main, with no formal: block or
// formalizes directive in the project (review round 5).
func TestCodeDeps_CheckLegacyURLThenShortCitationUsesShort(t *testing.T) {
	root := formalizesProject(t, "-- https://specscore.org/github.com/acme/credits/spec/features/missing#req:x see specscore:feature/credits#req:paid-first\n", "")
	withCwd(t, root)
	out, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	if err != nil || out != "spec/features/credits#req:paid-first\n" {
		t.Fatalf("output %q, err %v", out, err)
	}
}

// A specscore.yaml that cannot be parsed fails --check with exit 4, naming the
// file and YAML's line. origin/main ignored the read error; a missing brace is
// an ordinary typo (review round 9).
func TestCodeDeps_CheckFailsOnUnparseableConfig(t *testing.T) {
	root := formalizesProject(t, leanDoc("feature/credits#req:paid-first"), "formal: {lean4: {projects: [lean]}\n")
	withCwd(t, root)
	_, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check")
	var exitErr *exitcode.Error
	if err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState {
		t.Fatalf("an unparseable config must fail with exit 4: %v", err)
	}
	if !strings.Contains(err.Error(), "specscore.yaml: ") || !strings.Contains(err.Error(), "line") {
		t.Fatalf("error %q must name the file and the line", err)
	}
	// A merge that refers to itself is a config error, not a crash.
	root = formalizesProject(t, leanDoc("feature/credits#req:paid-first"), "<<: &loop {<<: *loop}\n")
	withCwd(t, root)
	if _, _, err := runCode(t, "deps", "--path=lean/*.lean", "--check"); err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState {
		t.Fatalf("a merge cycle must fail with exit 4: %v", err)
	}
}

// A misplaced schema header must not let a bad formal block pass --check
// (review round 10).
func TestCodeDeps_CheckValidatesFormalWhateverTheHeaderSays(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"document marker": func(c string) string { return "---\n" + c },
		"no header":       func(c string) string { return strings.TrimPrefix(c, projectdef.SchemaHeader+"\n") },
	} {
		t.Run(name, func(t *testing.T) {
			root := formalizesProject(t, leanDoc("feature/credits#req:paid-first"), "formal: {lean4: {projects: []}}\n")
			path := filepath.Join(root, projectdef.SpecConfigFile)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(edit(string(data))), 0o644); err != nil {
				t.Fatal(err)
			}
			withCwd(t, root)
			_, _, err = runCode(t, "deps", "--path=lean/*.lean", "--check")
			var exitErr *exitcode.Error
			if err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != exitcode.InvalidState || !strings.Contains(err.Error(), "invalid formal block") {
				t.Fatalf("a bad formal block must fail with exit 4: %v", err)
			}
		})
	}
}
