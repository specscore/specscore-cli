package lint

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// nestedLintRepo makes a git repository (origin github.com/acme/mono) and
// returns the root of a project nested at examples/w, whose specscore.yaml
// carries config.
func nestedLintRepo(t *testing.T, config string) (repo, nested string) {
	t.Helper()
	repo = t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"remote", "add", "origin", "https://github.com/acme/mono.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	nested = filepath.Join(repo, "examples", "w")
	writeMD(t, nested, "specscore.yaml", projectdef.SchemaHeader+"\n\n"+config)
	return repo, nested
}

// The Studio URL's {artifact_path} is the path from the repository root
// (studio-toolbar's URL grammar), so a Feature of a project nested at
// examples/w links to examples/w/spec/features/<slug>. check accepts that line
// and rejects the root-relative one; fix writes it.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/spec/lint#ac:nested-project-lints-clean
func TestStudioToolbar_NestedProjectUsesRepositoryPath(t *testing.T) {
	_, nested := nestedLintRepo(t, "project:\n  title: W\n")
	specRoot := filepath.Join(nested, "spec")
	want := strings.TrimRight(RenderStudioToolbar("SpecsCore.Studio", "https://specscore.studio/", "github.com", "acme", "mono", "examples/w/spec/features/credit"), "\n")
	unprefixed := strings.TrimRight(RenderStudioToolbar("SpecsCore.Studio", "https://specscore.studio/", "github.com", "acme", "mono", "spec/features/credit"), "\n")
	readme := writeStudioFeatureReadme(t, nested, "credit", "# Feature: Credit\n\n"+want+"\n\n**Status:** Draft\n")

	c := newStudioToolbarChecker().(*studioToolbarChecker)
	vs, err := c.check(specRoot)
	if err != nil {
		t.Fatal(err)
	}
	if got := findStudioToolbarViolations(vs); len(got) != 0 {
		t.Fatalf("the repository-relative toolbar must pass: %+v", got)
	}

	if err := os.WriteFile(readme, []byte("# Feature: Credit\n\n"+unprefixed+"\n\n**Status:** Draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vs, err = c.check(specRoot)
	if err != nil {
		t.Fatal(err)
	}
	if got := findStudioToolbarViolations(vs); len(got) != 1 {
		t.Fatalf("the root-relative toolbar must be flagged once: %+v", got)
	}
	if err := c.fix(specRoot); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(readme)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(string(data), "\n"); len(lines) < 3 || lines[2] != want {
		t.Fatalf("fix must write the repository-relative toolbar:\n%s", data)
	}
}

// In a nested project whose identity is the checkout's, a same-repository URL
// carries the project's directory: it names the nested project's AC, and a URL
// without that directory names a root Feature, not this project's.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/spec/lint#ac:nested-project-lints-clean
// The identity is the declared one or, when none is declared (the Lean
// wallet's shape), the git origin's.
func TestACTestCoverage_NestedProjectURLCounts(t *testing.T) {
	for _, identity := range []string{"  host: github.com\n  org: acme\n  repo: mono\n", ""} {
		_, nested := nestedLintRepo(t, "project:\n  title: W\n"+identity+"ac_test_coverage:\n  required: true\n")
		specRoot := filepath.Join(nested, "spec")
		writeMD(t, specRoot, "features/orders/README.md", acFeatureDoc("Stable", "a", "b", "c"))
		writeRootFile(t, specRoot, "a_test.go",
			"// "+"specscore:verifies https://specscore.org/github.com/acme/mono/examples/w/spec/features/orders#ac:a\n"+
				"// "+"specscore:verifies https://specscore.org/github.com/acme/mono/spec/features/orders#ac:b\n"+
				"// "+"specscore:verifies feature/orders#ac:c\n")
		acWant(t, acCheck(t, specRoot, false), "orders#ac:b")
	}
}

// A route that resolves a project to its own spec/plans/ before that
// directory exists (a nested example routed to itself by the user layer) is
// an empty Plans namespace: lint has nothing to report there and must not
// fail on the missing directory.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/spec/lint#ac:nested-project-lints-clean
func TestLint_RoutedPlansDirNotYetCreated(t *testing.T) {
	_, nested := nestedLintRepo(t, "project:\n  title: W\n")
	specRoot := filepath.Join(nested, "spec")
	writeMD(t, specRoot, "README.md", "# Spec\n\n## Open Questions\n\nNone.\n")
	res, err := LintWithResult(Options{SpecRoot: specRoot, PlansDir: filepath.Join(specRoot, "plans")})
	if err != nil {
		t.Fatalf("a routed Plans directory that does not exist yet must lint as empty: %v", err)
	}
	for _, v := range res.Violations {
		if strings.HasPrefix(v.File, "plans") {
			t.Errorf("unexpected Plans finding: %+v", v)
		}
	}
}

// An Implementation may name a Capability of a nested project by its
// repository-relative URL; the slug is the Feature path inside that project.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/spec/lint#ac:nested-project-lints-clean
func TestImplementsRef_NestedCapabilitySlug(t *testing.T) {
	ref, err := parseImplementsRef("**Implements:** https://specscore.org/github.com/acme/mono/examples/w/spec/features/cap/sub#REQ:x")
	if err != nil {
		t.Fatal(err)
	}
	if got := ref.featureSlug(); got != "cap/sub" {
		t.Errorf("featureSlug() = %q, want cap/sub", got)
	}
	if got := (implementsRef{}).featureSlug(); got != "" {
		t.Errorf("featureSlug() of an unparsed reference = %q, want empty", got)
	}
}

// A project that declares only part of its identity completes it from the
// git origin: declaring repo "other" in a checkout of acme/mono makes it
// github.com/acme/other, a repository of its own, so its toolbar path starts
// at its own root.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/spec/lint#ac:nested-project-lints-clean
func TestStudioToolbar_PartialIdentityIsItsOwnRepository(t *testing.T) {
	_, nested := nestedLintRepo(t, "project:\n  title: W\n  repo: other\n")
	want := strings.TrimRight(RenderStudioToolbar("SpecsCore.Studio", "https://specscore.studio/", "github.com", "acme", "other", "spec/features/credit"), "\n")
	writeStudioFeatureReadme(t, nested, "credit", "# Feature: Credit\n\n"+want+"\n\n**Status:** Draft\n")
	vs, err := newStudioToolbarChecker().(*studioToolbarChecker).check(filepath.Join(nested, "spec"))
	if err != nil {
		t.Fatal(err)
	}
	if got := findStudioToolbarViolations(vs); len(got) != 0 {
		t.Fatalf("the own-root toolbar must pass: %+v", got)
	}
}
