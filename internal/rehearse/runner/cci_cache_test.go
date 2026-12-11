package runner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/pkg/cci"
)

func TestResolveCCIPaths_Precedence(t *testing.T) {
	t.Setenv("WB_CCI_DIR", "")
	t.Setenv("CODEGRAPH_CCI_DIR", "")
	t.Setenv("WB_CCI_LEDGER", "")
	t.Setenv("WB_CCI_PRINCIPAL", "")
	t.Setenv("HOME", t.TempDir())

	// Explicit --cci-dir sets store and derives ledger inside it.
	storeDir, ledgerPath, principal, err := ResolveCCIPaths(CCIConfig{
		Enabled:   true,
		Dir:       "/tmp/cci-explicit",
		Principal: "agent:test",
	}, t.TempDir())
	if err != nil {
		t.Fatalf("ResolveCCIPaths: %v", err)
	}
	if storeDir != "/tmp/cci-explicit" || ledgerPath != filepath.Join("/tmp/cci-explicit", "ledger.jsonl") || principal != "agent:test" {
		t.Fatalf("got (%q, %q, %q)", storeDir, ledgerPath, principal)
	}

	// Explicit --cci-ledger and WB_CCI_LEDGER override.
	_, ledger2, _, err := ResolveCCIPaths(CCIConfig{Dir: "/tmp/a", LedgerPath: "/tmp/custom.jsonl"}, t.TempDir())
	if err != nil || ledger2 != "/tmp/custom.jsonl" {
		t.Fatalf("explicit ledger got (%q, %v)", ledger2, err)
	}

	t.Setenv("WB_CCI_LEDGER", "/tmp/env-ledger.jsonl")
	_, ledger3, _, err := ResolveCCIPaths(CCIConfig{Dir: "/tmp/a"}, t.TempDir())
	if err != nil || ledger3 != "/tmp/env-ledger.jsonl" {
		t.Fatalf("WB_CCI_LEDGER got (%q, %v)", ledger3, err)
	}
	t.Setenv("WB_CCI_LEDGER", "")

	// Default store + default ledger path + git email principal fallback.
	restore := ExecCommandFn
	ExecCommandFn = func(dir, name string, args ...string) ([]byte, error) {
		if args[0] == "config" && args[1] == "user.email" {
			return []byte("dev@example.com\n"), nil
		}
		return nil, errors.New("not git")
	}
	t.Cleanup(func() { ExecCommandFn = restore })
	t.Setenv("AGENT_RUNTIME", "")
	t.Setenv("WB_AGENT_RUNTIME", "")
	t.Setenv("GITHUB_WORKFLOW", "")
	t.Setenv("CI", "")

	_, defaultLedger, emailPrincipal, err := ResolveCCIPaths(CCIConfig{}, t.TempDir())
	if err != nil || !strings.HasSuffix(defaultLedger, "ledger.jsonl") || !strings.HasPrefix(emailPrincipal, "human:") {
		t.Fatalf("default resolution got ledger=%q principal=%q err=%v", defaultLedger, emailPrincipal, err)
	}

	// Error propagation from DefaultStoreDir and DefaultLedgerPath seams.
	swap(t, &cciDefaultStoreDirFn, func(string) (string, error) { return "", errors.New("store err") })
	if _, _, _, err := ResolveCCIPaths(CCIConfig{}, t.TempDir()); err == nil {
		t.Fatal("expected store dir error")
	}
	swap(t, &cciDefaultStoreDirFn, func(string) (string, error) { return "/tmp/s", nil })
	swap(t, &cciDefaultLedgerFn, func(string) (string, error) { return "", errors.New("ledger err") })
	if _, _, _, err := ResolveCCIPaths(CCIConfig{}, t.TempDir()); err == nil {
		t.Fatal("expected ledger path error")
	}
}

