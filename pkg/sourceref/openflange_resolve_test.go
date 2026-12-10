package sourceref

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

func initTestGitRepo(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-m", "init")
	return run("rev-parse", "HEAD")
}

const sampleFlowYAML = `spec: openflange.org/flow/v0.1
id: banking-transaction-feed
maturity: stable
systems:
  ledger:
    outputs:
      transactions:
        id: core-transactions
        guarantees:
          id: ledger-guarantees
          completeness:
            id: zero-included
          businessInvariants:
            - id: emit-zero
      holds:
        id: unique-holds
  auditor:
    inputs:
      transactions:
        id: auditor-transactions
        expectations:
          id: auditor-expectations
          completeness:
            id: require-zero
          businessInvariants:
            - id: zero-probe
flows:
  - id: ledger-to-auditor
    from: ledger.outputs.transactions
    to: auditor.inputs.transactions
`

func TestResolveOpenFlangeTarget_LocalAndAllFragments(t *testing.T) {
	root := t.TempDir()
	writeResolverConfig(t, root, "github.com", "acme", "spec")
	if err := os.WriteFile(filepath.Join(root, "banking.flow.yaml"), []byte(sampleFlowYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "pipes", "mask-email"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pipes", "mask-email", "OPENFLANGE.md"), []byte("---\nspec: openflange.org/pipe/v0.1\nid: mask-email\nmaturity: deprecated\ninputs:\n  email: {}\noutputs:\n  masked: {}\n---\n# Mask\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "pipes", "brief-pipe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pipes", "brief-pipe", "pipeline.yaml"), []byte("nodes:\n  step1:\n    pipe: ./x\n    inputs:\n      in: {}\n    outputs:\n      out: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Hidden .git dir should be skipped cleanly.
	_ = os.MkdirAll(filepath.Join(root, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".git", "ignored.flow.yaml"), []byte("invalid: [yaml"), 0o644)

	resolver := NewLocalResolver(filepath.Join(root, "spec"))

	valid := []string{
		"openflange:///banking-transaction-feed",
		"openflange:///banking-transaction-feed#system:ledger",
		"openflange:///banking-transaction-feed#port:ledger.outputs.transactions",
		"openflange:///banking-transaction-feed#port:auditor.inputs.transactions",
		"openflange:///banking-transaction-feed#port:core-transactions",
		"openflange:///banking-transaction-feed#port:holds",
		"openflange:///banking-transaction-feed#flow:ledger-to-auditor",
		"openflange:///banking-transaction-feed#guarantee:zero-included",
		"openflange:///banking-transaction-feed#guarantee:emit-zero",
		"openflange:///banking-transaction-feed#expectation:require-zero",
		"openflange:///banking-transaction-feed#expectation:zero-probe",
		"openflange:///brief-pipe#system:step1",
	}
	for _, raw := range valid {
		target, err := ParseOpenFlangeTarget(raw)
		if err != nil {
			t.Fatalf("parse %s: %v", raw, err)
		}
		res, err := resolver.ResolveOpenFlangeTarget(target, nil, OpenFlangeResolveOptions{})
		if err != nil {
			t.Fatalf("resolve %s: %v", raw, err)
		}
		if res.Status != OpenFlangeStatusResolved || res.Deprecated {
			t.Fatalf("unexpected resolution for %s: %+v", raw, res)
		}
	}

	// Deprecated pipe resolves with Deprecated=true.
	depTarget, _ := ParseOpenFlangeTarget("openflange:///mask-email#port:email")
	depRes, err := resolver.ResolveOpenFlangeTarget(depTarget, nil, OpenFlangeResolveOptions{})
	if err != nil || !depRes.Deprecated {
		t.Fatalf("expected deprecated pipe resolution, got (%+v, %v)", depRes, err)
	}

	// Missing targets and ambiguous/missing fragments fail.
	failing := []string{
		"openflange:///no-such-flow",
		"openflange:///banking-transaction-feed#system:missing",
		"openflange:///banking-transaction-feed#port:missing.outputs.transactions",
		"openflange:///banking-transaction-feed#port:ledger.outputs.missing",
		"openflange:///banking-transaction-feed#port:transactions", // ambiguous across ledger & auditor
		"openflange:///banking-transaction-feed#port:ledger.other.transactions",
		"openflange:///banking-transaction-feed#port:missing",
		"openflange:///banking-transaction-feed#flow:missing",
		"openflange:///banking-transaction-feed#guarantee:missing",
		"openflange:///banking-transaction-feed#expectation:missing",
	}
	for _, raw := range failing {
		target, _ := ParseOpenFlangeTarget(raw)
		if _, err := resolver.ResolveOpenFlangeTarget(target, nil, OpenFlangeResolveOptions{}); err == nil {
			t.Fatalf("expected error resolving %s", raw)
		}
	}

	if _, err := resolver.ResolveOpenFlangeTarget(nil, nil, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("expected error for nil target")
	}
	if err := validateOpenFlangeFragmentInDoc(&parsedOpenFlangeDoc{ID: "x"}, OpenFlangeFragmentKind("bogus"), "y"); err == nil {
		t.Fatal("expected error for unsupported fragment kind")
	}
	if err := countUniqueMatch("flow", "dup", "doc", 2); err == nil {
		t.Fatal("expected ambiguous error for count=2")
	}
}

func TestResolveOpenFlangeTarget_CrossRepoPinsOfflineAndCommits(t *testing.T) {
	workspace := t.TempDir()
	projectsRoot := filepath.Join(workspace, "projects")
	selfRoot := filepath.Join(workspace, "self")
	flowRepo := filepath.Join(projectsRoot, "acme", "banking-flows")

	commit := initTestGitRepo(t, flowRepo, map[string]string{
		"banking.flow.yaml": sampleFlowYAML,
	})

	// Configure self specscore.yaml without projects: first to test ProjectsRoot + sibling git checkout.
	writeResolverConfig(t, selfRoot, "github.com", "specscore", "spec")
	resolver := NewLocalResolver(filepath.Join(selfRoot, "spec"))
	pins := []projectdef.RepoPin{{Repo: "github.com/acme/banking-flows", Ref: commit}}

	// 1. Resolve via ProjectsRoot (<org>/<repo>).
	target, _ := ParseOpenFlangeTarget("openflange://github.com/acme/banking-flows/banking-transaction-feed#guarantee:zero-included")
	res, err := resolver.ResolveOpenFlangeTarget(target, pins, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot})
	if err != nil || res.Status != OpenFlangeStatusResolved || res.Pin != commit {
		t.Fatalf("cross-repo via ProjectsRoot failed: (%+v, %v)", res, err)
	}

	// 2. Missing pin and duplicate pins fail.
	if _, err := resolver.ResolveOpenFlangeTarget(target, nil, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot}); err == nil {
		t.Fatal("expected missing pin error")
	}
	dupPins := []projectdef.RepoPin{
		{Repo: "github.com/acme/banking-flows", Ref: commit},
		{Repo: "github.com/acme/banking-flows", Ref: commit},
	}
	if _, err := resolver.ResolveOpenFlangeTarget(target, dupPins, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot}); err == nil {
		t.Fatal("expected duplicate pin error")
	}

	// 3. Inline ?ref= mismatch fails.
	mismatchTarget, _ := ParseOpenFlangeTarget("openflange://github.com/acme/banking-flows/banking-transaction-feed?ref=deadbeef")
	if _, err := resolver.ResolveOpenFlangeTarget(mismatchTarget, pins, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot}); err == nil {
		t.Fatal("expected inline ?ref= disagreement error")
	}

	// 4. Missing checkout: Offline=false -> error; Offline=true -> inconclusive_offline.
	if _, err := resolver.ResolveOpenFlangeTarget(target, pins, OpenFlangeResolveOptions{Offline: false}); err == nil {
		t.Fatal("missing repo with Offline=false must error")
	}
	offRes, err := resolver.ResolveOpenFlangeTarget(target, pins, OpenFlangeResolveOptions{Offline: true})
	if err != nil || offRes.Status != OpenFlangeStatusInconclusiveOffline {
		t.Fatalf("missing repo with Offline=true = (%+v, %v)", offRes, err)
	}

	// 5. Missing commit locally -> CommitNotFetched=true.
	unfetchedPins := []projectdef.RepoPin{{Repo: "github.com/acme/banking-flows", Ref: strings.Repeat("9", 40)}}
	unfetchedRes, err := resolver.ResolveOpenFlangeTarget(target, unfetchedPins, OpenFlangeResolveOptions{ProjectsRoot: projectsRoot})
	if err != nil || !unfetchedRes.CommitNotFetched || unfetchedRes.Status != OpenFlangeStatusInconclusiveCommitNotFetched {
		t.Fatalf("unfetched commit = (%+v, %v)", unfetchedRes, err)
	}

	// 6. Sibling git checkout discovery via specscore.yaml projects: and github.com/<org>/<repo>.
	ghRepo := filepath.Join(projectsRoot, "github.com", "acme", "gh-flows")
	ghCommit := initTestGitRepo(t, ghRepo, map[string]string{
		"gh.flow.yaml": sampleFlowYAML,
	})
	_ = os.WriteFile(filepath.Join(selfRoot, "specscore.yaml"), []byte(projectdef.SchemaHeader+"\nproject:\n  host: github.com\n  org: specscore\n  repo: spec\nprojects:\n  - "+projectsRoot+"\n"), 0o644)
	resolverWithProjects := NewLocalResolver(filepath.Join(selfRoot, "spec"))
	ghTarget, _ := ParseOpenFlangeTarget("openflange://github.com/acme/gh-flows/banking-transaction-feed")
	ghRes, err := resolverWithProjects.ResolveOpenFlangeTarget(ghTarget, []projectdef.RepoPin{{Repo: "github.com/acme/gh-flows", Ref: ghCommit}}, OpenFlangeResolveOptions{})
	if err != nil || ghRes.Status != OpenFlangeStatusResolved {
		t.Fatalf("github.com/<org>/<repo> via projects failed: (%+v, %v)", ghRes, err)
	}

	// 7. Self-identity cross-repo resolution & projects: exact repo suffix match.
	selfTarget, _ := ParseOpenFlangeTarget("openflange://github.com/specscore/spec/banking-transaction-feed")
	_ = os.WriteFile(filepath.Join(selfRoot, "banking.flow.yaml"), []byte(sampleFlowYAML), 0o644)
	selfRes, err := resolverWithProjects.ResolveOpenFlangeTarget(selfTarget, []projectdef.RepoPin{{Repo: "github.com/specscore/spec", Ref: ghCommit}}, OpenFlangeResolveOptions{})
	// Self-repo has no git commit matching ghCommit, so gitCommitExists returns false cleanly.
	if err != nil || !selfRes.CommitNotFetched {
		t.Fatalf("self identity check = (%+v, %v)", selfRes, err)
	}

	// Direct suffix match in projectPaths.
	_ = os.WriteFile(filepath.Join(selfRoot, "specscore.yaml"), []byte(projectdef.SchemaHeader+"\nproject:\n  host: github.com\n  org: specscore\n  repo: spec\nprojects:\n  - "+flowRepo+"\n"), 0o644)
	resolverDirect := NewLocalResolver(filepath.Join(selfRoot, "spec"))
	directRes, err := resolverDirect.ResolveOpenFlangeTarget(target, pins, OpenFlangeResolveOptions{})
	if err != nil || directRes.Status != OpenFlangeStatusResolved {
		t.Fatalf("direct project path match failed: (%+v, %v)", directRes, err)
	}

	// Sibling parent auto-discovery (workspace/org/repo with .git) and skipping dir without .git.
	nonGitSib := filepath.Join(workspace, "acme", "no-git-flows")
	_ = os.MkdirAll(nonGitSib, 0o755)
	sibRoot := filepath.Join(workspace, "org-self", "repo-self")
	sibFlow := filepath.Join(workspace, "acme", "sib-flows")
	sibCommit := initTestGitRepo(t, sibFlow, map[string]string{"README.md": "hi", "sib.flow.yaml": sampleFlowYAML})
	writeResolverConfig(t, sibRoot, "github.com", "org-self", "repo-self")
	sibResolver := NewLocalResolver(filepath.Join(sibRoot, "spec"))
	nonGitTarget, _ := ParseOpenFlangeTarget("openflange://github.com/acme/no-git-flows/banking-transaction-feed")
	if _, err := sibResolver.ResolveOpenFlangeTarget(nonGitTarget, []projectdef.RepoPin{{Repo: "github.com/acme/no-git-flows", Ref: sibCommit}}, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("sibling dir without .git must not be matched")
	}
	sibTarget, _ := ParseOpenFlangeTarget("openflange://github.com/acme/sib-flows/banking-transaction-feed")
	sibRes, err := sibResolver.ResolveOpenFlangeTarget(sibTarget, []projectdef.RepoPin{{Repo: "github.com/acme/sib-flows", Ref: sibCommit}}, OpenFlangeResolveOptions{})
	if err != nil || sibRes.Status != OpenFlangeStatusResolved {
		t.Fatalf("sibling parent auto-discovery failed: (%+v, %v)", sibRes, err)
	}

	// r.repos match via configuredProjectIdentity on target repo.
	idRepo := filepath.Join(workspace, "id-repo")
	idCommit := initTestGitRepo(t, idRepo, map[string]string{
		"specscore.yaml": projectdef.SchemaHeader + "\nproject:\n  host: github.com\n  org: acme\n  repo: id-flows\n",
		"id.flow.yaml":   sampleFlowYAML,
	})
	_ = os.WriteFile(filepath.Join(selfRoot, "specscore.yaml"), []byte(projectdef.SchemaHeader+"\nproject:\n  host: github.com\n  org: specscore\n  repo: spec\nprojects:\n  - "+idRepo+"\n"), 0o644)
	idResolver := NewLocalResolver(filepath.Join(selfRoot, "spec"))
	idTarget, _ := ParseOpenFlangeTarget("openflange://github.com/acme/id-flows/banking-transaction-feed")
	idRes, err := idResolver.ResolveOpenFlangeTarget(idTarget, []projectdef.RepoPin{{Repo: "github.com/acme/id-flows", Ref: idCommit}}, OpenFlangeResolveOptions{})
	if err != nil || idRes.Status != OpenFlangeStatusResolved {
		t.Fatalf("r.repos identity resolution failed: (%+v, %v)", idRes, err)
	}

	// Root repoRoot stops walk at parent == cur; gitListTreeFiles error paths.
	rootResolver := &LocalResolver{repoRoot: string(filepath.Separator), repos: map[string][]string{}}
	if _, ok := rootResolver.resolveExternalRepoDir("github.com", "no", "repo", ""); ok {
		t.Fatal("root walk must return false")
	}
	if _, err := gitListTreeFiles(sibFlow, "missing-ref", isOpenFlangeFile); err == nil {
		t.Fatal("expected ls-tree error on missing ref")
	}
	origShow, origList := gitShowFileFn, gitListTreeFilesFn
	t.Cleanup(func() {
		gitShowFileFn = origShow
		gitListTreeFilesFn = origList
	})
	gitShowFileFn = func(string, string, string) ([]byte, error) { return nil, errors.New("show boom") }
	if _, err := gitListTreeFiles(sibFlow, sibCommit, isOpenFlangeFile); err == nil {
		t.Fatal("expected gitShowFileFn error")
	}
	gitShowFileFn = origShow
	gitListTreeFilesFn = func(string, string, func(string) bool) ([]repoDocBytes, error) {
		return nil, errors.New("list boom")
	}
	if _, err := sibResolver.ResolveOpenFlangeTarget(sibTarget, []projectdef.RepoPin{{Repo: "github.com/acme/sib-flows", Ref: sibCommit}}, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("expected gitListTreeFilesFn error")
	}
}

