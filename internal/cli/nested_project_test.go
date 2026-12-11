package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

// The Lean wallet shape end to end: a project nested in a repository that
// routes its own Plans lints with zero errors. Its Studio toolbar links carry
// the nested directory, and the enclosing repository's routing and Plans are
// not its own.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/plan#ac:nested-project-has-own-plans
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/spec/lint#ac:nested-project-lints-clean
func TestSpecLint_NestedProjectLintsClean(t *testing.T) {
	root := t.TempDir()
	initLocalGitRepo(t, root, "https://github.com/acme/mono.git")
	t.Setenv("HOME", t.TempDir())
	for rel, body := range map[string]string{
		"specscore.yaml":            projectdef.SchemaHeader + "\n\nproject:\n  title: Root\nplans_repo: acme/mono\n",
		"spec/plans/root-only.md":   "# Plan: Root only\n\n**Status:** Draft\n**Source Feature:** root-only\n",
		"examples/w/.keep-the-path": "",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	nested := filepath.Join(root, "examples", "w")
	if _, errOut, err := runInitCmd(t, nil, "--project", nested); err != nil {
		t.Fatalf("init nested project: %v\n%s", err, errOut)
	}
	withCwd(t, nested)
	if _, errOut, err := runFeature(t, "new", "--title=Credit"); err != nil {
		t.Fatalf("feature new: %v\n%s", err, errOut)
	}
	out, errOut, err := runSpecLintCmd(t, "--project", nested)
	if err != nil {
		t.Fatalf("nested project must lint clean: %v\n%s\n%s", err, out, errOut)
	}
	data, err := os.ReadFile(filepath.Join(nested, "spec", "features", "credit", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "/app/github.com/acme/mono/examples/w/spec/features/credit?op=explore") {
		t.Fatalf("the Studio toolbar must link the repository-relative path:\n%s", data)
	}
}
