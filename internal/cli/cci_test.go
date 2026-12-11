package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/pkg/cci"
	"github.com/specscore/specscore-cli/pkg/projectdef"
)

func runCCICmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := cciCommand()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func TestCCIReport_EmptyAndPopulated(t *testing.T) {
	missingLedger := filepath.Join(t.TempDir(), "nonexistent.jsonl")

	// Empty ledger text output.
	out, err := runCCICmd(t, "report", "--ledger", missingLedger)
	if err != nil {
		t.Fatalf("empty ledger report error: %v", err)
	}
	if !strings.Contains(out, "empty ledger: 0 entries") || !strings.Contains(out, "Status: FAIL") {
		t.Fatalf("unexpected empty ledger text: %q", out)
	}

	// Empty ledger JSON output.
	jsonOut, err := runCCICmd(t, "report", "--ledger", missingLedger, "--format", "json")
	if err != nil {
		t.Fatalf("empty ledger json error: %v", err)
	}
	var rep cci.BLK06Report
	if err := json.Unmarshal([]byte(jsonOut), &rep); err != nil {
		t.Fatalf("invalid json output %q: %v", jsonOut, err)
	}
	if rep.Passed || rep.EntryCount != 0 || len(rep.Predicates) != 5 {
		t.Fatalf("unexpected empty json report: %+v", rep)
	}

	// Passing populated ledger (300 entries across 31 days and 2 principals).
	ledgerPath := filepath.Join(t.TempDir(), "ledger.jsonl")
	baseTs := int64(1700000000)
	step := int64(31*86400) / 299
	for i := 0; i < 300; i++ {
		principal := "human:aaa111222333"
		if i%2 == 1 {
			principal = "agent:antigravity"
		}
		err := cci.AppendLedger(ledgerPath, cci.LedgerEntry{
			TimestampUnix:       baseTs + int64(i)*step,
			PrincipalID:         principal,
			Category:            "A:codegrapher_intel",
			ActionDigest:        strings.Repeat("a", 64),
			Outcome:             "hit",
			EstimatedCostMicros: 500,
			SavedCostMicros:     500,
			TaskPassed:          true,
			Audited:             true,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	passOut, err := runCCICmd(t, "report", "--ledger", ledgerPath)
	if err != nil {
		t.Fatalf("passing ledger report error: %v", err)
	}
	if !strings.Contains(passOut, "Status: PASS (300 entries)") || !strings.Contains(passOut, "[PASS] audited_hits_zero_stale") {
		t.Fatalf("unexpected pass text output: %q", passOut)
	}

	// Synthetic test-worktree row is excluded from BLK-06 evaluation and reported cleanly.
	err = cci.AppendLedger(ledgerPath, cci.LedgerEntry{
		TimestampUnix:   1700000000,
		PrincipalID:     "session:test",
		Worktree:        "/var/folders/c6/abc/T/TestFake999/001",
		Category:        "F:rehearse_verify",
		ActionDigest:    strings.Repeat("f", 64),
		Outcome:         "hit",
		SavedCostMicros: 999,
		TaskPassed:      true,
		Audited:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	exclOut, err := runCCICmd(t, "report", "--ledger", ledgerPath)
	if err != nil {
		t.Fatalf("excluded ledger report error: %v", err)
	}
	if !strings.Contains(exclOut, "Excluded: 1 synthetic test-worktree entries") || !strings.Contains(exclOut, "Status: PASS (300 entries)") {
		t.Fatalf("expected excluded count line in report, got: %q", exclOut)
	}
}

func TestCCIReport_ErrorPaths(t *testing.T) {
	if _, err := runCCICmd(t, "report", "--format", "xml"); err == nil {
		t.Fatal("expected error for invalid --format")
	}

	badLedger := filepath.Join(t.TempDir(), "corrupt.jsonl")
	if err := os.WriteFile(badLedger, []byte(`{"timestamp_unix":1.5}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCCICmd(t, "report", "--ledger", badLedger); err == nil {
		t.Fatal("expected error for corrupt ledger")
	}

	origPathFn := defaultCCILedgerPathFn
	t.Cleanup(func() { defaultCCILedgerPathFn = origPathFn })
	defaultCCILedgerPathFn = func(string) (string, error) { return "", errors.New("no home") }
	if _, err := runCCICmd(t, "report"); err == nil {
		t.Fatal("expected error when ledger path resolution fails")
	}
	defaultCCILedgerPathFn = origPathFn

	swapJSON(t, errors.New("encode boom"))
	missingLedger := filepath.Join(t.TempDir(), "missing.jsonl")
	if _, err := runCCICmd(t, "report", "--ledger", missingLedger, "--format", "json"); err == nil {
		t.Fatal("expected JSON encode error")
	}
}

func TestSpecLint_OfflineFlag(t *testing.T) {
	root := t.TempDir()
	cfg := projectdef.SchemaHeader + "\n" +
		"project:\n  host: github.com\n  org: acme\n  repo: spec\n" +
		"openflange:\n  pins:\n    - repo: github.com/acme/absent\n      ref: 1111111111111111111111111111111111111111\n"
	if err := os.WriteFile(filepath.Join(root, projectdef.SpecConfigFile), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	featDir := filepath.Join(root, "spec", "features", "demo")
	if err := os.MkdirAll(featDir, 0o755); err != nil {
		t.Fatal(err)
	}
	featBody := "# Feature: Demo\n\n**Status:** Draft\n**Source Ideas:** —\n**Flows:** openflange://github.com/acme/absent/flow\n\n## Summary\n\nx\n"
	if err := os.WriteFile(filepath.Join(featDir, "README.md"), []byte(featBody), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default (not offline): error.
	if _, _, err := runSpec(t, "lint", "--project", root, "--rules=openflange-references"); err == nil {
		t.Fatal("expected error for unavailable external checkout without --offline")
	}
	// With --offline: downgraded to warning, so --severity=error passes with 0 errors and --severity=warning shows warning.
	out, _, err := runSpec(t, "lint", "--project", root, "--rules=openflange-references", "--offline", "--severity=warning")
	if err == nil || !strings.Contains(out, "[warning] openflange-references") {
		t.Fatalf("expected warning under --offline --severity=warning, got err=%v out=%q", err, out)
	}
}