func TestResolveOpenFlangeTarget_AmbiguousAndParseErrors(t *testing.T) {
	// Duplicate IDs -> ambiguous error.
	root := t.TempDir()
	writeResolverConfig(t, root, "github.com", "acme", "spec")
	_ = os.WriteFile(filepath.Join(root, "a.flow.yaml"), []byte("id: dup\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "b.flow.yaml"), []byte("id: dup\n"), 0o644)
	resolver := NewLocalResolver(filepath.Join(root, "spec"))
	target, _ := ParseOpenFlangeTarget("openflange:///dup")
	if _, err := resolver.ResolveOpenFlangeTarget(target, nil, OpenFlangeResolveOptions{}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous doc error, got %v", err)
	}

	// Unparseable YAML -> parse error.
	badRoot := t.TempDir()
	writeResolverConfig(t, badRoot, "github.com", "acme", "spec")
	_ = os.WriteFile(filepath.Join(badRoot, "bad.flow.yaml"), []byte("id: [\n"), 0o644)
	badResolver := NewLocalResolver(filepath.Join(badRoot, "spec"))
	if _, err := badResolver.ResolveOpenFlangeTarget(target, nil, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("expected parse error for malformed YAML")
	}

	// OPENFLANGE.md variants (plain markdown without frontmatter, unterminated frontmatter, trailing ---).
	if doc, err := parseOpenFlangeDoc("OPENFLANGE.md", []byte("# No frontmatter\n")); err != nil || doc != nil {
		t.Fatalf("plain OPENFLANGE.md = (%+v, %v)", doc, err)
	}
	if _, err := parseOpenFlangeDoc("OPENFLANGE.md", []byte("---\nid: x\n")); err == nil {
		t.Fatal("unterminated frontmatter must error")
	}
	if doc, err := parseOpenFlangeDoc("OPENFLANGE.md", []byte("---\nid: ok\n---")); err != nil || doc == nil || doc.ID != "ok" {
		t.Fatalf("EOF --- frontmatter = (%+v, %v)", doc, err)
	}
	if doc, err := parseOpenFlangeDoc("x.flow.yaml", []byte("title: no-id\n")); err != nil || doc != nil {
		t.Fatalf("doc without id = (%+v, %v)", doc, err)
	}

	// Unreadable local repo root and unreadable local file trigger walk/read errors.
	missingRoot := filepath.Join(t.TempDir(), "missing")
	missResolver := &LocalResolver{repoRoot: missingRoot, repos: map[string][]string{}}
	if _, err := missResolver.ResolveOpenFlangeTarget(target, nil, OpenFlangeResolveOptions{}); err == nil {
		t.Fatal("expected walk error for missing repo root")
	}
	if os.Geteuid() != 0 {
		unreadableRoot := t.TempDir()
		writeResolverConfig(t, unreadableRoot, "github.com", "acme", "spec")
		unreadableFile := filepath.Join(unreadableRoot, "secret.flow.yaml")
		_ = os.WriteFile(unreadableFile, []byte("id: x\n"), 0o000)
		t.Cleanup(func() { _ = os.Chmod(unreadableFile, 0o644) })
		if _, err := NewLocalResolver(filepath.Join(unreadableRoot, "spec")).ResolveOpenFlangeTarget(target, nil, OpenFlangeResolveOptions{}); err == nil {
			t.Fatal("expected read error for 0000 flow file")
		}
	}
}

func TestScanOpenFlangeFiles(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "flow.go")
	content := "package flow\n" +
		"// openflange:produces openflange:///z-feed#port:out\n" +
		"// openflange:produces openflange:///a-feed#port:out\n" +
		"// openflange:produces openflange:///feed#expectation:bad\n" +
		"// openflange:unknown openflange:///feed\n" +
		`var s = "// openflange:produces openflange:///ignored"` + "\n"
	if err := os.WriteFile(src, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := ScanOpenFlangeFiles([]string{src})
	if err != nil {
		t.Fatalf("ScanOpenFlangeFiles error: %v", err)
	}
	if len(res.OpenFlangeDirectives[src]) != 2 || res.OpenFlangeDirectives[src][0].Target.ID != "a-feed" {
		t.Fatalf("got directives %+v, want 2 sorted", res.OpenFlangeDirectives[src])
	}
	if len(res.OpenFlangeParseErrors[src]) != 2 {
		t.Fatalf("got %d parse errors, want 2: %+v", len(res.OpenFlangeParseErrors[src]), res.OpenFlangeParseErrors[src])
	}
}