func TestBuildScenarioEnvelope_IncludesChecksAndFlags(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "c.check.md"), "# Check: c\n\n```bash\ntrue\n```\n")
	scen := filepath.Join(dir, "s.md")
	writeFile(t, scen, "**Verifies:** x#ac:1\n**Use:** [c](./c.check.md)\n\n```bash\ntrue\n```\n")

	t.Setenv("SPECSCORE", "/usr/local/bin/specscore")
	env, err := BuildScenarioEnvelope(scen, bashRegistry(), strings.Repeat("a", 40), "", "", "")
	if err != nil {
		t.Fatalf("BuildScenarioEnvelope: %v", err)
	}
	if len(env.InputDigests) != 3 {
		t.Fatalf("expected 3 input digests (scenario, git_commit, check), got %+v", env.InputDigests)
	}
	if env.ToolChain.Version != "dev" || env.EnvironmentFingerprint.EnvClass != "local" {
		t.Fatalf("unexpected defaults: tool=%+v env=%+v", env.ToolChain, env.EnvironmentFingerprint)
	}
	if _, err := env.ActionDigest(); err != nil {
		t.Fatalf("ActionDigest: %v", err)
	}
}

func TestRunWithCCI_HitMissAndDirtyWriteGuard(t *testing.T) {
	t.Setenv("WB_CCI_DIR", "")
	t.Setenv("WB_CCI_LEDGER", "")
	t.Setenv("WB_CCI_PRINCIPAL", "agent:rehearse-test")

	dir := t.TempDir()
	cciDir := filepath.Join(dir, "cci")
	ledgerPath := filepath.Join(cciDir, "ledger.jsonl")
	counterFile := filepath.Join(dir, "executions.txt")
	scen := filepath.Join(dir, "s.md")
	writeFile(t, scen, "**Verifies:** x#ac:one\n\n```bash\necho run >> "+counterFile+"\n```\n")

	stubExecCommand(t, strings.Repeat("b", 40), false)
	swap(t, &NowFn, func() time.Time { return time.Unix(1700000100, 0) })

	cfg := CCIConfig{
		Enabled:       true,
		Dir:           cciDir,
		LedgerPath:    ledgerPath,
		Principal:     "agent:rehearse-test",
		RunnerVersion: "v1.0.0",
	}

	// Disabled bypasses CCI completely.
	disabledCfg := cfg
	disabledCfg.Enabled = false
	rDis, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, disabledCfg)
	if err != nil || len(rDis) != 1 || rDis[0].CacheHit {
		t.Fatalf("disabled run got (%+v, %v)", rDis, err)
	}

	// First clean enabled run -> miss, executes scenario, writes store + miss ledger.
	r1, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, cfg)
	if err != nil || len(r1) != 1 || r1[0].Status != StatusPass || r1[0].CacheHit {
		t.Fatalf("first clean run got (%+v, %v)", r1, err)
	}

	// Second clean enabled run -> hit, skips execution, sets CacheHit=true, appends hit ledger.
	r2, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, cfg)
	if err != nil || len(r2) != 1 || r2[0].Status != StatusPass || !r2[0].CacheHit {
		t.Fatalf("second clean run should be cache hit, got (%+v, %v)", r2, err)
	}

	execBytes, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(execBytes), "run"); count != 2 {
		t.Fatalf("expected 2 executions (1 disabled + 1 miss, 0 on hit), got %d", count)
	}

	entries, err := cci.ReadLedger(ledgerPath)
	if err != nil || len(entries) != 2 {
		t.Fatalf("ledger entries = (%+v, %v), want 2 entries", entries, err)
	}
	if entries[0].Category != CategoryRehearseVerify || entries[0].Outcome != "miss" ||
		entries[1].Outcome != "hit" || !entries[1].Audited || entries[1].SavedCostMicros <= 0 {
		t.Fatalf("unexpected ledger entries: %+v", entries)
	}

	// Dirty worktree guard: NEVER writes to CCI store and never reuses cache.
	dirtyCCIDir := filepath.Join(dir, "dirty-cci")
	dirtyLedger := filepath.Join(dirtyCCIDir, "ledger.jsonl")
	dirtyCfg := cfg
	dirtyCfg.Dir = dirtyCCIDir
	dirtyCfg.LedgerPath = dirtyLedger
	stubExecCommand(t, strings.Repeat("b", 40), true)

	rDirty, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, dirtyCfg)
	if err != nil || len(rDirty) != 1 || rDirty[0].CacheHit {
		t.Fatalf("dirty run got (%+v, %v)", rDirty, err)
	}
	if _, err := os.Stat(filepath.Join(dirtyCCIDir, "objects")); !os.IsNotExist(err) {
		t.Fatalf("dirty run must never write to CCI object store")
	}
	if _, err := os.Stat(dirtyLedger); !os.IsNotExist(err) {
		t.Fatalf("dirty run must never write deterministically_verified ledger entries")
	}
}

