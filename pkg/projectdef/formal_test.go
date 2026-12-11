package projectdef

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// formalProject writes specscore.yaml with the given body below the header
// into a fresh directory with a Lean project at specs/credits/formal and
// returns the directory.
func formalRoot(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	writeFormalFile(t, filepath.Join(root, "specs", "credits", "formal", "lean-toolchain"), "leanprover/lean4:v4.36.0\n")
	writeFormalFile(t, filepath.Join(root, SpecConfigFile), SchemaHeader+"\n\n"+body)
	return root
}

func writeFormalFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func lean4Block(paths ...string) string {
	var b strings.Builder
	b.WriteString("formal:\n  lean4:\n    projects:\n")
	for _, p := range paths {
		fmt.Fprintf(&b, "      - %q\n", p)
	}
	return b.String()
}

func TestReadSpecConfigWithoutFormalBlock(t *testing.T) {
	root := formalRoot(t, "project:\n  title: T\n")
	cfg, err := ReadSpecConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Formal != nil {
		t.Fatalf("an absent block must leave formal checking off: %+v", cfg.Formal)
	}
	// Even with no Lean project on disk and no toolchain anywhere.
	bare := t.TempDir()
	writeFormalFile(t, filepath.Join(bare, SpecConfigFile), SchemaHeader+"\n")
	if cfg, err := ReadSpecConfig(bare); err != nil || cfg.Formal != nil {
		t.Fatalf("bare project: %+v %v", cfg.Formal, err)
	}
}

func TestReadSpecConfigLoadsLean4Project(t *testing.T) {
	root := formalRoot(t, lean4Block("specs/credits/formal"))
	cfg, err := ReadSpecConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Formal == nil || strings.Join(cfg.Formal.ProviderNames(), ",") != "lean4" {
		t.Fatalf("formal = %+v", cfg.Formal)
	}
	if got := cfg.Formal.Providers[FormalProviderLean4].Projects; len(got) != 1 || got[0] != "specs/credits/formal" {
		t.Fatalf("projects = %v", got)
	}
	// The block survives a write and read back.
	out := t.TempDir()
	writeFormalFile(t, filepath.Join(out, "specs", "credits", "formal", "lean-toolchain"), "x\n")
	if err := WriteSpecConfig(out, cfg); err != nil {
		t.Fatal(err)
	}
	again, err := ReadSpecConfig(out)
	if err != nil || again.Formal == nil || again.Formal.Providers[FormalProviderLean4].Projects[0] != "specs/credits/formal" {
		t.Fatalf("round trip: %+v %v", again.Formal, err)
	}
}

// The project's own root may be the Lean project, as in a nested example.
func TestReadSpecConfigAllowsRootAsFormalProject(t *testing.T) {
	root := t.TempDir()
	writeFormalFile(t, filepath.Join(root, "lean-toolchain"), "x\n")
	writeFormalFile(t, filepath.Join(root, SpecConfigFile), SchemaHeader+"\n\n"+lean4Block("."))
	if _, err := ReadSpecConfig(root); err != nil {
		t.Fatal(err)
	}
}

