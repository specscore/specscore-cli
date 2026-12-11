package cci

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makePassingEntries(n int) []LedgerEntry {
	entries := make([]LedgerEntry, 0, n)
	baseTs := int64(1700000000)
	step := (31 * 86400) / int64(n-1)
	for i := 0; i < n; i++ {
		principal := "human:aaa111222333"
		if i%2 == 1 {
			principal = "agent:antigravity"
		}
		entries = append(entries, LedgerEntry{
			TimestampUnix:       baseTs + int64(i)*step,
			PrincipalID:         principal,
			Worktree:            "wt-1",
			Category:            "A:codegrapher_intel",
			ActionDigest:        strings.Repeat("a", 64),
			Outcome:             "hit",
			DurationMS:          20,
			BaselineDurationMS:  200,
			EstimatedCostMicros: 500,
			SavedCostMicros:     500,
			TaskPassed:          true,
			Audited:             true,
			AuditMismatch:       false,
		})
	}
	return entries
}

func TestAppendAndReadLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cci", "ledger.jsonl")

	e1 := LedgerEntry{
		TimestampUnix: 1700000000,
		PrincipalID:   "human:abc123def456",
		ActionDigest:  strings.Repeat("a", 64),
		Outcome:       "hit",
		TaskPassed:    true,
	}
	e2 := LedgerEntry{
		TimestampUnix: 1700000100,
		PrincipalID:   "agent:antigravity",
		ActionDigest:  strings.Repeat("b", 64),
		Outcome:       "miss",
		TaskPassed:    true,
	}

	if err := AppendLedger(path, e1); err != nil {
		t.Fatalf("AppendLedger 1 failed: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := AppendLedger(path, e2); err != nil {
		t.Fatalf("AppendLedger 2 failed: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(after), string(before)) {
		t.Fatal("AppendLedger modified earlier line")
	}

	// Add a blank line to ensure ReadLedger skips blank lines cleanly.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("\n")
	_ = f.Close()

	got, err := ReadLedger(path)
	if err != nil {
		t.Fatalf("ReadLedger failed: %v", err)
	}
	if len(got) != 2 || got[0].PrincipalID != e1.PrincipalID || got[1].PrincipalID != e2.PrincipalID {
		t.Fatalf("ReadLedger got %+v", got)
	}
}

func TestAppendAndReadLedger_Errors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.jsonl")

	if err := AppendLedger(path, LedgerEntry{PrincipalID: "p", ActionDigest: "d"}); err == nil {
		t.Fatal("expected error for non-positive timestamp")
	}
	if err := AppendLedger(path, LedgerEntry{TimestampUnix: 1, ActionDigest: "d"}); err == nil {
		t.Fatal("expected error for empty principal")
	}
	if err := AppendLedger(path, LedgerEntry{TimestampUnix: 1, PrincipalID: "p"}); err == nil {
		t.Fatal("expected error for empty action_digest")
	}
	if err := AppendLedger(path, LedgerEntry{TimestampUnix: 1, PrincipalID: string([]byte{0xff}), ActionDigest: "d"}); err == nil {
		t.Fatal("expected error for invalid UTF-8 in ledger entry")
	}

	blocking := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(blocking, []byte("x"), 0o600)
	if err := AppendLedger(filepath.Join(blocking, "ledger.jsonl"), LedgerEntry{TimestampUnix: 1, PrincipalID: "p", ActionDigest: "d"}); err == nil {
		t.Fatal("expected MkdirAll error")
	}
	ro := filepath.Join(t.TempDir(), "ro.jsonl")
	_ = os.WriteFile(ro, []byte(""), 0o400)
	if err := AppendLedger(ro, LedgerEntry{TimestampUnix: 1, PrincipalID: "p", ActionDigest: "d"}); err == nil && os.Geteuid() != 0 {
		t.Fatal("expected OpenFile error for read-only ledger")
	}

	if _, err := ReadLedger(filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Fatal("expected error reading missing ledger")
	}

	badFloat := filepath.Join(t.TempDir(), "bad-float.jsonl")
	_ = os.WriteFile(badFloat, []byte(`{"timestamp_unix":1.5}`+"\n"), 0o600)
	if _, err := ReadLedger(badFloat); err == nil {
		t.Fatal("expected ReadLedger to reject float in JSONL")
	}

	badType := filepath.Join(t.TempDir(), "bad-type.jsonl")
	_ = os.WriteFile(badType, []byte(`{"timestamp_unix":"not-an-int"}`+"\n"), 0o600)
	if _, err := ReadLedger(badType); err == nil {
		t.Fatal("expected ReadLedger to reject type mismatch")
	}

	// Reading a directory triggers scanner.Err().
	if _, err := ReadLedger(t.TempDir()); err == nil {
		t.Fatal("expected ReadLedger to fail on directory")
	}

	// Write failure on append.
	origAppendWrite := appendLedgerWriteFn
	t.Cleanup(func() { appendLedgerWriteFn = origAppendWrite })
	appendLedgerWriteFn = func(*os.File, []byte) error { return os.ErrClosed }
	if err := AppendLedger(path, LedgerEntry{TimestampUnix: 1, PrincipalID: "p", ActionDigest: "d"}); err == nil {
		t.Fatal("expected AppendLedger write error")
	}
}

