package cci

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// LedgerEntry is one append-only JSONL record in the CCI empirical ledger.
// All numeric fields are integer milliseconds, microseconds, or Unix seconds
// so records conform to integer-only RFC 8785 JCS canonicalization.
type LedgerEntry struct {
	TimestampUnix       int64  `json:"timestamp_unix"`
	PrincipalID         string `json:"principal_id"`
	Worktree            string `json:"worktree"`
	Category            string `json:"category"`
	ActionDigest        string `json:"action_digest"`
	Outcome             string `json:"outcome"`
	DurationMS          int64  `json:"duration_ms"`
	BaselineDurationMS  int64  `json:"baseline_duration_ms"`
	EstimatedCostMicros int64  `json:"estimated_cost_micros"`
	SavedCostMicros     int64  `json:"saved_cost_micros"`
	TaskPassed          bool   `json:"task_passed"`
	Audited             bool   `json:"audited"`
	AuditMismatch       bool   `json:"audit_mismatch"`
}

var appendLedgerWriteFn = func(f *os.File, b []byte) error {
	_, err := f.Write(b)
	return err
}

// AppendLedger appends one canonical JCS JSONL record to path without
// modifying or truncating earlier lines.
func AppendLedger(path string, entry LedgerEntry) error {
	if entry.TimestampUnix <= 0 {
		return fmt.Errorf("ledger entry timestamp_unix must be > 0")
	}
	if strings.TrimSpace(entry.PrincipalID) == "" {
		return fmt.Errorf("ledger entry principal_id must be non-empty")
	}
	if strings.TrimSpace(entry.ActionDigest) == "" {
		return fmt.Errorf("ledger entry action_digest must be non-empty")
	}
	line, err := Canonicalize(entry)
	if err != nil {
		return fmt.Errorf("canonicalizing ledger entry: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating ledger dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("opening ledger: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := appendLedgerWriteFn(f, append(line, '\n')); err != nil {
		return fmt.Errorf("appending ledger entry: %w", err)
	}
	return nil
}

// ReadLedger reads all JSONL records from path, failing closed on any
// malformed line or non-integer/non-ASCII JCS violation.
func ReadLedger(path string) ([]LedgerEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	var entries []LedgerEntry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		if _, err := CanonicalizeJSON([]byte(raw)); err != nil {
			return nil, fmt.Errorf("ledger line %d: %w", lineNo, err)
		}
		var entry LedgerEntry
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
			return nil, fmt.Errorf("ledger line %d: %w", lineNo, err)
		}
		entries = append(entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading ledger: %w", err)
	}
	return entries, nil
}

// BLK06Config configures thresholds for the 5-predicate BLK-06 empirical gate.
type BLK06Config struct {
	MinObservationDays      int64 `json:"min_observation_days"`
	MinDistinctPrincipals   int   `json:"min_distinct_principals"`
	MinSavingsTenths        int64 `json:"min_savings_tenths"`
	BaselinePassRateTenths  int64 `json:"baseline_pass_rate_tenths"`
	MaxPassRateMarginTenths int64 `json:"max_pass_rate_margin_tenths"`
	MinAuditedHits          int   `json:"min_audited_hits"`
	MaxAuditMismatches      int   `json:"max_audit_mismatches"`
	IncludeTestEntries      bool  `json:"include_test_entries,omitempty"`
}

// DefaultBLK06Config returns the canonical BLK-06 empirical thresholds:
// 30-day window, >=2 principals, >=30.0% cost savings, task pass rate within
// 2.0% of 95.0% baseline (93.0%), >=300 audited hits, and 0 audit mismatches.
func DefaultBLK06Config() BLK06Config {
	return BLK06Config{
		MinObservationDays:      30,
		MinDistinctPrincipals:   2,
		MinSavingsTenths:        300,
		BaselinePassRateTenths:  950,
		MaxPassRateMarginTenths: 20,
		MinAuditedHits:          300,
		MaxAuditMismatches:      0,
	}
}

// BLK06PredicateResult captures the pass/fail status and explanation of one BLK-06 predicate.
type BLK06PredicateResult struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Reason string `json:"reason"`
}

