package runner

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadImpactFile_ValidAndErrors(t *testing.T) {
	dir := t.TempDir()

	// Missing file -> error.
	if _, err := LoadImpactFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected error for missing impact file")
	}

	// Malformed JSON -> error.
	badPath := filepath.Join(dir, "bad.json")
	writeFile(t, badPath, "{not-json")
	if _, err := LoadImpactFile(badPath); err == nil {
		t.Fatal("expected error for malformed impact JSON")
	}

	// Empty object -> error.
	emptyPath := filepath.Join(dir, "empty.json")
	writeFile(t, emptyPath, "{}")
	if _, err := LoadImpactFile(emptyPath); err == nil {
		t.Fatal("expected error for empty impact object")
	}

	// Valid codegrapher intel impact JSON.
	goodPath := filepath.Join(dir, "impact.json")
	writeFile(t, goodPath, `{
  "target": "pkg/auth/Verify",
  "totalAffected": 2,
  "affectedFiles": ["pkg/auth/verify.go"],
  "affectedNodes": [{"id":"n1","kind":"function","name":"Verify","qualifiedName":"pkg/auth.Verify","filePath":"pkg/auth/verify.go"}],
  "affectedTests": [{"id":"t1","kind":"test","name":"verify-test","filePath":"spec/features/auth/_tests/verify.md"}],
  "levels": {
    "syntactic": ["spec/features/billing/README.md"],
    "contractual": [{"id":"f1","edge":"openflange://acme/checkout/pay","producerNode":"api","consumerNode":"worker","message":"changed"}],
    "behavioral": [{"id":"cli/rehearse/run#req:run-report","kind":"req","name":"run-report","filePath":""}],
    "meaning": [{"id":"cli/studio/index#ac:two-repos","kind":"ac","name":"two-repos","filePath":""}]
  }
}`)
	impact, err := LoadImpactFile(goodPath)
	if err != nil {
		t.Fatalf("LoadImpactFile: %v", err)
	}
	if impact.Target != "pkg/auth/Verify" || len(impact.AffectedFiles) != 1 || len(impact.Levels.Contractual) != 1 {
		t.Fatalf("unexpected decoded impact: %+v", impact)
	}
}

func TestFilterAffectedScenarios_MatchesFilesSpecsSymbolsAndFlows(t *testing.T) {
	root := t.TempDir()
	sDirect := filepath.Join(root, "spec", "features", "direct", "_tests", "s.md")
	sFeat := filepath.Join(root, "spec", "features", "billing", "_tests", "bill.md")
	sAC := filepath.Join(root, "spec", "features", "other", "_tests", "ac.md")
	sREQ := filepath.Join(root, "spec", "features", "reports", "_tests", "rep.md")
	sFlow := filepath.Join(root, "spec", "features", "flows", "_tests", "flow.md")
	sUnrelated := filepath.Join(root, "spec", "features", "unrelated", "_tests", "u.md")
	sMissing := filepath.Join(root, "spec", "features", "unrelated", "_tests", "missing.md")

	writeFile(t, sDirect, "**Verifies:** direct#ac:one\n\n```bash\ntrue\n```\n")
	writeFile(t, sFeat, "**Verifies:** other#ac:bill\n\n```bash\ntrue\n```\n")
	writeFile(t, sAC, "**Verifies:** cli/studio/index#ac:two-repos\n\n```bash\ntrue\n```\n")
	writeFile(t, sREQ, "**Verifies:** cli/rehearse/run#ac:ok\n\n```bash\ntrue\n```\n")
	writeFile(t, sFlow, "**Verifies:** flows#ac:one\n\n```bash\necho openflange://acme/checkout/pay\n```\n")
	writeFile(t, sUnrelated, "**Verifies:** unrelated#ac:zero\n\n```bash\necho nothing\n```\n")

	impact := ChangeImpact{
		Target: "pkg/auth.Verify",
		AffectedFiles: []string{
			filepath.Join(root, "spec", "features", "direct", "_tests", "s.md"),
			"./spec/features/billing/README.md",
		},
		Levels: ImpactLevels{
			Syntactic:   []string{"spec/features/billing/README.md"},
			Contractual: []ImpactFinding{{Edge: "openflange://acme/checkout/pay"}},
			Behavioral:  []ImpactNodeRef{{ID: "cli/rehearse/run#req:run-report"}},
			Meaning:     []ImpactNodeRef{{ID: "cli/studio/index#ac:two-repos"}},
		},
	}

	candidates := []string{sDirect, sFeat, sAC, sREQ, sFlow, sUnrelated, sMissing}
	got := FilterAffectedScenarios(candidates, impact, root)
	want := []string{sDirect, sFeat, sAC, sREQ, sFlow}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FilterAffectedScenarios = %v, want %v", got, want)
	}

	// Zero-intersection returns nil/empty cleanly.
	empty := FilterAffectedScenarios([]string{sUnrelated}, ChangeImpact{Target: "no/such/Symbol"}, root)
	if len(empty) != 0 {
		t.Fatalf("expected 0 matches, got %v", empty)
	}

	// Unreadable file fails closed (does not match).
	swap(t, &osReadFileFn, func(string) ([]byte, error) { return nil, errors.New("boom") })
	if got := FilterAffectedScenarios([]string{sAC}, ChangeImpact{Target: "cli/studio/index#ac:two-repos"}, root); len(got) != 0 {
		t.Fatalf("expected 0 matches on read error, got %v", got)
	}
	_ = os.RemoveAll(root)
}

func TestNormalizeImpactPath_And_ExtractFeatureSlug(t *testing.T) {
	if got := normalizeImpactPath("", "/repo"); got != "" {
		t.Errorf("got %q, want empty", got)
	}
	// Symlinked path exercises EvalSymlinks fallback on all OSes (Linux & macOS).
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	linkDir := filepath.Join(base, "link")
	writeFile(t, filepath.Join(realDir, "spec", "a.md"), "ok")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if got := normalizeImpactPath(filepath.Join(linkDir, "spec", "a.md"), realDir); got != "spec/a.md" {
		t.Errorf("symlink normalizeImpactPath = %q, want spec/a.md", got)
	}
	if got := extractFeatureSlug("pkg/foo/bar.go"); got != "" {
		t.Errorf("got %q, want empty", got)
	}
	if got := extractFeatureSlug("spec/features/a/b/other.md"); got != "" {
		t.Errorf("got %q, want empty", got)
	}
	if got := extractFeatureSlug("spec/features/a/b/README.md"); got != "a/b" {
		t.Errorf("got %q, want a/b", got)
	}
	if got := extractFeatureSlug("spec/features/a/b/_tests/t.md"); got != "a/b" {
		t.Errorf("got %q, want a/b", got)
	}
}
