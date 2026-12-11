package sourceref

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// nestedRepo builds the Lean wallet shape: a git repository (origin
// github.com/acme/mono) whose root project has a Feature, a nested project at
// examples/w with its own specscore.yaml and Feature, a directory that looks
// like a project but has no specscore.yaml, and a vendored project that
// declares an identity of its own.
func nestedRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"specscore.yaml":                            projectdef.SchemaHeader + "\nproject:\n  title: Root\n",
		"spec/features/core/README.md":              "# Feature: Core\n\n#### REQ: base\n",
		"examples/w/specscore.yaml":                 projectdef.SchemaHeader + "\nproject:\n  title: W\n",
		"examples/w/spec/features/credit/README.md": "# Feature: Credit\n\n#### REQ: paid\n\n## Acceptance Criteria\n\n### AC: paid-first\n",
		"examples/stray/spec/features/x/README.md":  "# Feature: X\n\n#### REQ: y\n",
		"vendor/other/specscore.yaml":               projectdef.SchemaHeader + "\nproject:\n  title: Other\n  host: example.com\n  org: acme\n  repo: other\n",
		"vendor/other/spec/features/o/README.md":    "# Feature: O\n\n#### REQ: z\n",
		"vendor/partial/specscore.yaml":             projectdef.SchemaHeader + "\nproject:\n  title: Partial\n  repo: partial\n",
		"vendor/partial/spec/features/p/README.md":  "# Feature: P\n\n#### REQ: q\n",
	})
	runGitIn(t, root, "init", "-b", "main")
	runGitIn(t, root, "config", "user.email", "nested@example.test")
	runGitIn(t, root, "config", "user.name", "nested test")
	runGitIn(t, root, "remote", "add", "origin", "https://github.com/acme/mono.git")
	runGitIn(t, root, "add", ".")
	runGitIn(t, root, "commit", "-m", "fixture")
	return root
}

func mustDirective(t *testing.T, line string) *Directive {
	t.Helper()
	d, err := ParseDirective(line)
	if err != nil || d == nil {
		t.Fatalf("ParseDirective(%q) = %v, %v", line, d, err)
	}
	return d
}

// A same-repository URL is repository-relative, so a Feature of a nested
// project carries the project's directory before spec/features/. It is still
// a Feature: typing follows the path shape, with no file context.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:nested-project-links-resolve
func TestParseDirective_NestedProjectFeatureURL(t *testing.T) {
	const base = "// " + "specscore:implements https://specscore.org/github.com/acme/mono/"
	cases := []struct {
		path, wantType, wantProject, wantRest string
	}{
		{"examples/w/spec/features/credit#req:paid", "feature", "examples/w", "spec/features/credit"},
		{"spec/features/core#req:base", "feature", "", "spec/features/core"},
		{"spec/features/a/spec/features/b#req:c", "feature", "", "spec/features/a/spec/features/b"},
		{"docs/spec/features/x#req:y", "doc", "", "docs/spec/features/x"},
		{"examples/w/spec/plans/p#req:y", "", "", "examples/w/spec/plans/p"},
		{"examplesspec/features/x#req:y", "", "", "examplesspec/features/x"},
	}
	for _, c := range cases {
		d := mustDirective(t, base+c.path)
		if d.Target.Type != c.wantType {
			t.Errorf("%s: Type = %q, want %q", c.path, d.Target.Type, c.wantType)
		}
		project, rest := d.Target.ProjectPath()
		if project != c.wantProject || rest != c.wantRest {
			t.Errorf("%s: ProjectPath() = (%q, %q), want (%q, %q)", c.path, project, rest, c.wantProject, c.wantRest)
		}
		if err := ValidateDirective(d); (err == nil) != (c.wantType == "feature") {
			t.Errorf("%s: ValidateDirective = %v", c.path, err)
		}
	}
}

func TestRepositoryLocation(t *testing.T) {
	root := nestedRepo(t)
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		project, wantRoot, wantPrefix string
	}{
		{root, root, ""},
		{filepath.Join(root, "examples", "w"), root, "examples/w"},
		// A project declaring an identity other than the checkout's is its own
		// repository root.
		{filepath.Join(root, "vendor", "other"), filepath.Join(root, "vendor", "other"), ""},
		// A partial declaration completes from the origin field by field:
		// repo "partial" makes github.com/acme/partial, not the checkout's.
		{filepath.Join(root, "vendor", "partial"), filepath.Join(root, "vendor", "partial"), ""},
	}
	for _, c := range cases {
		gotRoot, gotPrefix := RepositoryLocation(c.project)
		if (gotRoot != c.wantRoot && gotRoot != strings.Replace(c.wantRoot, root, real, 1)) || gotPrefix != c.wantPrefix {
			t.Errorf("RepositoryLocation(%s) = (%s, %q), want (%s, %q)", c.project, gotRoot, gotPrefix, c.wantRoot, c.wantPrefix)
		}
	}
	outside := t.TempDir()
	if gotRoot, gotPrefix := RepositoryLocation(outside); gotRoot != outside || gotPrefix != "" {
		t.Errorf("outside git: (%s, %q)", gotRoot, gotPrefix)
	}

	// With an origin that names no host/org/repo, a declared identity cannot
	// be shown to be the checkout's, so the project is its own root.
	runGitIn(t, root, "remote", "set-url", "origin", "file:///nowhere/mono.git")
	vendored := filepath.Join(root, "vendor", "other")
	if gotRoot, gotPrefix := RepositoryLocation(vendored); gotRoot != vendored || gotPrefix != "" {
		t.Errorf("unparseable origin: (%s, %q)", gotRoot, gotPrefix)
	}
}