// BLK06Report summarizes the full 5-predicate BLK-06 empirical evaluation.
type BLK06Report struct {
	Passed                   bool                   `json:"passed"`
	EntryCount               int                    `json:"entry_count"`
	ObservationDays          int64                  `json:"observation_days"`
	DistinctPrincipals       int                    `json:"distinct_principals"`
	TotalEstimatedCostMicros int64                  `json:"total_estimated_cost_micros"`
	TotalSavedCostMicros     int64                  `json:"total_saved_cost_micros"`
	BaselineCostMicros       int64                  `json:"baseline_cost_micros"`
	PercentageSavedTenths    int64                  `json:"percentage_saved_tenths"`
	TaskPassRateTenths       int64                  `json:"task_pass_rate_tenths"`
	AuditedHits              int                    `json:"audited_hits"`
	AuditMismatches          int                    `json:"audit_mismatches"`
	ExcludedTestEntries      int                    `json:"excluded_test_entries,omitempty"`
	Predicates               []BLK06PredicateResult `json:"predicates"`
}

var goTestTempSegmentPattern = regexp.MustCompile(`^Test[A-Za-z0-9_-]*[0-9]+$`)

// IsTestWorktree reports whether worktree points inside a system temp directory
// under a Go testing.T.TempDir() segment (e.g. /var/folders/.../T/TestFoo123/001).
func IsTestWorktree(worktree string) bool {
	norm := strings.ReplaceAll(strings.TrimSpace(worktree), "\\", "/")
	if norm == "" {
		return false
	}
	inTempRoot := false
	for _, prefix := range []string{"/tmp/", "/private/tmp/", "/var/folders/", "/private/var/folders/"} {
		if strings.HasPrefix(norm, prefix) {
			inTempRoot = true
			break
		}
	}
	if !inTempRoot {
		if sysTmp := strings.TrimRight(strings.ReplaceAll(os.TempDir(), "\\", "/"), "/"); sysTmp != "" && strings.HasPrefix(norm, sysTmp+"/") {
			inTempRoot = true
		}
	}
	if !inTempRoot {
		return false
	}
	for seg := range strings.SplitSeq(norm, "/") {
		if goTestTempSegmentPattern.MatchString(seg) {
			return true
		}
	}
	return false
}

