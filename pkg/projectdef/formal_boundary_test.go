package projectdef

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// checkout makes a git checkout whose origin is github.com/acme/mono, with a
// project nested at examples/w and a sibling Lean project at examples/lean.
// config is the nested project's specscore.yaml body below the header.
func checkout(t *testing.T, config string) (top, nested string) {
	t.Helper()
	top = t.TempDir()
	gitRun(t, top, "init", "-q")
	gitRun(t, top, "remote", "add", "origin", "https://github.com/acme/mono.git")
	writeFormalFile(t, filepath.Join(top, "examples", "lean", "lean-toolchain"), "x\n")
	writeFormalFile(t, filepath.Join(top, "examples", "w", "lean", "lean-toolchain"), "x\n")
	writeFormalFile(t, filepath.Join(top, "examples", "w", SpecConfigFile), SchemaHeader+"\n\n"+config)
	return top, filepath.Join(top, "examples", "w")
}

// A nested project that shares the checkout's origin identity is bounded by
// the checkout root, and its paths are relative to it, as same-repository
// links are (review finding 6).
func TestFormalPathsOfNestedProjectAreCheckoutRelative(t *testing.T) {
	_, nested := checkout(t, lean4Block("examples/lean", "examples/w/lean"))
	cfg, err := readFormal(nested)
	if err != nil {
		t.Fatalf("a project sharing the checkout's identity resolves paths from the checkout root: %v", err)
	}
	if got := cfg.Formal.Providers[FormalProviderLean4].Projects; len(got) != 2 {
		t.Fatalf("projects = %v", got)
	}
	// A symlink to a sibling inside the checkout stays inside the boundary.
	_, nested = checkout(t, lean4Block("examples/w/alias"))
	if err := os.Symlink(filepath.Join(filepath.Dir(nested), "lean"), filepath.Join(nested, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := readFormal(nested); err != nil {
		t.Fatalf("in-checkout symlink: %v", err)
	}
	// A path that is only valid relative to the nested directory is not found.
	_, nested = checkout(t, lean4Block("lean"))
	if _, err := readFormal(nested); err == nil || !strings.Contains(err.Error(), `"lean" does not exist`) {
		t.Fatalf("paths are checkout-relative, so `lean` is missing: %v", err)
	}
}

// A project that is independently identified (its declared identity is not the
// checkout's origin) is a repository of its own, bounded by its directory.
func TestFormalPathsOfIndependentProjectStayInItsDirectory(t *testing.T) {
	cfgBody := "project:\n  host: github.com\n  org: other\n  repo: vendored\n" + lean4Block("lean")
	_, nested := checkout(t, cfgBody)
	if _, err := readFormal(nested); err != nil {
		t.Fatalf("own-directory paths: %v", err)
	}
	// Its sibling inside the same checkout is outside its boundary.
	cfgBody = "project:\n  host: github.com\n  org: other\n  repo: vendored\n" + lean4Block("link")
	top, nested := checkout(t, cfgBody)
	if err := os.Symlink(filepath.Join(top, "examples", "lean"), filepath.Join(nested, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := readFormal(nested); err == nil || !strings.Contains(err.Error(), "outside the repository root") {
		t.Fatalf("an independent project must not reach its sibling: %v", err)
	}
	// Likewise a project outside git.
	root := formalRoot(t, lean4Block("specs/credits/formal"))
	if _, err := readFormal(root); err != nil {
		t.Fatal(err)
	}
}

// The path spelling that passes the shape check is the one looked up on disk
// (review finding 7).
func TestFormalBackslashSeparatorsAreLookedUpAsSlashes(t *testing.T) {
	root := formalRoot(t, lean4Block(`specs\credits\formal`))
	if _, err := readFormal(root); err != nil {
		t.Fatalf("a backslash path that passes the shape check must resolve: %v", err)
	}
}

// Two entries that name the same directory are caught by directory identity,
// not by string comparison: a case variant on a case-insensitive volume, or a
// symlink alias.
func TestFormalOverlapUsesDirectoryIdentity(t *testing.T) {
	root := formalRoot(t, lean4Block("specs/credits/formal", "SPECS/credits/formal"))
	probe := filepath.Join(root, "SPECS")
	if _, err := os.Stat(probe); err != nil {
		t.Skip("case-sensitive volume: the case variant names another directory")
	}
	if _, err := readFormal(root); err == nil || !strings.Contains(err.Error(), "duplicates or nests") {
		t.Fatalf("case variants of one directory must overlap: %v", err)
	}
}

// The pinned toolchain must be a regular file inside the boundary (review
// finding 9).
func TestFormalToolchainMustBeRegularFileInsideRepository(t *testing.T) {
	root := formalRoot(t, lean4Block("specs/credits/other"))
	outside := t.TempDir()
	writeFormalFile(t, filepath.Join(outside, "lean-toolchain"), "x\n")
	if err := os.MkdirAll(filepath.Join(root, "specs", "credits", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "lean-toolchain"), filepath.Join(root, "specs", "credits", "other", "lean-toolchain")); err != nil {
		t.Fatal(err)
	}
	if _, err := readFormal(root); err == nil || !strings.Contains(err.Error(), "lean-toolchain") {
		t.Fatalf("a toolchain symlink pointing outside the repository must be rejected: %v", err)
	}
}

// A checkout with no origin gives its project no identity, and no identity is
// not a shared one: paths stay relative to the project's own directory (review
// round 3).
func TestFormalPathsStayInProjectWhenCheckoutHasNoOrigin(t *testing.T) {
	top := t.TempDir()
	gitRun(t, top, "init", "-q")
	nested := filepath.Join(top, "examples", "w")
	writeFormalFile(t, filepath.Join(nested, "lean", "lean-toolchain"), "x\n")
	writeFormalFile(t, filepath.Join(nested, SpecConfigFile), SchemaHeader+"\n\n"+lean4Block("lean"))
	if _, err := readFormal(nested); err != nil {
		t.Fatalf("no origin, no shared identity: %v", err)
	}
}

// YAML aliases are resolved before the entries are validated.
func TestFormalAliasesAreResolved(t *testing.T) {
	root := formalRoot(t, "paths:\n  lean: &lean specs/credits/formal\nformal:\n  lean4:\n    projects: [*lean]\n")
	if _, err := readFormal(root); err != nil {
		t.Fatalf("an alias to a valid path: %v", err)
	}
	root = formalRoot(t, "shared: &list [specs/credits/formal]\nformal:\n  lean4:\n    projects: *list\n")
	if _, err := readFormal(root); err != nil {
		t.Fatalf("a list alias: %v", err)
	}
	root = formalRoot(t, "formal:\n  lean4:\n    projects: [&p specs/credits/formal, *p]\n")
	if _, err := readFormal(root); err == nil || !strings.Contains(err.Error(), "formal.lean4.projects[1]") || !strings.Contains(err.Error(), "duplicates or nests") {
		t.Fatalf("the duplicate behind the alias is reported: %v", err)
	}
	root = formalRoot(t, "formal:\n  lean4:\n    projects: [&p null, *p]\n")
	if _, err := readFormal(root); err == nil || !strings.Contains(err.Error(), "must be a non-empty string path, not null") {
		t.Fatalf("an alias to null is still null: %v", err)
	}
}

// A top-level alias to null is an empty block, not an absent one.
func TestFormalBlockAliasToNullIsEmpty(t *testing.T) {
	root := formalRoot(t, "empty: &empty null\nformal: *empty\n")
	_, err := readFormal(root)
	if fe, ok := AsFormalConfigError(err); !ok || fe.Entry != "formal" {
		t.Fatalf("formal: *empty must be a hard error naming formal: %v", err)
	}
}

// presence is decided on the merged mapping, so a formal inherited through a
// YAML merge is still checked (review round 5).
func TestFormalBlockThroughMergeIsChecked(t *testing.T) {
	for name, body := range map[string]string{
		"merged null":      "defaults: &defaults {formal: null}\n<<: *defaults\n",
		"merged empty":     "defaults: &defaults {formal: {}}\n<<: *defaults\n",
		"merged then null": "empty: &e null\ndefaults: &defaults {formal: *e}\n<<: *defaults\n",
		"complex key":      "grade:\n  values: [draft]\n  ? [a, b]\n  : ignored\ndefaults: &defaults {formal: null}\n<<: *defaults\n",
		"unknown provider": "defaults: &defaults {formal: {lean5: {projects: [x]}}}\n<<: *defaults\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := formalRoot(t, body)
			_, err := readFormal(root)
			if _, ok := AsFormalConfigError(err); !ok {
				t.Fatalf("an inherited formal block must be checked: %v", err)
			}
		})
	}
	root := formalRoot(t, "defaults: &defaults {formal: {lean4: {projects: [specs/credits/formal]}}}\n<<: *defaults\n")
	if cfg, err := readFormal(root); err != nil || cfg.Formal == nil {
		t.Fatalf("a valid inherited block loads: %+v %v", cfg.Formal, err)
	}
}

// A null identity field is unset, exactly as the decoder reads it, so the
// project inherits it from the checkout's origin and paths stay checkout-relative
// (review round 9).
func TestNullIdentityFieldIsUnset(t *testing.T) {
	for _, field := range []string{"org: null", "org: ~", "org:"} {
		_, nested := checkout(t, "project: {"+field+"}\n"+lean4Block("proofs"))
		writeFormalFile(t, filepath.Join(nested, "proofs", "lean-toolchain"), "x\n")
		if _, err := ReadFormalConfig(nested); err == nil || !strings.Contains(err.Error(), `"proofs" does not exist`) {
			t.Errorf("%s: proofs is checked at the checkout root: %v", field, err)
		}
	}
}
