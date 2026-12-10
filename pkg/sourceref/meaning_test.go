package sourceref

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

func TestParseAndExtractMeaningTargets(t *testing.T) {
	local, err := ParseMeaningTarget("meaning:///posted-transaction")
	if err != nil {
		t.Fatalf("ParseMeaningTarget local error: %v", err)
	}
	if !local.IsLocal() || local.RepoIdentity() != "" || local.Canonical() != "meaning:///posted-transaction" {
		t.Fatalf("unexpected local target: %+v", local)
	}

	cross, err := ParseMeaningTarget("meaning://github.com/meaninggraph/core/invoice?ref=abc123")
	if err != nil {
		t.Fatalf("ParseMeaningTarget cross error: %v", err)
	}
	if cross.IsLocal() || cross.RepoIdentity() != "github.com/meaninggraph/core" || cross.Canonical() != "meaning://github.com/meaninggraph/core/invoice?ref=abc123" {
		t.Fatalf("unexpected cross target: %+v", cross)
	}

	bad := []string{
		"https://example.com/x",
		"meaning:///bad#frag",
		"meaning:///bad?ref=main",
		"meaning://github.com/org/repo/concept?ref=HEAD",
		"meaning:///nested/concept",
		"meaning://github.com/org/repo",
		"meaning://github.com/../repo/concept",
		"meaning:///concept?foo=bar",
	}
	for _, raw := range bad {
		if got, err := ParseMeaningTarget(raw); err == nil {
			t.Fatalf("ParseMeaningTarget(%q) succeeded with %+v, want error", raw, got)
		}
	}

	md := "**Meanings:** meaning:///posted-transaction, [core](meaning://github.com/meaninggraph/core/invoice)\n" +
		"Example `meaning:///{concept}`\n" +
		"```yaml\nx: meaning:///fenced\n```\n" +
		"Bad: meaning:///bad#frag.\n"
	refs := ExtractMeaningURLs(md)
	if len(refs) != 3 {
		t.Fatalf("got %d meaning refs, want 3: %+v", len(refs), refs)
	}
	if refs[0].Target == nil || refs[0].Target.Concept != "posted-transaction" {
		t.Fatalf("ref[0] = %+v", refs[0])
	}
	if refs[1].Target == nil || refs[1].Target.Concept != "invoice" {
		t.Fatalf("ref[1] = %+v", refs[1])
	}
	if refs[2].Err == nil {
		t.Fatalf("ref[2] should have parse error: %+v", refs[2])
	}
}

func TestResolveMeaningTarget_LocalCrossRepoAndErrors(t *testing.T) {
	workspace := t.TempDir()
	selfRoot := filepath.Join(workspace, "self")
	projectsRoot := filepath.Join(workspace, "projects")
	mgRepo := filepath.Join(projectsRoot, "meaninggraph", "core")

	writeResolverConfig(t, selfRoot, "github.com", "acme", "spec")
	_ = os.WriteFile(filepath.Join(selfRoot, "local.meaning.yaml"), []byte("format: meaning/draft-2\nconcepts:\n  - id: invoice\n  - id: old-invoice\n    deprecated: true\n"), 0o644)

	commit := initTestGitRepo(t, mgRepo, map[string]string{
		"core.meaning.yaml": "format: meaning/draft-2\nconcepts:\n  - id: user-account\n  - id: legacy-id\n    status: deprecated\n",
	})

	resolver := NewLocalResolver(filepath.Join(selfRoot, "spec"))

	// Local resolve + deprecated.
	loc, _ := ParseMeaningTarget("meaning:///invoice")
	res, err := resolver.ResolveMeaningTarget(loc, nil, OpenFlangeResolveOptions{})
	if err != nil || res.Status != OpenFlangeStatusResolved || res.Deprecated {
		t.Fatalf("local meaning resolve = (%+v, %v)", res, err)
	}
	locDep, _ := ParseMeaningTarget("meaning:///old-invoice")
	resDep, err := resolver.ResolveMeaningTarget(locDep, nil, OpenFlangeResolveOptions{})
	if err != nil || !resDep.Deprecated {
		t.Fatalf("deprecated local meaning = (%+v, %v)", resDep, err)
	}
	locMiss, _ := ParseMeaningTarget("meaning:///missing")
	if _, err := resolver.ResolveMeaningTarget(locMiss, nil, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("missing local concept must error")
	}

	// Cross-repo resolve + deprecated + offline + commit not fetched.
	pins := []projectdef.RepoPin{{Repo: "github.com/meaninggraph/core", Ref: commit}}
	cross, _ := ParseMeaningTarget("meaning://github.com/meaninggraph/core/user-account")
	cRes, err := resolver.ResolveMeaningTarget(cross, pins, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot})
	if err != nil || cRes.Status != OpenFlangeStatusResolved || cRes.Deprecated {
		t.Fatalf("cross meaning resolve = (%+v, %v)", cRes, err)
	}
	crossDep, _ := ParseMeaningTarget("meaning://github.com/meaninggraph/core/legacy-id")
	cDepRes, err := resolver.ResolveMeaningTarget(crossDep, pins, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot})
	if err != nil || !cDepRes.Deprecated {
		t.Fatalf("cross deprecated meaning = (%+v, %v)", cDepRes, err)
	}

	// Offline unavailable vs non-offline.
	if _, err := resolver.ResolveMeaningTarget(cross, pins, OpenFlangeResolveOptions{Offline: false}); err == nil {
		t.Fatal("missing meaning repo without Offline must error")
	}
	offRes, err := resolver.ResolveMeaningTarget(cross, pins, OpenFlangeResolveOptions{Offline: true})
	if err != nil || offRes.Status != OpenFlangeStatusInconclusiveOffline {
		t.Fatalf("offline meaning = (%+v, %v)", offRes, err)
	}

	// Unfetched commit.
	badPins := []projectdef.RepoPin{{Repo: "github.com/meaninggraph/core", Ref: strings.Repeat("8", 40)}}
	unfetchedRes, err := resolver.ResolveMeaningTarget(cross, badPins, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot})
	if err != nil || !unfetchedRes.CommitNotFetched {
		t.Fatalf("unfetched commit = (%+v, %v)", unfetchedRes, err)
	}

	// Nil target and invalid YAML errors.
	if _, err := resolver.ResolveMeaningTarget(nil, nil, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("nil meaning target must error")
	}
	_ = os.WriteFile(filepath.Join(selfRoot, "bad.meaning.yaml"), []byte("concepts: [\n"), 0o644)
	if _, err := resolver.ResolveMeaningTarget(loc, nil, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("malformed meaning yaml must error")
	}
	missResolver := &LocalResolver{repoRoot: filepath.Join(t.TempDir(), "nope"), repos: map[string][]string{}}
	if _, err := missResolver.ResolveMeaningTarget(loc, nil, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("missing repo root must error")
	}
	if os.Geteuid() != 0 {
		unreadableRoot := t.TempDir()
		writeResolverConfig(t, unreadableRoot, "github.com", "acme", "spec")
		unreadableFile := filepath.Join(unreadableRoot, "secret.meaning.yaml")
		_ = os.WriteFile(unreadableFile, []byte("concepts: []\n"), 0o000)
		t.Cleanup(func() { _ = os.Chmod(unreadableFile, 0o644) })
		if _, err := NewLocalResolver(filepath.Join(unreadableRoot, "spec")).ResolveMeaningTarget(loc, nil, OpenFlangeResolveOptions{}); err == nil {
			t.Fatal("expected read error for 0000 meaning file")
		}
	}
}
