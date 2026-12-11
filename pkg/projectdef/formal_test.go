package projectdef

import (
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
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
	cfg, err := readFormal(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Formal != nil {
		t.Fatalf("an absent block must leave formal checking off: %+v", cfg.Formal)
	}
	// Even with no Lean project on disk and no toolchain anywhere.
	bare := t.TempDir()
	writeFormalFile(t, filepath.Join(bare, SpecConfigFile), SchemaHeader+"\n")
	if cfg, err := readFormal(bare); err != nil || cfg.Formal != nil {
		t.Fatalf("bare project: %+v %v", cfg.Formal, err)
	}
}

func TestReadSpecConfigLoadsLean4Project(t *testing.T) {
	root := formalRoot(t, lean4Block("specs/credits/formal"))
	cfg, err := readFormal(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Formal == nil || strings.Join(cfg.Formal.ProviderNames(), ",") != "lean4" {
		t.Fatalf("formal = %+v", cfg.Formal)
	}
	if got := cfg.Formal.Providers[FormalProviderLean4].Projects; len(got) != 1 || got[0] != "specs/credits/formal" {
		t.Fatalf("projects = %v", got)
	}
}

// The project's own root may be the Lean project, as in a nested example.
func TestReadSpecConfigAllowsRootAsFormalProject(t *testing.T) {
	root := t.TempDir()
	writeFormalFile(t, filepath.Join(root, "lean-toolchain"), "x\n")
	writeFormalFile(t, filepath.Join(root, SpecConfigFile), SchemaHeader+"\n\n"+lean4Block("."))
	if _, err := readFormal(root); err != nil {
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
			_, err := readFormal(root)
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
	if _, err := readFormal(via); err != nil {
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
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(data), &doc); err != nil || len(doc.Content) == 0 {
			if want {
				t.Errorf("%q does not parse", data)
			}
			continue
		}
		value, found, _ := lookupFormalKey(doc.Content[0])
		if got := found && formalBlockIsNull(value); got != want {
			t.Errorf("formal null of %q = %v, want %v", data, got, want)
		}
	}
}

// readFormal wraps ReadFormalConfig for tests written against a config value.
func readFormal(dir string) (struct{ Formal *FormalConfig }, error) {
	f, err := ReadFormalConfig(dir)
	return struct{ Formal *FormalConfig }{f}, err
}

// An extension key yaml cannot decode generically must not stop the check
// (review round 7); the merged null is found on the node tree.
func TestReadFormalConfigIgnoresUndecodableExtensions(t *testing.T) {
	root := formalRoot(t, "x-build-matrix:\n  ? [linux, amd64]\n  : release\ndefaults: &defaults {formal: null}\n<<: *defaults\n")
	if _, err := ReadFormalConfig(root); err == nil || !strings.Contains(err.Error(), "formal") {
		t.Fatalf("a merged null formal block must be an error: %v", err)
	}
	if _, err := ReadSpecConfig(root); err == nil {
		t.Skip("ReadSpecConfig accepts the file")
	}
}

// The provider mapping reads through merges and aliases like every other level.
func TestReadFormalConfigMergesInsideTheBlock(t *testing.T) {
	root := formalRoot(t, "lean-defaults: &lean-defaults {projects: [specs/credits/formal]}\nformal:\n  lean4:\n    <<: *lean-defaults\n")
	cfg, err := ReadFormalConfig(root)
	if err != nil || cfg == nil || cfg.Providers[FormalProviderLean4].Projects[0] != "specs/credits/formal" {
		t.Fatalf("provider merge: %+v %v", cfg, err)
	}
	root = formalRoot(t, "providers: &p {lean4: {projects: [specs/credits/formal]}}\nformal:\n  <<: *p\n")
	if cfg, err := ReadFormalConfig(root); err != nil || cfg == nil {
		t.Fatalf("block merge: %+v %v", cfg, err)
	}
	// An explicit key beats a merged one, and the first merge source wins.
	root = formalRoot(t, "a: &a {projects: [nowhere]}\nb: &b {projects: [specs/credits/formal]}\nformal:\n  lean4:\n    <<: [*b, *a]\n    projects: [specs/credits/formal]\n")
	if cfg, err := ReadFormalConfig(root); err != nil || cfg.Providers[FormalProviderLean4].Projects[0] != "specs/credits/formal" {
		t.Fatalf("explicit wins: %+v %v", cfg, err)
	}
	root = formalRoot(t, "formal:\n  <<: {}\n")
	if _, err := ReadFormalConfig(root); err == nil {
		t.Fatal("a block that is only an empty merge is empty")
	}
}

// Configuration and identity lookups never look at the block.
func TestReadSpecConfigIgnoresFormalBlock(t *testing.T) {
	root := formalRoot(t, "project:\n  host: github.com\n  org: acme\n  repo: orders\nformal:\n  lean5: {projects: [missing]}\n")
	cfg, err := ReadSpecConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := cfg.ProjectIdentity(); !ok || id != "github.com/acme/orders" {
		t.Fatalf("identity = %q %v", id, ok)
	}
	if _, err := ReadFormalConfig(root); err == nil {
		t.Fatal("the formal read itself still rejects it")
	}
}

func TestReadFormalConfigAbsentAndUnreadable(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadFormalConfig(dir); err == nil {
		t.Fatal("a missing file is a read error")
	}
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), "no header\n")
	if _, err := ReadFormalConfig(dir); err == nil {
		t.Fatal("a missing header is an error")
	}
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), SchemaHeader+"\n\nkey: [unterminated\n")
	if _, err := ReadFormalConfig(dir); err == nil {
		t.Fatal("bad YAML is an error")
	}
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), SchemaHeader+"\n")
	if cfg, err := ReadFormalConfig(dir); err != nil || cfg != nil {
		t.Fatalf("empty file: %+v %v", cfg, err)
	}
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), SchemaHeader+"\n\nproject: {host: x}\n")
	if cfg, err := ReadFormalConfig(dir); err != nil || cfg != nil {
		t.Fatalf("no formal key: %+v %v", cfg, err)
	}
}