func TestRunWithCCI_ErrorAndEdgeBranches(t *testing.T) {
	dir := t.TempDir()
	scen := filepath.Join(dir, "s.md")
	writeFile(t, scen, "**Verifies:** x#ac:one\n\n```bash\necho ok\n```\n")
	failScen := filepath.Join(dir, "fail.md")
	writeFile(t, failScen, "**Verifies:** x#ac:fail\n\n```bash\nexit 1\n```\n")

	cfg := CCIConfig{
		Enabled:       true,
		Dir:           filepath.Join(dir, "cci"),
		LedgerPath:    filepath.Join(dir, "cci", "ledger.jsonl"),
		Principal:     "agent:test",
		RunnerVersion: "v1.0.0",
	}

	// ResolveCCIPaths error fails RunWithCCI.
	swap(t, &cciDefaultStoreDirFn, func(string) (string, error) { return "", errors.New("no cache dir") })
	if _, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, cfg); err == nil {
		t.Fatal("expected ResolveCCIPaths error")
	}
	swap(t, &cciDefaultStoreDirFn, cci.DefaultStoreDir)

	stubExecCommand(t, strings.Repeat("c", 40), false)
	swap(t, &NowFn, func() time.Time { return time.Unix(1700000200, 0) })

	// Failing scenario is not cached as deterministically_verified.
	rFail, err := RunWithCCI(bashRegistry(), []string{failScen}, RunOptions{}, cfg)
	if err != nil || rFail[0].Status != StatusFail {
		t.Fatalf("fail scenario got (%+v, %v)", rFail, err)
	}

	// BuildScenarioEnvelope error on missing file falls back to runScenarioFile.
	rMissing, err := RunWithCCI(bashRegistry(), []string{filepath.Join(dir, "missing.md")}, RunOptions{}, cfg)
	if err != nil || rMissing[0].Status != StatusFail {
		t.Fatalf("missing file got (%+v, %v)", rMissing, err)
	}

	// ActionDigest error fallback: empty RunnerVersion & tampered BuildScenarioEnvelope?
	// Trigger ActionDigest error via empty OS via helper test below; also test tryCCIHit edge cases.
	store := cci.NewLocalStore(cfg.Dir)
	env, err := BuildScenarioEnvelope(scen, bashRegistry(), strings.Repeat("c", 40), "v1.0.0", "", dir)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := env.ActionDigest()
	if err != nil {
		t.Fatal(err)
	}

	// Invalid EvidenceClass (not deterministically_verified) rejected by tryCCIHit.
	payload := []byte(`[{"file":"s.md","status":"pass","verifies":[],"duration_ms":1,"bag":{},"steps":[]}]`)
	badAtt := cci.ResultAttestation{
		ActionDigest:  digest,
		OutputDigest:  sha256Hex(payload),
		OutputByteLen: int64(len(payload)),
		EvidenceClass: cci.EvidenceProposedUnapproved,
		ProvenanceAttestation: cci.ProvenanceAttestation{
			PredicateType: "p", BuilderID: "b", IssuedAt: 1700000200,
		},
	}
	if err := store.Put(env, badAtt, payload); err != nil {
		t.Fatal(err)
	}
	if _, ok := tryCCIHit(store, digest, scen, 1700000200); ok {
		t.Fatal("expected tryCCIHit to reject proposed_unapproved attestation")
	}

	// CanRead failure (e.g. invalid evidence class in stored attestation).
	badClassAtt := badAtt
	badClassAtt.EvidenceClass = "bogus"
	if err := store.Put(env, badClassAtt, payload); err != nil {
		t.Fatal(err)
	}
	if _, ok := tryCCIHit(store, digest, scen, 1700000200); ok {
		t.Fatal("expected tryCCIHit to reject invalid evidence_class")
	}

	// Corrupt JSON payload rejected by tryCCIHit.
	badPayload := []byte(`not-json`)
	goodAttBadPayload := badAtt
	goodAttBadPayload.EvidenceClass = cci.EvidenceDeterministicallyVerified
	goodAttBadPayload.OutputDigest = sha256Hex(badPayload)
	goodAttBadPayload.OutputByteLen = int64(len(badPayload))
	if err := store.Put(env, goodAttBadPayload, badPayload); err != nil {
		t.Fatal(err)
	}
	if _, ok := tryCCIHit(store, digest, scen, 1700000200); ok {
		t.Fatal("expected tryCCIHit to reject non-JSON payload")
	}

	// Ledger append error on hit.
	goodAtt := badAtt
	goodAtt.EvidenceClass = cci.EvidenceDeterministicallyVerified
	if err := store.Put(env, goodAtt, payload); err != nil {
		t.Fatal(err)
	}
	swap(t, &cciAppendLedgerFn, func(string, cci.LedgerEntry) error { return errors.New("ledger write fail") })
	if _, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, cfg); err == nil || !strings.Contains(err.Error(), "hit") {
		t.Fatalf("expected ledger hit append error, got %v", err)
	}

	// Write path error branches: marshal error, store.Put error, ledger miss error.
	badDigest := strings.Repeat("d", 40)
	stubExecCommand(t, badDigest, false)
	swap(t, &cciJSONMarshalFn, func(any) ([]byte, error) { return nil, errors.New("marshal boom") })
	if _, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, cfg); err == nil || !strings.Contains(err.Error(), "marshaling") {
		t.Fatalf("expected marshal error, got %v", err)
	}
	swap(t, &cciJSONMarshalFn, func(v any) ([]byte, error) {
		return []byte(`[{"file":"s.md","status":"pass","verifies":[],"duration_ms":0,"bag":{},"steps":[]}]`), nil
	})
	if _, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, cfg); err == nil || !strings.Contains(err.Error(), "ledger miss") {
		t.Fatalf("expected ledger miss error, got %v", err)
	}

	// store.Put error when Dir points to an existing regular file.
	fileAsDir := filepath.Join(dir, "not-a-dir")
	writeFile(t, fileAsDir, "blocker")
	badStoreCfg := cfg
	badStoreCfg.Dir = fileAsDir
	if _, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, badStoreCfg); err == nil || !strings.Contains(err.Error(), "writing CCI cache entry") {
		t.Fatalf("expected store.Put error, got %v", err)
	}

	// Cover isCacheableVerifiedRun empty slice, CanWrite error, sumScenarioDurationMS floor,
	// repoRoot fallback with pre-resolved provenance, and ActionDigest fallback.
	if isCacheableVerifiedRun(env, false, nil) {
		t.Error("expected false for empty reports")
	}
	if isCacheableVerifiedRun(env, true, []ScenarioReport{{Status: StatusPass}}) {
		t.Error("expected false when gitDirty=true")
	}
	if got := sumScenarioDurationMS([]ScenarioReport{{DurationMS: 0}}); got != 1 {
		t.Errorf("sumScenarioDurationMS(0) = %d, want 1", got)
	}

	stubExecCommand(t, "", false)
	swap(t, &buildScenarioEnvelopeFn, func(string, blocks.Registry, string, string, string, string) (cci.ActionEnvelope, error) {
		return cci.ActionEnvelope{}, nil // invalid empty envelope triggers ActionDigest error fallback
	})
	rDigestErr, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{
		GitSHA:             strings.Repeat("e", 40),
		GitDirty:           false,
		ProvenanceResolved: true,
	}, cfg)
	if err != nil || len(rDigestErr) != 1 || rDigestErr[0].Status != StatusPass {
		t.Fatalf("ActionDigest fallback got (%+v, %v)", rDigestErr, err)
	}
	_ = cciJSONUnmarshalFn
}