// Links in a nested project resolve against that project: short forms are
// project-relative, same-repository URLs are repository-relative, and a URL
// into a directory without specscore.yaml is not a Feature of any project.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/code/deps#ac:nested-project-links-resolve
func TestLocalResolver_NestedProject(t *testing.T) {
	root := nestedRepo(t)
	head, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(head))
	const url = "https://specscore.org/github.com/acme/mono/"
	check := func(specRoot, target, wantErr string) {
		t.Helper()
		d := mustDirective(t, "// "+"specscore:implements "+target)
		_, err := NewLocalResolver(specRoot).ValidateFeatureCitation(d.Target)
		switch {
		case wantErr == "" && err != nil:
			t.Errorf("%s from %s: %v", target, specRoot, err)
		case wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr)):
			t.Errorf("%s from %s: error %v, want %q", target, specRoot, err, wantErr)
		}
	}
	nested := filepath.Join(root, "examples", "w", "spec")
	check(nested, url+"examples/w/spec/features/credit#req:paid", "")
	check(nested, url+"spec/features/core#req:base", "")
	check(nested, "feature/credit#req:paid", "")
	check(nested, "specscore:feature/credit?ref="+sha+"#req:paid", "")
	check(nested, url+"examples/w/spec/features/credit#req:gone", "missing exact heading")
	check(nested, url+"examples/stray/spec/features/x#req:y", "no SpecsCore project")
	check(nested, "feature/core#req:base", "does not resolve")

	top := filepath.Join(root, "spec")
	check(top, url+"examples/w/spec/features/credit#req:paid", "")
	check(top, url+"spec/features/core#req:base", "")

	vendored := filepath.Join(root, "vendor", "other", "spec")
	check(vendored, "https://specscore.org/example.com/acme/other/spec/features/o#req:z", "")
	check(vendored, "feature/o#req:z", "")

	partial := filepath.Join(root, "vendor", "partial", "spec")
	check(partial, "https://specscore.org/github.com/acme/partial/spec/features/p#req:q", "")

	// Parsing rejects . and .. segments; a Reference built in code that
	// still climbs out of the checkout is refused.
	escaping := &Reference{ResolvedPath: "examples/../../outside/spec/features/x", CrossRepoSuffix: "@github.com/acme/mono", Type: "feature", Fragment: "req:y"}
	if _, err := NewLocalResolver(nested).ValidateFeatureCitation(escaping); err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Errorf("escaping project path: %v", err)
	}
}

// A project found by its spec/features/ tree, with no specscore.yaml, sits at
// its checkout's root: a pinned short form reads spec/features/<slug> from
// that commit, as it did before nested projects.
func TestLocalResolver_ProjectWithoutConfigPinnedRef(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"spec/features/core/README.md": "# Feature: Core\n\n#### REQ: base\n"})
	runGitIn(t, root, "init", "-b", "main")
	runGitIn(t, root, "config", "user.email", "nested@example.test")
	runGitIn(t, root, "config", "user.name", "nested test")
	runGitIn(t, root, "add", ".")
	runGitIn(t, root, "commit", "-m", "fixture")
	head, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	d := mustDirective(t, "// "+"specscore:implements specscore:feature/core?ref="+strings.TrimSpace(string(head))+"#req:base")
	for _, specRoot := range []string{filepath.Join(root, "spec"), filepath.Join(root, "spec") + string(filepath.Separator)} {
		if _, err := NewLocalResolver(specRoot).ValidateFeatureCitation(d.Target); err != nil {
			t.Errorf("pinned short form in a project without specscore.yaml, spec root %q: %v", specRoot, err)
		}
	}
}

// A URL path is a path inside the repository: . and .. segments are refused
// when parsing, as the authority form already refuses unsafe segments.
func TestParseReference_URLRejectsDotSegments(t *testing.T) {
	for _, path := range []string{"examples/../w/spec/features/x", "./spec/features/x", "spec/features/./x", "spec/features/x/.."} {
		if ref, err := ParseReference("https://specscore.org/github.com/acme/mono/" + path + "#req:y"); err == nil {
			t.Errorf("%s: parsed as %+v, want an error", path, ref)
		}
	}
}

// A monorepo whose root has neither specscore.yaml nor spec/ still knows its
// identity from git: a canonical URL to a nested project resolves from the
// root's resolver, and from the nested project's own.
func TestLocalResolver_MonorepoWithoutRootConfig(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"services/wallet/specscore.yaml":                        projectdef.SchemaHeader + "\nproject:\n  title: Wallet\n",
		"services/wallet/spec/features/credit-wallet/README.md": "# Feature: Credit wallet\n\n#### REQ: paid-first\n",
	})
	runGitIn(t, root, "init", "-b", "main")
	runGitIn(t, root, "remote", "add", "origin", "git@github.com:acme/mono.git")
	d := mustDirective(t, "// "+"specscore:implements https://specscore.org/github.com/acme/mono/services/wallet/spec/features/credit-wallet#req:paid-first")
	for _, specRoot := range []string{filepath.Join(root, "spec"), filepath.Join(root, "services", "wallet", "spec")} {
		if _, err := NewLocalResolver(specRoot).ValidateFeatureCitation(d.Target); err != nil {
			t.Errorf("from %s: %v", specRoot, err)
		}
	}
}