// A decode the YAML library cannot survive, a duplicate key, or an undecodable
// key never panics or slips through: each is a config error naming the block
// (review round 8).
func TestReadFormalConfigNeverPanicsAndRejectsDuplicates(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"top-level complex key, merged block": {"? [linux, amd64]\n: release\ndefaults: &defaults {formal: {lean4: {projects: [missing-proofs]}}}\n<<: *defaults\n", "formal.lean4.projects[0]"},
		"provider merge and complex key":      {"d: &d {x: 1}\nformal:\n  lean4:\n    <<: *d\n    ? [a, b]\n    : r\n    projects: [specs/credits/formal]\n", "formal: cannot be read"},
		"provider complex key":                {"formal:\n  lean4:\n    ? [a, b]\n    : r\n    projects: [specs/credits/formal]\n", "formal.lean4: cannot be read"},
		"duplicate formal key":                {"formal: {lean4: {projects: [specs/credits/formal]}}\nformal: null\n", "formal: duplicate key (first declared on line 3)"},
		"duplicate provider key":              {"formal:\n  lean4: {projects: [specs/credits/formal]}\n  lean4: {projects: [specs/credits/formal]}\n", "formal.lean4: duplicate provider key"},
		"duplicate formal key in one merge":   {"d: &d\n  formal: {lean4: {projects: [specs/credits/formal]}}\n  formal: null\n<<: *d\n", "formal: duplicate key"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadFormalConfig(formalRoot(t, tc.body))
			if _, ok := AsFormalConfigError(err); !ok || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a formal config error with %q: %v", tc.want, err)
			}
		})
	}
}

// Identity and configuration decoding skip the block, wherever it sits, so
// nothing inside it can discard a project (review round 8).
func TestReadSpecConfigSkipsFormalBlockEverywhere(t *testing.T) {
	ident := "project:\n  host: github.com\n  org: acme\n  repo: mirror\n"
	for name, body := range map[string]string{
		"inside the provider": ident + "formal:\n  lean4:\n    projects: [proofs]\n    x-build-matrix:\n      ? [linux, amd64]\n      : release\n",
		"through a merge":     ident + "d: &d {formal: {lean4: {x: {? [a, b]: r}}}}\n<<: *d\n",
		"merge sequence":      ident + "a: &a {formal: {lean4: {x: {? [a, b]: r}}}}\nb: &b {k: 1}\n<<: [*b, *a]\n",
		"explicit duplicate":  ident + "formal: {a: 1}\nformal: {? [a, b]: r}\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := ReadSpecConfig(formalRoot(t, body))
			if err != nil {
				t.Fatal(err)
			}
			if id, ok := cfg.ProjectIdentity(); !ok || id != "github.com/acme/mirror" {
				t.Fatalf("identity = %q %v", id, ok)
			}
		})
	}
	// Merging something that is not a mapping, and an empty file, still decode.
	if _, err := ReadSpecConfig(formalRoot(t, "<<: 1\n")); err == nil {
		t.Log("a scalar merge is accepted")
	}
	dir := t.TempDir()
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), SchemaHeader+"\n")
	if _, err := ReadSpecConfig(dir); err != nil {
		t.Fatal(err)
	}
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), SchemaHeader+"\n\n- a\n- b\n")
	_, _ = ReadSpecConfig(dir)
}

// The boundary identity is read from the nodes, with no decode that could fail.
func TestScalarOfNeverDecodes(t *testing.T) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("{a: x, ? [k]: v, c: [1], d: &d y, e: *d, n: null, t: ~, m: }"), &doc); err != nil {
		t.Fatal(err)
	}
	m := doc.Content[0]
	for key, want := range map[string]string{"a": "x", "c": "", "e": "y", "none": "", "n": "", "t": "", "m": ""} {
		if got, err := scalarOf(m, key); err != nil || got != want {
			t.Errorf("scalarOf(%q) = %q %v, want %q (null is unset, as the decoder reads it)", key, got, err, want)
		}
	}
}