func TestEvaluateBLK06_PassAndAllFivePredicateFailures(t *testing.T) {
	// Empty ledger fails cleanly.
	emptyRep := EvaluateBLK06(nil, BLK06Config{})
	if emptyRep.Passed || len(emptyRep.Predicates) != 5 {
		t.Fatalf("empty ledger report = %+v", emptyRep)
	}

	// All 5 predicates pass with 300 entries over 31 days, 2 principals, 50% savings, 100% pass, 300 audited, 0 mismatches.
	entries := makePassingEntries(300)
	rep := EvaluateBLK06(entries, DefaultBLK06Config())
	if !rep.Passed {
		t.Fatalf("expected BLK-06 pass, got %+v", rep)
	}
	if rep.ObservationDays < 30 || rep.DistinctPrincipals != 2 || rep.PercentageSavedTenths != 500 || rep.TaskPassRateTenths != 1000 || rep.AuditedHits != 300 || rep.AuditMismatches != 0 {
		t.Fatalf("unexpected metrics: %+v", rep)
	}

	// 1. Short window (< 30 days).
	shortWin := makePassingEntries(300)
	for i := range shortWin {
		shortWin[i].TimestampUnix = 1700000000 + int64(i)*60
	}
	if r := EvaluateBLK06(shortWin, DefaultBLK06Config()); r.Passed || r.Predicates[0].Passed {
		t.Fatalf("short window must fail predicate 0: %+v", r.Predicates[0])
	}

	// 2. Single principal (< 2).
	onePrincipal := makePassingEntries(300)
	for i := range onePrincipal {
		onePrincipal[i].PrincipalID = "human:onlyone"
	}
	if r := EvaluateBLK06(onePrincipal, DefaultBLK06Config()); r.Passed || r.Predicates[1].Passed {
		t.Fatalf("single principal must fail predicate 1: %+v", r.Predicates[1])
	}

	// 3. Low / negative cost savings (< 30%).
	lowSave := makePassingEntries(300)
	for i := range lowSave {
		lowSave[i].EstimatedCostMicros = 900
		lowSave[i].SavedCostMicros = -100
	}
	if r := EvaluateBLK06(lowSave, DefaultBLK06Config()); r.Passed || r.Predicates[2].Passed {
		t.Fatalf("low savings must fail predicate 2: %+v", r.Predicates[2])
	}

	// 4. Low task pass rate (< 93.0%).
	lowPass := makePassingEntries(300)
	for i := 0; i < 30; i++ {
		lowPass[i].TaskPassed = false
	}
	if r := EvaluateBLK06(lowPass, DefaultBLK06Config()); r.Passed || r.Predicates[3].Passed {
		t.Fatalf("low task pass rate must fail predicate 3: %+v", r.Predicates[3])
	}

	// 5a. Insufficient audited hits (< 300).
	fewAudits := makePassingEntries(299)
	if r := EvaluateBLK06(fewAudits, DefaultBLK06Config()); r.Passed || r.Predicates[4].Passed {
		t.Fatalf("299 audited hits must fail predicate 4: %+v", r.Predicates[4])
	}

	// 5b. Non-zero audit mismatch (> 0).
	staleAudit := makePassingEntries(300)
	staleAudit[10].AuditMismatch = true
	if r := EvaluateBLK06(staleAudit, DefaultBLK06Config()); r.Passed || r.Predicates[4].Passed {
		t.Fatalf("stale audit mismatch must fail predicate 4: %+v", r.Predicates[4])
	}

	// Negative config values normalize back to defaults.
	negCfg := BLK06Config{MaxPassRateMarginTenths: -1, MaxAuditMismatches: -1}
	if r := EvaluateBLK06(entries, negCfg); !r.Passed {
		t.Fatalf("normalized config should pass: %+v", r)
	}
}