// EvaluateBLK06 evaluates all 5 BLK-06 empirical gate predicates over entries,
// excluding synthetic entries whose Worktree is a temporary Go test directory.
func EvaluateBLK06(entries []LedgerEntry, cfg BLK06Config) BLK06Report {
	cfg = normalizeBLK06Config(cfg)
	var rep BLK06Report

	principals := make(map[string]struct{})
	var minTs, maxTs int64
	var passedTasks int64

	for _, e := range entries {
		if !cfg.IncludeTestEntries && IsTestWorktree(e.Worktree) {
			rep.ExcludedTestEntries++
			continue
		}
		if rep.EntryCount == 0 || e.TimestampUnix < minTs {
			minTs = e.TimestampUnix
		}
		if rep.EntryCount == 0 || e.TimestampUnix > maxTs {
			maxTs = e.TimestampUnix
		}
		rep.EntryCount++
		if p := strings.TrimSpace(e.PrincipalID); p != "" {
			principals[p] = struct{}{}
		}
		rep.TotalEstimatedCostMicros += e.EstimatedCostMicros
		rep.TotalSavedCostMicros += e.SavedCostMicros
		if e.TaskPassed {
			passedTasks++
		}
		if e.Audited {
			rep.AuditedHits++
		}
		if e.AuditMismatch {
			rep.AuditMismatches++
		}
	}

	if rep.EntryCount > 0 && maxTs >= minTs {
		rep.ObservationDays = (maxTs - minTs) / 86400
	}
	rep.DistinctPrincipals = len(principals)
	rep.BaselineCostMicros = rep.TotalEstimatedCostMicros + rep.TotalSavedCostMicros
	if rep.BaselineCostMicros > 0 {
		rep.PercentageSavedTenths = (rep.TotalSavedCostMicros * 1000) / rep.BaselineCostMicros
	}
	if rep.EntryCount > 0 {
		rep.TaskPassRateTenths = (passedTasks * 1000) / int64(rep.EntryCount)
	}

	p1Pass := rep.EntryCount > 0 && (maxTs-minTs) >= cfg.MinObservationDays*86400
	p1Reason := fmt.Sprintf("%d days observed (need >= %d days)", rep.ObservationDays, cfg.MinObservationDays)

	p2Pass := rep.DistinctPrincipals >= cfg.MinDistinctPrincipals
	p2Reason := fmt.Sprintf("%d distinct principal(s) (need >= %d)", rep.DistinctPrincipals, cfg.MinDistinctPrincipals)

	p3Pass := rep.BaselineCostMicros > 0 && rep.TotalSavedCostMicros*1000 >= cfg.MinSavingsTenths*rep.BaselineCostMicros
	p3Reason := fmt.Sprintf("%d.%d%% net cost reduction (need >= %d.%d%%)",
		rep.PercentageSavedTenths/10, abs64(rep.PercentageSavedTenths%10),
		cfg.MinSavingsTenths/10, abs64(cfg.MinSavingsTenths%10))

	minPassTenths := cfg.BaselinePassRateTenths - cfg.MaxPassRateMarginTenths
	p4Pass := rep.EntryCount > 0 && rep.TaskPassRateTenths >= minPassTenths
	p4Reason := fmt.Sprintf("%d.%d%% task pass rate (need >= %d.%d%%)",
		rep.TaskPassRateTenths/10, abs64(rep.TaskPassRateTenths%10),
		minPassTenths/10, abs64(minPassTenths%10))

	p5Pass := rep.AuditedHits >= cfg.MinAuditedHits && rep.AuditMismatches <= cfg.MaxAuditMismatches
	p5Reason := fmt.Sprintf("%d audited hits with %d mismatches (need >= %d hits and <= %d mismatches)",
		rep.AuditedHits, rep.AuditMismatches, cfg.MinAuditedHits, cfg.MaxAuditMismatches)

	rep.Predicates = []BLK06PredicateResult{
		{Name: "observation_window", Passed: p1Pass, Reason: p1Reason},
		{Name: "distinct_principals", Passed: p2Pass, Reason: p2Reason},
		{Name: "net_cost_reduction", Passed: p3Pass, Reason: p3Reason},
		{Name: "task_pass_rate", Passed: p4Pass, Reason: p4Reason},
		{Name: "audited_hits_zero_stale", Passed: p5Pass, Reason: p5Reason},
	}

	rep.Passed = p1Pass && p2Pass && p3Pass && p4Pass && p5Pass
	return rep
}

func normalizeBLK06Config(cfg BLK06Config) BLK06Config {
	def := DefaultBLK06Config()
	if cfg.MinObservationDays <= 0 {
		cfg.MinObservationDays = def.MinObservationDays
	}
	if cfg.MinDistinctPrincipals <= 0 {
		cfg.MinDistinctPrincipals = def.MinDistinctPrincipals
	}
	if cfg.MinSavingsTenths <= 0 {
		cfg.MinSavingsTenths = def.MinSavingsTenths
	}
	if cfg.BaselinePassRateTenths <= 0 {
		cfg.BaselinePassRateTenths = def.BaselinePassRateTenths
	}
	if cfg.MaxPassRateMarginTenths < 0 {
		cfg.MaxPassRateMarginTenths = def.MaxPassRateMarginTenths
	}
	if cfg.MinAuditedHits <= 0 {
		cfg.MinAuditedHits = def.MinAuditedHits
	}
	if cfg.MaxAuditMismatches < 0 {
		cfg.MaxAuditMismatches = def.MaxAuditMismatches
	}
	return cfg
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
