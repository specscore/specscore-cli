package cci

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultStoreDirAndLedgerPath(t *testing.T) {
	t.Setenv("WB_CCI_DIR", "")
	t.Setenv("CODEGRAPH_CCI_DIR", "")
	t.Setenv("WB_CCI_LEDGER", "")
	t.Setenv("HOME", "/tmp/test-home")

	dir, err := DefaultStoreDir("/custom/cache")
	if err != nil || dir != "/custom/cache" {
		t.Fatalf("flag override: got (%q, %v)", dir, err)
	}

	t.Setenv("CODEGRAPH_CCI_DIR", "/cg/cci")
	dir, err = DefaultStoreDir("")
	if err != nil || dir != "/cg/cci" {
		t.Fatalf("CODEGRAPH_CCI_DIR: got (%q, %v)", dir, err)
	}

	t.Setenv("WB_CCI_DIR", "/wb/cci")
	dir, err = DefaultStoreDir("")
	if err != nil || dir != "/wb/cci" {
		t.Fatalf("WB_CCI_DIR: got (%q, %v)", dir, err)
	}

	t.Setenv("WB_CCI_DIR", "")
	t.Setenv("CODEGRAPH_CCI_DIR", "")
	dir, err = DefaultStoreDir("")
	wantHome := filepath.Join("/tmp/test-home", ".cache", "specscore", "cci")
	if err != nil || dir != wantHome {
		t.Fatalf("home fallback: got (%q, %v), want %q", dir, err, wantHome)
	}

	// Fallback to UserCacheDir when UserHomeDir fails.
	origHome, origCache := userHomeDirFn, userCacheDirFn
	t.Cleanup(func() {
		userHomeDirFn = origHome
		userCacheDirFn = origCache
	})
	userHomeDirFn = func() (string, error) { return "", errors.New("no home") }
	userCacheDirFn = func() (string, error) { return "/var/cache", nil }
	dir, err = DefaultStoreDir("")
	if err != nil || dir != filepath.Join("/var/cache", "specscore", "cci") {
		t.Fatalf("UserCacheDir fallback: got (%q, %v)", dir, err)
	}

	userCacheDirFn = func() (string, error) { return "", errors.New("no cache") }
	if _, err := DefaultStoreDir(""); err == nil {
		t.Fatal("expected error when both UserHomeDir and UserCacheDir fail")
	}
	if _, err := DefaultLedgerPath(""); err == nil {
		t.Fatal("expected DefaultLedgerPath to propagate DefaultStoreDir error")
	}

	userHomeDirFn = origHome
	userCacheDirFn = origCache
	lp, err := DefaultLedgerPath("/flag/ledger.jsonl")
	if err != nil || lp != "/flag/ledger.jsonl" {
		t.Fatalf("flag ledger: got (%q, %v)", lp, err)
	}
	t.Setenv("WB_CCI_LEDGER", "/env/ledger.jsonl")
	lp, err = DefaultLedgerPath("")
	if err != nil || lp != "/env/ledger.jsonl" {
		t.Fatalf("WB_CCI_LEDGER: got (%q, %v)", lp, err)
	}
	t.Setenv("WB_CCI_LEDGER", "")
	lp, err = DefaultLedgerPath("")
	if err != nil || lp != filepath.Join(wantHome, "ledger.jsonl") {
		t.Fatalf("default ledger: got (%q, %v)", lp, err)
	}
}

