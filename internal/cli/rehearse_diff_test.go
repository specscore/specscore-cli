package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/internal/rehearse/runner"
	"github.com/specscore/specscore-cli/pkg/cci"
)

func TestRehearseRun_RejectsAlternativeFlag(t *testing.T) {
	file := writeScenario(t, "echo hi")
	_, _, err := runRehearseCmd(t, "run", file, "--alternative", "feat")
	if err == nil {
		t.Fatal("expected unknown flag error for --alternative")
	}
	if !strings.Contains(err.Error(), "unknown flag: --alternative") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRehearseRun_CompareAndExpectedDiffAC(t *testing.T) {
	dir := t.TempDir()
	restoreWd := osGetwdFn
	osGetwdFn = func() (string, error) { return dir, nil }
	t.Cleanup(func() { osGetwdFn = restoreWd })

	// Invalid --expected-diff-ac syntax exits 2.
	_, _, err := runRehearseCmd(t, "run", "--compare", "a..b", "--expected-diff-ac", "bad-ref")
	if code := rehearseExit(t, err); code != 2 {
		t.Fatalf("expected exit 2 for bad --expected-diff-ac, got %d (%v)", code, err)
	}

	// Invalid --compare syntax exits 2.
	_, _, err = runRehearseCmd(t, "run", "--compare", "no-dots")
	if code := rehearseExit(t, err); code != 2 {
		t.Fatalf("expected exit 2 for bad --compare, got %d (%v)", code, err)
	}

	origCompare := compareRehearseFn
	t.Cleanup(func() { compareRehearseFn = origCompare })

	// Clean zero_regression in human and json formats.
	compareRehearseFn = func(opts runner.CompareOptions) runner.DiffReport {
		return runner.DiffReport{
			BaselineRef: opts.BaselineRef,
			ProposedRef: opts.ProposedRef,
			Verdict:     runner.DiffVerdictZeroRegression,
			Entries: []runner.DiffEntry{
				{File: "s.md", ACID: "demo#ac:one", Verdict: runner.DiffVerdictZeroRegression, BaselineStatus: "pass", ProposedStatus: "pass"},
			},
			Summary: runner.DiffSummary{Total: 1, ZeroRegression: 1},
		}
	}
	out, _, err := runRehearseCmd(t, "run", "--compare", "main..feat", "--expected-diff-ac", "demo#ac:one")
	if err != nil || !strings.Contains(out, "zero_regression") {
		t.Fatalf("human compare got err=%v out=%q", err, out)
	}

	jsonOut, _, err := runRehearseCmd(t, "run", "--compare", "main..feat", "--format", "json")
	if err != nil {
		t.Fatalf("json compare err=%v", err)
	}
	var decoded runner.DiffReport
	if uErr := json.Unmarshal([]byte(jsonOut), &decoded); uErr != nil || decoded.Verdict != runner.DiffVerdictZeroRegression {
		t.Fatalf("decoded=%+v err=%v", decoded, uErr)
	}

	// JSON encode failure exits 10.
	isolateRehearseCCIEnv(t)
	cmd := rehearseCommand()
	cmd.SetOut(failWriter{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"run", "--compare", "main..feat", "--format", "json"})
	if code := rehearseExit(t, cmd.Execute()); code != 10 {
		t.Fatalf("expected exit 10 on json write failure, got %d", code)
	}

	// Semantic regression exits 1.
	compareRehearseFn = func(opts runner.CompareOptions) runner.DiffReport {
		return runner.DiffReport{
			BaselineRef: opts.BaselineRef,
			ProposedRef: opts.ProposedRef,
			Verdict:     runner.DiffVerdictSemanticRegression,
			Summary:     runner.DiffSummary{Total: 1, SemanticRegression: 1},
		}
	}
	_, _, err = runRehearseCmd(t, "run", "--compare", "main..feat")
	if code := rehearseExit(t, err); code != 1 {
		t.Fatalf("expected exit 1 on regression, got %d (%v)", code, err)
	}
}

func TestRehearseRun_AffectedImpactFiltering(t *testing.T) {
	dir := t.TempDir()
	restoreWd := osGetwdFn
	osGetwdFn = func() (string, error) { return dir, nil }
	t.Cleanup(func() { osGetwdFn = restoreWd })

	// Missing impact file exits 2.
	_, _, err := runRehearseCmd(t, "run", "--affected", filepath.Join(dir, "missing.json"))
	if code := rehearseExit(t, err); code != 2 {
		t.Fatalf("expected exit 2 for missing impact file, got %d", code)
	}

	// Valid impact file matching 0 scenarios exits 0 cleanly (human and json).
	impactPath := filepath.Join(dir, "impact.json")
	if wErr := os.WriteFile(impactPath, []byte(`{"target":"demo/x#ac:one"}`), 0o644); wErr != nil {
		t.Fatal(wErr)
	}
	otherScen := writeFilterScenario(t, "other/y#ac:two", "echo hi")

	out, _, err := runRehearseCmd(t, "run", otherScen, "--affected", impactPath, "--no-cci")
	if err != nil || !strings.Contains(out, "No scenarios affected") {
		t.Fatalf("expected clean zero-affected human output, got err=%v out=%q", err, out)
	}
	jsonOut, _, err := runRehearseCmd(t, "run", otherScen, "--affected", impactPath, "--format", "json", "--no-cci")
	if err != nil || strings.TrimSpace(jsonOut) != "[]" {
		t.Fatalf("expected empty JSON array, got err=%v out=%q", err, jsonOut)
	}

	// Matching scenario runs cleanly.
	matchedScen := writeFilterScenario(t, "demo/x#ac:one", "echo matched")
	out, _, err = runRehearseCmd(t, "run", matchedScen, otherScen, "--affected", impactPath, "--no-cci")
	if err != nil || !strings.Contains(out, "1 pass") {
		t.Fatalf("expected 1 matched passing scenario, got err=%v out=%q", err, out)
	}
}

func TestRehearseRun_StrictAndCCIErrorPaths(t *testing.T) {
	dir := t.TempDir()
	restoreWd := osGetwdFn
	osGetwdFn = func() (string, error) { return dir, nil }
	t.Cleanup(func() { osGetwdFn = restoreWd })

	// Unknown git provenance under --strict yields inconclusive + exit 1 (both unfiltered & filtered).
	restoreExec := runner.ExecCommandFn
	runner.ExecCommandFn = func(string, string, ...string) ([]byte, error) {
		return nil, errors.New("not a git repo")
	}
	t.Cleanup(func() { runner.ExecCommandFn = restoreExec })

	scen := writeFilterScenario(t, "demo/x#ac:strict", "echo hi")
	out, _, err := runRehearseCmd(t, "run", scen, "--strict", "--no-cci")
	if code := rehearseExit(t, err); code != 1 {
		t.Fatalf("strict unknown git should exit 1, got %d (%v)\n%s", code, err, out)
	}
	if !strings.Contains(out, "inconclusive") {
		t.Fatalf("expected inconclusive in output:\n%s", out)
	}

	// Same with --filter active (covers renderHumanWithFilter inconclusive path).
	outF, _, err := runRehearseCmd(t, "run", scen, "--strict", "--filter", "demo/x#ac:strict", "--no-cci")
	if code := rehearseExit(t, err); code != 1 {
		t.Fatalf("filtered strict should exit 1, got %d (%v)\n%s", code, err, outF)
	}
	if !strings.Contains(outF, "1 inconclusive") {
		t.Fatalf("expected 1 inconclusive in filtered output:\n%s", outF)
	}

	// runWithCCIFn error paths (unfiltered and filtered).
	origRun := runWithCCIFn
	t.Cleanup(func() { runWithCCIFn = origRun })
	runWithCCIFn = func(blocks.Registry, []string, runner.RunOptions, runner.CCIConfig) ([]runner.ScenarioReport, error) {
		return nil, errors.New("cci store failure")
	}

	_, _, err = runRehearseCmd(t, "run", scen)
	if code := rehearseExit(t, err); code != 10 {
		t.Fatalf("expected exit 10 on CCI error, got %d", code)
	}
	_, _, err = runRehearseCmd(t, "run", scen, "--filter", "demo/x#ac:strict")
	if code := rehearseExit(t, err); code != 10 {
		t.Fatalf("expected exit 10 on filtered CCI error, got %d", code)
	}
}

func TestRehearseRun_CCIFlagsIntegrationWithCCIReport(t *testing.T) {
	dir := t.TempDir()
	cciDir := filepath.Join(dir, "cci")
	ledgerPath := filepath.Join(cciDir, "ledger.jsonl")
	scen := writeFilterScenario(t, "demo/x#ac:cci", "echo cached")

	restoreExec := runner.ExecCommandFn
	runner.ExecCommandFn = func(d, name string, args ...string) ([]byte, error) {
		switch {
		case args[0] == "rev-parse" && args[1] == "HEAD":
			return []byte(strings.Repeat("f", 40) + "\n"), nil
		case args[0] == "rev-parse" && args[1] == "--show-toplevel":
			return []byte(d + "\n"), nil
		case args[0] == "status":
			return []byte(""), nil
		}
		return nil, errors.New("not configured")
	}
	t.Cleanup(func() { runner.ExecCommandFn = restoreExec })

	restoreNow := runner.NowFn
	runner.NowFn = func() time.Time { return time.Unix(1700000500, 0) }
	t.Cleanup(func() { runner.NowFn = restoreNow })

	// First run -> miss + write.
	_, _, err := runRehearseCmd(t, "run", scen, "--cci-dir", cciDir, "--cci-ledger", ledgerPath, "--principal", "agent:cli-test")
	if err != nil {
		t.Fatalf("first CCI run: %v", err)
	}

	// Second run -> cache hit.
	jsonOut, _, err := runRehearseCmd(t, "run", scen, "--format", "json", "--cci-dir", cciDir, "--cci-ledger", ledgerPath, "--principal", "agent:cli-test")
	if err != nil {
		t.Fatalf("second CCI run: %v", err)
	}
	var reports []runner.ScenarioReport
	if err := json.Unmarshal([]byte(jsonOut), &reports); err != nil || len(reports) != 1 || !reports[0].CacheHit {
		t.Fatalf("expected cache_hit=true report, got err=%v out=%s", err, jsonOut)
	}

	// specscore cci report counts the Category F ledger entries when test worktrees are explicitly included.
	cciJSON, err := runCCICmd(t, "report", "--ledger", ledgerPath, "--include-test-entries", "--format", "json")
	if err != nil {
		t.Fatalf("cci report: %v", err)
	}
	var blk06 cci.BLK06Report
	if err := json.Unmarshal([]byte(cciJSON), &blk06); err != nil {
		t.Fatalf("unmarshal blk06: %v", err)
	}
	if blk06.EntryCount != 2 || blk06.AuditedHits != 1 {
		t.Fatalf("expected 2 entries and 1 audited hit in BLK-06 report, got %+v", blk06)
	}
}