// A mapping that merges itself is a config error, not a stack overflow
// (review round 9).
func TestMergeCycleIsAConfigError(t *testing.T) {
	body := "&loop {<<: *loop}\n"
	if _, err := ReadFormalConfig(formalRoot(t, body)); !errors.Is(err, ErrSpecConfigSyntax) {
		t.Fatalf("ReadFormalConfig: %v", err)
	}
	if _, err := ReadSpecConfig(formalRoot(t, body)); err == nil {
		t.Fatal("ReadSpecConfig must report the cycle")
	}
	// A cycle inside the block, a cycle through a provider's projects merge,
	// and a cycle in the project identity are all found.
	for name, body := range map[string]string{
		"inside the block": "formal: &f {<<: *f}\n",
		"in the provider":  "formal:\n  lean4: &p {<<: *p, projects: [specs/credits/formal]}\n",
		"in the identity":  "project: &p {<<: *p}\nformal: {lean4: {projects: [specs/credits/formal]}}\n",
	} {
		if _, err := ReadFormalConfig(formalRoot(t, body)); !errors.Is(err, ErrSpecConfigSyntax) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A shared anchor merged twice is not a cycle.
	if _, err := ReadFormalConfig(formalRoot(t, "d: &d {k: 1}\nformal:\n  lean4:\n    <<: [*d, *d]\n    projects: [specs/credits/formal]\n")); err != nil {
		t.Fatalf("a diamond is fine: %v", err)
	}
}

// Unparseable YAML is reported, and wraps the syntax sentinel.
func TestReadFormalConfigSyntaxError(t *testing.T) {
	_, err := ReadFormalConfig(formalRoot(t, "formal: {lean4: {projects: [specs/credits/formal]}\n"))
	if !errors.Is(err, ErrSpecConfigSyntax) || !strings.Contains(err.Error(), "line") {
		t.Fatalf("a missing brace names its line: %v", err)
	}
}

// A header problem never skips formal validation; a project that has not opted
// in sees only the header error (review round 10).
func TestReadFormalConfigValidatesWhateverTheHeaderSays(t *testing.T) {
	bad := "formal: {lean4: {projects: []}}\n"
	for name, body := range map[string]string{
		"document marker before the header": "---\n" + SchemaHeader + "\n\n" + bad,
		"no header at all":                  bad,
		"wrong header":                      "# something else\n" + bad,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFormalFile(t, filepath.Join(dir, SpecConfigFile), body)
			_, err := ReadFormalConfig(dir)
			if _, ok := AsFormalConfigError(err); !ok || !strings.Contains(err.Error(), "formal.lean4.projects") {
				t.Fatalf("a bad formal block is an error whatever the header: %v", err)
			}
		})
	}
	dir := t.TempDir()
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), "project: {host: x}\n")
	if _, err := ReadFormalConfig(dir); err == nil || strings.Contains(err.Error(), "formal") {
		t.Fatalf("no formal block: only the header error, as before: %v", err)
	}
	writeFormalFile(t, filepath.Join(dir, SpecConfigFile), "")
	if _, err := ReadFormalConfig(dir); err == nil {
		t.Fatal("an empty file still has a header error")
	}
	// A valid block under a bad header is validated and reported with the
	// header error.
	root := formalRoot(t, lean4Block("specs/credits/formal"))
	writeFormalFile(t, filepath.Join(root, SpecConfigFile), "---\n"+SchemaHeader+"\n\n"+lean4Block("specs/credits/formal"))
	if cfg, err := ReadFormalConfig(root); cfg == nil || err == nil {
		t.Fatalf("valid block, bad header: %+v %v", cfg, err)
	}
}

// ReadFormalConfig keeps each listed project's resolved directory, so a reader
// can compare directories rather than spellings.
func TestFormalConfigProjectDirs(t *testing.T) {
	root := formalRoot(t, "formal:\n  lean4:\n    projects: [specs/./credits/formal/]\n")
	cfg, err := ReadFormalConfig(root)
	if err != nil || cfg == nil {
		t.Fatalf("read: %+v %v", cfg, err)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, "specs", "credits", "formal"))
	if err != nil {
		t.Fatal(err)
	}
	dirs := cfg.ProjectDirs(FormalProviderLean4)
	if len(dirs) != 1 || dirs[0].Path != "specs/credits/formal" || dirs[0].Dir != real || cfg.ProjectDirs("coq") != nil {
		t.Fatalf("ProjectDirs = %+v, want %s", dirs, real)
	}
	// A block that fails on disk keeps no directories.
	var bad FormalConfig
	bad.Providers = map[string]FormalProviderConfig{FormalProviderLean4: {Projects: []string{"specs/credits/formal", "specs/credits/formal"}}}
	if err := bad.ValidateOnDisk(root); err == nil || bad.ProjectDirs(FormalProviderLean4) != nil {
		t.Fatalf("overlapping projects: %v %+v", err, bad.ProjectDirs(FormalProviderLean4))
	}
}