func TestResolvePrincipalID(t *testing.T) {
	clearEnv := func(t *testing.T) {
		for _, k := range []string{"WB_CCI_PRINCIPAL", "AGENT_RUNTIME", "WB_AGENT_RUNTIME", "GITHUB_WORKFLOW", "CI", "USER", "LOGNAME"} {
			t.Setenv(k, "")
		}
	}

	clearEnv(t)
	if got := ResolvePrincipalID("explicit-user", "a@b.com"); got != "explicit-user" {
		t.Fatalf("got %q", got)
	}
	t.Setenv("WB_CCI_PRINCIPAL", "env-principal")
	if got := ResolvePrincipalID("", "a@b.com"); got != "env-principal" {
		t.Fatalf("got %q", got)
	}

	clearEnv(t)
	t.Setenv("AGENT_RUNTIME", "Antigravity")
	if got := ResolvePrincipalID("", "a@b.com"); got != "agent:antigravity" {
		t.Fatalf("got %q", got)
	}

	clearEnv(t)
	t.Setenv("GITHUB_WORKFLOW", "Go CI")
	if got := ResolvePrincipalID("", "a@b.com"); got != "ci:Go CI" {
		t.Fatalf("got %q", got)
	}

	clearEnv(t)
	t.Setenv("CI", "true")
	if got := ResolvePrincipalID("", "a@b.com"); got != "ci:true" {
		t.Fatalf("got %q", got)
	}

	// Same human across two different worktrees produces identical PrincipalID.
	clearEnv(t)
	p1 := ResolvePrincipalID("", " Alice@Example.com ")
	p2 := ResolvePrincipalID("", "alice@example.com")
	if !strings.HasPrefix(p1, "human:") || len(p1) != len("human:")+12 || p1 != p2 {
		t.Fatalf("human principal mismatch: %q vs %q", p1, p2)
	}

	clearEnv(t)
	t.Setenv("USER", "alex")
	if got := ResolvePrincipalID("", ""); got != "local:alex" {
		t.Fatalf("got %q", got)
	}

	clearEnv(t)
	origUser := currentUserFn
	t.Cleanup(func() { currentUserFn = origUser })
	currentUserFn = func() (*user.User, error) { return &user.User{Username: "curuser"}, nil }
	if got := ResolvePrincipalID("", ""); got != "local:curuser" {
		t.Fatalf("got %q", got)
	}

	currentUserFn = func() (*user.User, error) { return nil, errors.New("no user") }
	if got := ResolvePrincipalID("", ""); got != "local:unknown" {
		t.Fatalf("got %q", got)
	}
}