func TestRunWithCCI_SetsRepoRootToGitTopLevel(t *testing.T) {
	root := t.TempDir()
	scen := filepath.Join(root, "spec", "features", "x", "_tests", "s.md")
	writeFile(t, scen, "**Verifies:** x#ac:repo-root\n\n```bash\ntest \"$REHEARSE_REPO_ROOT\" = \""+root+"\"\n```\n")

	origExec := ExecCommandFn
	ExecCommandFn = func(dir, name string, args ...string) ([]byte, error) {
		if name == "git" && len(args) >= 2 && args[0] == "rev-parse" && args[1] == "--show-toplevel" {
			return []byte(root + "\n"), nil
		}
		if name == "git" && len(args) >= 2 && args[0] == "rev-parse" && args[1] == "HEAD" {
			return []byte(strings.Repeat("f", 40) + "\n"), nil
		}
		if name == "git" && len(args) >= 2 && args[0] == "status" {
			return nil, nil
		}
		if name == "git" && len(args) >= 2 && args[0] == "config" {
			return []byte("dev@example.com\n"), nil
		}
		return origExec(dir, name, args...)
	}
	t.Cleanup(func() { ExecCommandFn = origExec })

	cfg := CCIConfig{
		Enabled:       true,
		Dir:           filepath.Join(root, "cci"),
		LedgerPath:    filepath.Join(root, "cci", "ledger.jsonl"),
		Principal:     "human:test",
		RunnerVersion: "v0.65.0",
	}
	reps, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{Strict: true}, cfg)
	if err != nil {
		t.Fatalf("RunWithCCI error: %v", err)
	}
	if len(reps) != 1 || reps[0].Status != StatusPass {
		t.Fatalf("expected REHEARSE_REPO_ROOT=%q to pass under RunWithCCI, got %+v", root, reps)
	}
}

func TestRunWithCCI_AmbientStoreSkipsTestWorktree(t *testing.T) {
	ambientCCI := t.TempDir()
	t.Setenv("WB_CCI_DIR", ambientCCI)
	t.Setenv("WB_CCI_LEDGER", "")
	t.Setenv("WB_CCI_PRINCIPAL", "agent:test")

	root := t.TempDir()
	scen := filepath.Join(root, "s.md")
	writeFile(t, scen, "**Verifies:** x#ac:ambient\n\n```bash\necho ok\n```\n")
	stubExecCommand(t, strings.Repeat("f", 40), false)

	reps, err := RunWithCCI(bashRegistry(), []string{scen}, RunOptions{}, CCIConfig{
		Enabled:       true,
		RunnerVersion: "v0.66.0",
	})
	if err != nil || len(reps) != 1 || reps[0].Status != StatusPass {
		t.Fatalf("RunWithCCI ambient skip got (%+v, %v)", reps, err)
	}
	if _, err := os.Stat(filepath.Join(ambientCCI, "ledger.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("ambient CCI ledger %s must not be created from Go test worktree", filepath.Join(ambientCCI, "ledger.jsonl"))
	}
}
