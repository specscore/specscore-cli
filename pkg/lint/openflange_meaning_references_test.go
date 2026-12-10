package lint

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/projectdef"
)

func initLintExternalGitRepo(t *testing.T, dir string, files map[string]string) string {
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

func TestOpenFlangeAndMeaningReferences_ValidAndViolations(t *testing.T) {
	ws := t.TempDir()
	selfRoot := filepath.Join(ws, "self")
	specRoot := filepath.Join(selfRoot, "spec")
	flowRepo := filepath.Join(ws, "acme", "flows")
	mgRepo := filepath.Join(ws, "meaninggraph", "core")

	flowCommit := initLintExternalGitRepo(t, flowRepo, map[string]string{
		"banking.flow.yaml": `spec: openflange.org/flow/v0.1
id: banking-feed
systems:
  ledger:
    outputs:
      tx:
        id: tx-out
        guarantees:
          completeness:
            id: zero-ok
flows:
  - id: main-flow
`,
		"old.flow.yaml": `id: old-flow
maturity: deprecated
`,
	})
	mgCommit := initLintExternalGitRepo(t, mgRepo, map[string]string{
		"core.meaning.yaml": `format: meaning/draft-2
concepts:
  - id: posted-tx
  - id: old-tx
    deprecated: true
`,
	})

	cfgBody := projectdef.SchemaHeader + "\n" +
		"project:\n  host: github.com\n  org: specscore\n  repo: self\n" +
		"projects:\n  - " + flowRepo + "\n  - " + mgRepo + "\n" +
		"openflange:\n  pins:\n    - repo: github.com/acme/flows\n      ref: " + flowCommit + "\n" +
		"meaninggraph:\n  pins:\n    - repo: github.com/meaninggraph/core\n      ref: " + mgCommit + "\n"
	writeFile(t, filepath.Join(selfRoot, projectdef.SpecConfigFile), cfgBody)
	writeFile(t, filepath.Join(selfRoot, "local.flow.yaml"), "id: local-flow\n")
	writeFile(t, filepath.Join(selfRoot, "local.meaning.yaml"), "concepts:\n  - id: local-concept\n")

	// Clean feature referencing local + pinned cross-repo OpenFlange and MeaningGraph targets.
	writeFile(t, filepath.Join(specRoot, "features", "clean", "README.md"),
		"# Feature: Clean\n\n"+
			"**Status:** Draft\n"+
			"**Source Ideas:** —\n"+
			"**Meanings:** meaning:///local-concept, meaning://github.com/meaninggraph/core/posted-tx\n"+
			"**Flows:** openflange:///local-flow, openflange://github.com/acme/flows/banking-feed#guarantee:zero-ok\n\n"+
			"## Summary\n\nClean.\n")

	ofChecker := newOpenFlangeReferencesChecker(selfRoot, false)
	mgChecker := newMeaningReferencesChecker(selfRoot, false)
	if ofChecker.name() != openFlangeReferencesRule || ofChecker.severity() != "error" {
		t.Fatalf("unexpected openflange checker metadata")
	}
	if mgChecker.name() != meaningReferencesRule || mgChecker.severity() != "error" {
		t.Fatalf("unexpected meaning checker metadata")
	}

	if vs, err := ofChecker.check(specRoot); err != nil || len(vs) != 0 {
		t.Fatalf("expected clean openflange check, got (%v, %v)", vs, err)
	}
	if vs, err := mgChecker.check(specRoot); err != nil || len(vs) != 0 {
		t.Fatalf("expected clean meaning check, got (%v, %v)", vs, err)
	}

	// Feature with broken, malformed, and deprecated targets + _tests scenario + frozen Decision + archived Idea.
	writeFile(t, filepath.Join(specRoot, "features", "clean", "_tests", "flow-check.md"),
		"# Scenario: Flow check\n\nVerifies openflange:///local-flow and openflange:///missing.\n")
	writeFile(t, filepath.Join(specRoot, "features", "bad", "README.md"),
		"# Feature: Bad\n\n**Status:** Draft\n\n"+
			"Bad syntax: openflange:///BadID meaning:///bad#frag\n"+
			"Missing: openflange:///missing meaning:///missing\n"+
			"Deprecated: openflange://github.com/acme/flows/old-flow meaning://github.com/meaninggraph/core/old-tx\n")

	writeFile(t, filepath.Join(specRoot, "decisions", "0001-frozen.md"),
		"# Decision: Frozen\n\n**Status:** Approved\n\nSee openflange:///missing and meaning:///missing.\n")
	writeFile(t, filepath.Join(specRoot, "decisions", "0002-draft-nostatus.md"),
		"# Decision: No status\n\nSee openflange:///local-flow and meaning:///local-concept.\n")
	writeFile(t, filepath.Join(specRoot, "ideas", "archived", "old-idea.md"),
		"# Idea: Old\n\n**Status:** Archived\n\nSee openflange:///missing and meaning:///missing.\n")

	// Hidden dir, benchmark dir, and non-markdown files must be skipped cleanly.
	writeFile(t, filepath.Join(specRoot, ".hidden", "ignored.md"), "openflange:///missing\n")
	writeFile(t, filepath.Join(specRoot, "features", "clean", "benchmark", "ignored.md"), "openflange:///missing\n")
	writeFile(t, filepath.Join(specRoot, "features", "clean", "notes.txt"), "openflange:///missing\n")

	ofVs, err := ofChecker.check(specRoot)
	if err != nil {
		t.Fatal(err)
	}
	// Errors: BadID, bad/missing, scenario/missing (3); Warnings: deprecated, frozen decision, archived idea (3).
	if countBySeverity(ofVs, "error") != 3 || countBySeverity(ofVs, "warning") != 3 {
		t.Fatalf("openflange violations = %+v", ofVs)
	}

	mgVs, err := mgChecker.check(specRoot)
	if err != nil {
		t.Fatal(err)
	}
	if countBySeverity(mgVs, "error") != 2 || countBySeverity(mgVs, "warning") != 3 {
		t.Fatalf("meaning violations = %+v", mgVs)
	}
}

func TestOpenFlangeAndMeaningReferences_OfflineMissingRepoAndPinErrors(t *testing.T) {
	selfRoot := t.TempDir()
	specRoot := filepath.Join(selfRoot, "spec")

	// Missing specscore.yaml + unpinned/missing external checkout.
	writeFile(t, filepath.Join(specRoot, "features", "ext", "README.md"),
		"# Feature: Ext\n\n**Status:** Draft\n\n"+
			"openflange://github.com/acme/absent/flow\n"+
			"meaning://github.com/acme/absent/concept\n")

	// Duplicate pin in specscore.yaml triggers config-level violation; missing checkout triggers error when offline=false, warning when offline=true.
	cfgBody := projectdef.SchemaHeader + "\n" +
		"openflange:\n  pins:\n" +
		"    - repo: github.com/acme/absent\n      ref: 1111111111111111111111111111111111111111\n" +
		"    - repo: github.com/acme/absent\n      ref: 2222222222222222222222222222222222222222\n" +
		"meaninggraph:\n  pins:\n" +
		"    - repo: github.com/acme/absent\n      ref: 1111111111111111111111111111111111111111\n"
	writeFile(t, filepath.Join(selfRoot, projectdef.SpecConfigFile), cfgBody)

	ofOnline, err := newOpenFlangeReferencesChecker(selfRoot, false).check(specRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(ofOnline) < 2 || countBySeverity(ofOnline, "error") < 2 {
		t.Fatalf("expected duplicate pin error + unavailable repo error, got %+v", ofOnline)
	}

	// Fix duplicate pin and check offline=false vs offline=true for unavailable repo.
	cfgBodyFixed := projectdef.SchemaHeader + "\n" +
		"openflange:\n  pins:\n" +
		"    - repo: github.com/acme/absent\n      ref: 1111111111111111111111111111111111111111\n" +
		"meaninggraph:\n  pins:\n" +
		"    - repo: github.com/acme/absent\n      ref: 1111111111111111111111111111111111111111\n"
	writeFile(t, filepath.Join(selfRoot, projectdef.SpecConfigFile), cfgBodyFixed)

	mgOnline, _ := newMeaningReferencesChecker(selfRoot, false).check(specRoot)
	if countBySeverity(mgOnline, "error") != 1 {
		t.Fatalf("expected 1 error when offline=false, got %+v", mgOnline)
	}

	mgOffline, _ := newMeaningReferencesChecker(selfRoot, true).check(specRoot)
	if countBySeverity(mgOffline, "warning") != 1 || countBySeverity(mgOffline, "error") != 0 {
		t.Fatalf("expected 1 warning when offline=true, got %+v", mgOffline)
	}

	ofOffline, _ := newOpenFlangeReferencesChecker(selfRoot, true).check(specRoot)
	if countBySeverity(ofOffline, "warning") != 1 || countBySeverity(ofOffline, "error") != 0 {
		t.Fatalf("expected 1 warning when offline=true, got %+v", ofOffline)
	}

	// Walk error propagation (missing specRoot, unreadable file, unreadable dir) + no specscore.yaml fallback.
	if vs, err := newOpenFlangeReferencesChecker(filepath.Join(t.TempDir(), "no-cfg"), true).check(filepath.Join(t.TempDir(), "missing-spec")); err == nil || len(vs) != 0 {
		t.Fatalf("expected walk error for missing specRoot, got (%+v, %v)", vs, err)
	}
	if _, err := newMeaningReferencesChecker(filepath.Join(t.TempDir(), "no-cfg"), true).check(filepath.Join(t.TempDir(), "missing-spec")); err == nil {
		t.Fatal("expected walk error for missing specRoot in meaning checker")
	}
	if os.Geteuid() != 0 {
		unreadableSpec := filepath.Join(t.TempDir(), "spec")
		unreadableMD := filepath.Join(unreadableSpec, "features", "locked", "README.md")
		writeFile(t, unreadableMD, "# Locked\n")
		_ = os.Chmod(unreadableMD, 0o000)
		t.Cleanup(func() { _ = os.Chmod(unreadableMD, 0o644) })
		if _, err := newOpenFlangeReferencesChecker("", true).check(unreadableSpec); err == nil {
			t.Fatal("expected read error for 0000 markdown file")
		}

		unreadableDirSpec := filepath.Join(t.TempDir(), "spec-dir")
		lockedDir := filepath.Join(unreadableDirSpec, "features", "locked-dir")
		writeFile(t, filepath.Join(lockedDir, "README.md"), "# Locked\n")
		_ = os.Chmod(lockedDir, 0o000)
		t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o755) })
		if _, err := newOpenFlangeReferencesChecker("", true).check(unreadableDirSpec); err == nil {
			t.Fatal("expected walk error for 0000 directory")
		}
	}
}

func countBySeverity(vs []Violation, sev string) int {
	n := 0
	for _, v := range vs {
		if v.Severity == sev {
			n++
		}
	}
	return n
}