func TestLocalStore_PutGetAndIntegrityFailure(t *testing.T) {
	root := t.TempDir()
	store := NewLocalStore(root)

	env := sampleEnvelope()
	digest, err := env.ActionDigest()
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"symbols":42}`)
	sum := sha256.Sum256(payload)
	att := ResultAttestation{
		ActionDigest:  digest,
		OutputDigest:  hex.EncodeToString(sum[:]),
		OutputByteLen: int64(len(payload)),
		EvidenceClass: EvidenceDeterministicallyVerified,
		ProvenanceAttestation: ProvenanceAttestation{
			PredicateType: "https://specscore.org/cci-attestation/v0.1",
			BuilderID:     "test",
			IssuedAt:      1700000000,
		},
	}

	if err := store.Put(env, att, payload); err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	objDir, err := store.ObjectDir(digest)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(objDir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("object dir mode = %v, err = %v, want 0700", info.Mode().Perm(), err)
	}
	finfo, err := os.Stat(filepath.Join(objDir, "payload"))
	if err != nil || finfo.Mode().Perm() != 0o600 {
		t.Fatalf("payload file mode = %v, err = %v, want 0600", finfo.Mode().Perm(), err)
	}

	gotEnv, gotAtt, gotPayload, err := store.Get(digest)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if string(gotPayload) != string(payload) || gotAtt.OutputDigest != att.OutputDigest || gotEnv.ArtifactKind != env.ArtifactKind {
		t.Fatalf("Get mismatch: env=%+v att=%+v payload=%q", gotEnv, gotAtt, gotPayload)
	}

	// Tamper with payload -> Get must fail closed.
	if err := os.WriteFile(filepath.Join(objDir, "payload"), []byte(`tampered`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.Get(digest); err == nil || !strings.Contains(err.Error(), "integrity failure") {
		t.Fatalf("tampered payload must fail closed, got %v", err)
	}

	// Corrupt envelope.json -> Get must fail.
	if err := os.WriteFile(filepath.Join(objDir, "envelope.json"), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.Get(digest); err == nil {
		t.Fatal("corrupt envelope.json must fail")
	}

	// Tamper with envelope digest -> Get must fail.
	otherEnv := sampleEnvelope()
	otherEnv.ArtifactKind = "A:other"
	otherBytes, _ := Canonicalize(otherEnv.normalized())
	_ = os.WriteFile(filepath.Join(objDir, "envelope.json"), otherBytes, 0o600)
	if _, _, _, err := store.Get(digest); err == nil || !strings.Contains(err.Error(), "action_digest mismatch") {
		t.Fatalf("mismatched envelope must fail, got %v", err)
	}

	// Corrupt attestation.json -> Get must fail.
	_ = os.WriteFile(filepath.Join(objDir, "attestation.json"), []byte(`{`), 0o600)
	if _, _, _, err := store.Get(digest); err == nil {
		t.Fatal("corrupt attestation.json must fail")
	}

	// Missing files -> Get must fail.
	_ = os.Remove(filepath.Join(objDir, "payload"))
	if _, _, _, err := store.Get(digest); err == nil {
		t.Fatal("missing payload must fail")
	}
	_ = os.Remove(filepath.Join(objDir, "attestation.json"))
	if _, _, _, err := store.Get(digest); err == nil {
		t.Fatal("missing attestation must fail")
	}
	_ = os.Remove(filepath.Join(objDir, "envelope.json"))
	if _, _, _, err := store.Get(digest); err == nil {
		t.Fatal("missing envelope must fail")
	}
	if _, _, _, err := store.Get("bad-digest"); err == nil {
		t.Fatal("invalid digest must fail")
	}
}

func TestLocalStore_PutValidationAndIOErrors(t *testing.T) {
	store := NewLocalStore(t.TempDir())
	env := sampleEnvelope()
	digest, _ := env.ActionDigest()
	payload := []byte("ok")
	sum := sha256.Sum256(payload)
	att := ResultAttestation{
		ActionDigest:  digest,
		OutputDigest:  hex.EncodeToString(sum[:]),
		OutputByteLen: int64(len(payload)),
		EvidenceClass: EvidenceDeterministicallyVerified,
	}

	// Invalid envelope.
	if err := store.Put(ActionEnvelope{}, att, payload); err == nil {
		t.Fatal("invalid envelope must fail")
	}
	// Mismatched action digest.
	badAtt := att
	badAtt.ActionDigest = strings.Repeat("0", 64)
	if err := store.Put(env, badAtt, payload); err == nil {
		t.Fatal("mismatched action digest must fail")
	}
	// Mismatched output digest.
	badAtt = att
	badAtt.OutputDigest = strings.Repeat("0", 64)
	if err := store.Put(env, badAtt, payload); err == nil {
		t.Fatal("mismatched output digest must fail")
	}
	// Mismatched output byte len.
	badAtt = att
	badAtt.OutputByteLen = 999
	if err := store.Put(env, badAtt, payload); err == nil {
		t.Fatal("mismatched output byte len must fail")
	}

	// Invalid UTF-8 in env or att fails canonicalization in Put.
	badUTF8Env := sampleEnvelope()
	badUTF8Env.PromptOrRuleDigest = string([]byte{0xff})
	if err := store.Put(badUTF8Env, att, payload); err == nil {
		t.Fatal("expected Put error for invalid UTF-8 in envelope")
	}
	badUTF8Att := att
	badUTF8Att.EvidenceClass = string([]byte{0xff})
	if err := store.Put(env, badUTF8Att, payload); err == nil {
		t.Fatal("expected Put error for invalid UTF-8 in attestation")
	}

	// Inject writeTempFn and osRenameFn error paths for atomicWriteFile.
	origWriteTemp, origRename := writeTempFn, osRenameFn
	t.Cleanup(func() {
		writeTempFn = origWriteTemp
		osRenameFn = origRename
	})
	// Exercise default writeTempFn chmod/write errors on a closed file.
	closedTmp, err := os.CreateTemp(t.TempDir(), "closed-*")
	if err != nil {
		t.Fatal(err)
	}
	_ = closedTmp.Close()
	if err := origWriteTemp(closedTmp, []byte("x")); err == nil {
		t.Fatal("expected Chmod error on closed file")
	}
	// Exercise write error inside default writeTempFn on read-only fd.
	roPath := filepath.Join(t.TempDir(), "ro")
	_ = os.WriteFile(roPath, []byte("x"), 0o600)
	roFile, _ := os.Open(roPath)
	if err := origWriteTemp(roFile, []byte("x")); err == nil {
		_ = roFile.Close()
		t.Fatal("expected Write error on read-only fd")
	}
	_ = roFile.Close()

	writeTempFn = func(*os.File, []byte) error { return errors.New("write boom") }
	if err := store.Put(env, att, payload); err == nil {
		t.Fatal("expected atomicWriteFile write error")
	}
	writeTempFn = origWriteTemp
	osRenameFn = func(string, string) error { return errors.New("rename boom") }
	if err := store.Put(env, att, payload); err == nil {
		t.Fatal("expected atomicWriteFile rename error")
	}
	osRenameFn = origRename

	// Unwritable store root (file blocking objects dir).
	blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	blockedStore := NewLocalStore(blockingFile)
	if err := blockedStore.Put(env, att, payload); err == nil {
		t.Fatal("expected MkdirAll error when root is a file")
	}
	if err := atomicWriteFile(filepath.Join(blockingFile, "child"), []byte("x")); err == nil {
		t.Fatal("expected CreateTemp error when parent is a file")
	}
}