func TestIsTestWorktreeAndEvaluateBLK06Exclusion(t *testing.T) {
	if IsTestWorktree("") {
		t.Fatal("empty path should not be a test worktree")
	}
	if IsTestWorktree("/Users/alex/projects/code-grapher/codegrapher") {
		t.Fatal("real project path should not be a test worktree")
	}
	if IsTestWorktree("/tmp/my-real-checkout") {
		t.Fatal("/tmp/my-real-checkout without Test... digits segment should not be a test worktree")
	}
	if !IsTestWorktree("/var/folders/c6/abc/T/TestFoo123/001") {
		t.Fatal("macOS /var/folders T/TestFoo123/001 must be detected as test worktree")
	}
	if !IsTestWorktree("/private/var/folders/c6/abc/T/TestBar_Baz456/001") {
		t.Fatal("macOS /private/var/folders must be detected as test worktree")
	}
	if !IsTestWorktree("/tmp/TestBaz789/001") {
		t.Fatal("Linux /tmp/TestBaz789/001 must be detected as test worktree")
	}
	customTmp := filepath.Join(t.TempDir(), "nested")
	if !IsTestWorktree(customTmp) {
		t.Fatalf("t.TempDir() path %q must be detected as test worktree", customTmp)
	}
	t.Setenv("TMPDIR", "/custom/sandbox-tmp")
	if !IsTestWorktree("/custom/sandbox-tmp/TestCustomRun99/001") {
		t.Fatal("custom os.TempDir() + Test segment must be detected as test worktree")
	}

	realDay0 := []LedgerEntry{
		{
			TimestampUnix:       1796982708,
			PrincipalID:         "agent:antigravity",
			Worktree:            "/Users/alex/projects/code-grapher/codegrapher",
			Category:            "A:codegrapher_intel",
			ActionDigest:        strings.Repeat("a", 64),
			Outcome:             "miss",
			EstimatedCostMicros: 2000,
			TaskPassed:          true,
		},
		{
			TimestampUnix:       1767323045,
			PrincipalID:         "session:test",
			Worktree:            "/var/folders/c6/pty/T/TestRehearseRun_ReportOutWritesEnvelope123/001",
			Category:            "F:rehearse_verify",
			ActionDigest:        strings.Repeat("b", 64),
			Outcome:             "hit",
			EstimatedCostMicros: 0,
			SavedCostMicros:     130,
			TaskPassed:          true,
			Audited:             true,
		},
	}
	rep := EvaluateBLK06(realDay0, DefaultBLK06Config())
	if rep.ExcludedTestEntries != 1 {
		t.Fatalf("ExcludedTestEntries = %d, want 1", rep.ExcludedTestEntries)
	}
	if rep.EntryCount != 1 {
		t.Fatalf("EntryCount = %d, want 1", rep.EntryCount)
	}
	if rep.ObservationDays != 0 || rep.AuditedHits != 0 || rep.DistinctPrincipals != 1 || rep.Passed {
		t.Fatalf("synthetic test row leaked into BLK-06 metrics: %+v", rep)
	}
	incCfg := DefaultBLK06Config()
	incCfg.IncludeTestEntries = true
	repIncluded := EvaluateBLK06(realDay0, incCfg)
	if repIncluded.ExcludedTestEntries != 0 || repIncluded.EntryCount != 2 || repIncluded.AuditedHits != 1 {
		t.Fatalf("IncludeTestEntries=true should include all rows: %+v", repIncluded)
	}
}