func TestReadSpecConfigRejectsMalformedFormalBlocks(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		setup func(t *testing.T, root string)
		want  string
	}{
		{"null block", "formal:\n", nil, "formal: is empty"},
		{"empty mapping", "formal: {}\n", nil, "formal: is empty"},
		{"scalar block", "formal: lean4\n", nil, "formal: must be a mapping"},
		{"unknown provider", "formal:\n  lean5:\n    projects: [a]\n", nil, "formal.lean5: unknown formal provider"},
		{"provider not a mapping", "formal:\n  lean4: [a]\n", nil, "formal.lean4: must be a mapping"},
		{"provider null", "formal:\n  lean4:\n", nil, "formal.lean4: must be a mapping"},
		{"no projects key", "formal:\n  lean4:\n    other: 1\n", nil, "formal.lean4.projects: must be a non-empty list"},
		{"empty projects", "formal:\n  lean4:\n    projects: []\n", nil, "formal.lean4.projects: must be a non-empty list"},
		{"projects not a list", "formal:\n  lean4:\n    projects: {a: b}\n", nil, "formal.lean4.projects: must be a non-empty list"},
		{"projects is a string", "formal:\n  lean4:\n    projects: lean\n", nil, "formal.lean4.projects: must be a non-empty list"},
		{"null item", "formal:\n  lean4:\n    projects: [specs/credits/formal, null]\n", nil, "formal.lean4.projects[1]: must be a non-empty string"},
		{"numeric item", "formal:\n  lean4:\n    projects: [specs/credits/formal, 5]\n", nil, "formal.lean4.projects[1]: must be a non-empty string"},
		{"mapping item", "formal:\n  lean4:\n    projects: [{a: b}]\n", nil, "formal.lean4.projects[0]: must be a non-empty string path, not a mapping"},
		{"duplicate projects key", "formal:\n  lean4:\n    projects: [specs/credits/formal]\n    projects: [specs/credits/formal]\n", nil, "formal.lean4: cannot be read"},
		{"nested list item", "formal:\n  lean4:\n    projects: [[a]]\n", nil, "formal.lean4.projects[0]: must be a non-empty string"},
		{"duplicate provider key", "formal:\n  lean4:\n    projects: [specs/nope]\n  lean4:\n    projects: [specs/credits/formal]\n", nil, "formal.lean4: duplicate provider key (first declared on line 4)"},
		{"empty path", lean4Block(" "), nil, "formal.lean4.projects[0]: must be a non-empty path"},
		{"absolute path", lean4Block("/etc"), nil, `formal.lean4.projects[0]: "/etc" is an absolute path`},
		{"windows drive path", lean4Block(`C:\lean`), nil, "is an absolute path"},
		{"dotdot segment", lean4Block("specs/../specs/credits/formal"), nil, "contains a `..` segment"},
		{"dotdot backslash", lean4Block(`specs\..\x`), nil, "contains a `..` segment"},
		{"missing directory", lean4Block("specs/nope"), nil, `formal.lean4.projects[0]: "specs/nope" does not exist`},
		{"missing toolchain", lean4Block("specs/credits/other"), func(t *testing.T, root string) {
			writeFormalFile(t, filepath.Join(root, "specs", "credits", "other", "README.md"), "x")
		}, `"specs/credits/other" has no lean-toolchain file`},
		{"toolchain is a directory", lean4Block("specs/credits/other"), func(t *testing.T, root string) {
			if err := os.MkdirAll(filepath.Join(root, "specs", "credits", "other", "lean-toolchain"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, "has no lean-toolchain file"},
		{"path is a file", lean4Block("specs/credits/formal/lean-toolchain"), nil, "is not a directory"},
		{"same path twice", lean4Block("specs/credits/formal", "specs/credits/formal"), nil, `formal.lean4.projects[1]: "specs/credits/formal" duplicates or nests with formal.lean4.projects[0]`},
		{"same path spelled differently", lean4Block("specs/credits/formal", "./specs/credits//formal/"), nil, "duplicates or nests"},
		{"nested path", lean4Block("specs/credits", "specs/credits/formal"), func(t *testing.T, root string) {
			writeFormalFile(t, filepath.Join(root, "specs", "credits", "lean-toolchain"), "x")
		}, "duplicates or nests"},
		{"root contains the other", lean4Block(".", "specs/credits/formal"), func(t *testing.T, root string) {
			writeFormalFile(t, filepath.Join(root, "lean-toolchain"), "x")
		}, "duplicates or nests"},
		{"symlink outside the repository", lean4Block("link"), func(t *testing.T, root string) {
			outside := t.TempDir()
			writeFormalFile(t, filepath.Join(outside, "lean-toolchain"), "x")
			if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
				t.Fatal(err)
			}
		}, "outside the repository root"},
		{"two names for one directory", lean4Block("specs/credits/formal", "alias"), func(t *testing.T, root string) {
			if err := os.Symlink(filepath.Join(root, "specs", "credits", "formal"), filepath.Join(root, "alias")); err != nil {
				t.Fatal(err)
			}
		}, "duplicates or nests"},
		{"symlink loop", lean4Block("loop"), func(t *testing.T, root string) {
			if err := os.Symlink(filepath.Join(root, "loop"), filepath.Join(root, "loop")); err != nil {
				t.Fatal(err)
			}
		}, "does not exist or cannot be resolved"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := formalRoot(t, tc.body)
			if tc.setup != nil {
				tc.setup(t, root)
			}
			_, err := ReadSpecConfig(root)
			if err == nil {
				t.Fatal("a malformed formal block must be a hard error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
			fe, ok := AsFormalConfigError(err)
			if !ok || fe.Entry == "" || !strings.Contains(err.Error(), "repo-config#req:formal-block-shape") {
				t.Fatalf("error is not a formal config error naming its entry: %v", err)
			}
		})
	}
}

// A symlink that stays inside the repository is fine, and so is a repository
// root that is itself reached through a symlink (macOS temp directories are).
func TestReadSpecConfigFollowsInRepositorySymlinks(t *testing.T) {
	root := formalRoot(t, lean4Block("alias"))
	if err := os.Symlink(filepath.Join(root, "specs", "credits", "formal"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(t.TempDir(), "via")
	if err := os.Symlink(root, via); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSpecConfig(via); err != nil {
		t.Fatal(err)
	}
}

func TestValidateOnDiskUnresolvableRoot(t *testing.T) {
	cfg := &FormalConfig{Providers: map[string]FormalProviderConfig{FormalProviderLean4: {Projects: []string{"a"}}}}
	err := cfg.ValidateOnDisk(filepath.Join(t.TempDir(), "gone"))
	if fe, ok := AsFormalConfigError(err); !ok || fe.Entry != "formal" {
		t.Fatalf("err = %v", err)
	}
}

func TestAsFormalConfigErrorIgnoresOtherErrors(t *testing.T) {
	if _, ok := AsFormalConfigError(errors.New("other")); ok {
		t.Fatal("a plain error is not a formal config error")
	}
	if _, ok := AsFormalConfigError(nil); ok {
		t.Fatal("nil is not a formal config error")
	}
}

func TestFormalBlockIsNullShapes(t *testing.T) {
	for data, want := range map[string]bool{
		"formal:\n":             true,
		"formal: ~\n":           true,
		"formal: {}\n":          false,
		"other: 1\n":            false,
		"- a\n- b\n":            false,
		"just text\n":           false,
		"":                      false,
		"formal: [unterminated": false,
		// An unrelated complex key must not hide a merged null (review round 6).
		"? [a, b]\n: ignored\ndefaults: &d {formal: null}\n<<: *d\n": true,
		"d: &d {formal: null}\n<<: [*d]\n":                           true,
		"d: &d {formal: null}\n<<: *d\nformal: {}\n":                 false,
		"a: &a {formal: {}}\nb: &b {formal: null}\n<<: [*b, *a]\n":   true,
		"a: &a {formal: {}}\nb: &b {formal: null}\n<<: [*a, *b]\n":   false,
		"x: &x ~\nformal: *x\n":                                      true,
		"<<: [1]\n":                                                  false,
		"<<: {formal: ~}\n":                                          true,
		"<<: *missing\n":                                             false,
		"[a]: 1\nformal:\n":                                          true,
	} {
		if got := formalBlockIsNull([]byte(data)); got != want {
			t.Errorf("formalBlockIsNull(%q) = %v, want %v", data, got, want)
		}
	}
}
