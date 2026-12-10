package cci

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

var (
	userHomeDirFn  = os.UserHomeDir
	userCacheDirFn = os.UserCacheDir
	currentUserFn  = user.Current
	osRenameFn     = os.Rename
	writeTempFn    = func(f *os.File, data []byte) error {
		if err := f.Chmod(0o600); err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			return err
		}
		return f.Close()
	}
)

// DefaultStoreDir resolves the CCI cache directory in deterministic precedence:
// --cache-dir -> WB_CCI_DIR -> CODEGRAPH_CCI_DIR -> ~/.cache/specscore/cci (or UserCacheDir fallback).
func DefaultStoreDir(flagDir string) (string, error) {
	if v := strings.TrimSpace(flagDir); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(os.Getenv("WB_CCI_DIR")); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(os.Getenv("CODEGRAPH_CCI_DIR")); v != "" {
		return v, nil
	}
	if home, err := userHomeDirFn(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".cache", "specscore", "cci"), nil
	}
	cacheDir, err := userCacheDirFn()
	if err != nil {
		return "", fmt.Errorf("resolving default CCI store dir: %w", err)
	}
	return filepath.Join(cacheDir, "specscore", "cci"), nil
}

// DefaultLedgerPath resolves the CCI JSONL ledger path in deterministic precedence:
// --cci-ledger -> WB_CCI_LEDGER -> <DefaultStoreDir>/ledger.jsonl.
func DefaultLedgerPath(flagLedger string) (string, error) {
	if v := strings.TrimSpace(flagLedger); v != "" {
		return v, nil
	}
	if v := strings.TrimSpace(os.Getenv("WB_CCI_LEDGER")); v != "" {
		return v, nil
	}
	dir, err := DefaultStoreDir("")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ledger.jsonl"), nil
}

// ResolvePrincipalID resolves a worktree-independent acting principal identity:
// --principal -> WB_CCI_PRINCIPAL -> agent:<runtime> -> ci:<workflow> -> human:<sha256(email)[:12]> -> local:<user>.
func ResolvePrincipalID(flagPrincipal string, gitEmail string) string {
	if v := strings.TrimSpace(flagPrincipal); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("WB_CCI_PRINCIPAL")); v != "" {
		return v
	}
	if rt := firstNonEmptyEnv("AGENT_RUNTIME", "WB_AGENT_RUNTIME"); rt != "" {
		return "agent:" + strings.ToLower(rt)
	}
	if wf := strings.TrimSpace(os.Getenv("GITHUB_WORKFLOW")); wf != "" {
		return "ci:" + wf
	}
	if ci := strings.TrimSpace(os.Getenv("CI")); ci != "" {
		return "ci:" + ci
	}
	if email := strings.ToLower(strings.TrimSpace(gitEmail)); email != "" {
		sum := sha256.Sum256([]byte(email))
		return "human:" + hex.EncodeToString(sum[:])[:12]
	}
	if u := firstNonEmptyEnv("USER", "LOGNAME"); u != "" {
		return "local:" + u
	}
	if cur, err := currentUserFn(); err == nil && cur != nil && strings.TrimSpace(cur.Username) != "" {
		return "local:" + strings.TrimSpace(cur.Username)
	}
	return "local:unknown"
}

func firstNonEmptyEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// LocalStore persists content-addressed CCI envelopes, attestations, and payloads
// under <root>/objects/<actionDigest[:2]>/<actionDigest>/.
type LocalStore struct {
	root string
}

// NewLocalStore creates a LocalStore rooted at dir.
func NewLocalStore(dir string) *LocalStore {
	return &LocalStore{root: dir}
}

// ObjectDir returns the object directory for actionDigest after validating it is
// a 64-character lowercase hex SHA-256 digest.
func (s *LocalStore) ObjectDir(actionDigest string) (string, error) {
	if !isLowerHexN(actionDigest, 64) {
		return "", fmt.Errorf("invalid action_digest %q", actionDigest)
	}
	return filepath.Join(s.root, "objects", actionDigest[:2], actionDigest), nil
}

// Put atomically writes envelope.json, attestation.json, and payload for the
// action after verifying digest and output integrity.
func (s *LocalStore) Put(env ActionEnvelope, att ResultAttestation, payload []byte) error {
	if err := env.Validate(); err != nil {
		return err
	}
	envBytes, err := Canonicalize(env.normalized())
	if err != nil {
		return fmt.Errorf("canonicalizing envelope: %w", err)
	}
	sumEnv := sha256.Sum256(envBytes)
	digest := hex.EncodeToString(sumEnv[:])
	if att.ActionDigest != digest {
		return fmt.Errorf("attestation action_digest %q does not match envelope digest %q", att.ActionDigest, digest)
	}
	sum := sha256.Sum256(payload)
	gotOutDigest := hex.EncodeToString(sum[:])
	if att.OutputDigest != gotOutDigest {
		return fmt.Errorf("attestation output_digest %q does not match payload sha256 %q", att.OutputDigest, gotOutDigest)
	}
	if att.OutputByteLen != int64(len(payload)) {
		return fmt.Errorf("attestation output_byte_len %d does not match payload length %d", att.OutputByteLen, len(payload))
	}

	attBytes, err := Canonicalize(att)
	if err != nil {
		return fmt.Errorf("canonicalizing attestation: %w", err)
	}

	dir := filepath.Join(s.root, "objects", digest[:2], digest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating object dir: %w", err)
	}
	for _, item := range []struct {
		name string
		data []byte
	}{
		{"envelope.json", envBytes},
		{"attestation.json", attBytes},
		{"payload", payload},
	} {
		if err := atomicWriteFile(filepath.Join(dir, item.name), item.data); err != nil {
			return err
		}
	}
	return nil
}

// Get loads and verifies the envelope, attestation, and payload for actionDigest,
// failing closed if the payload SHA-256 or ActionDigest mismatches.
func (s *LocalStore) Get(actionDigest string) (ActionEnvelope, ResultAttestation, []byte, error) {
	dir, err := s.ObjectDir(actionDigest)
	if err != nil {
		return ActionEnvelope{}, ResultAttestation{}, nil, err
	}
	envBytes, err := os.ReadFile(filepath.Join(dir, "envelope.json"))
	if err != nil {
		return ActionEnvelope{}, ResultAttestation{}, nil, err
	}
	attBytes, err := os.ReadFile(filepath.Join(dir, "attestation.json"))
	if err != nil {
		return ActionEnvelope{}, ResultAttestation{}, nil, err
	}
	payload, err := os.ReadFile(filepath.Join(dir, "payload"))
	if err != nil {
		return ActionEnvelope{}, ResultAttestation{}, nil, err
	}

	var env ActionEnvelope
	if err := json.Unmarshal(envBytes, &env); err != nil {
		return ActionEnvelope{}, ResultAttestation{}, nil, fmt.Errorf("corrupt envelope.json: %w", err)
	}
	var att ResultAttestation
	if err := json.Unmarshal(attBytes, &att); err != nil {
		return ActionEnvelope{}, ResultAttestation{}, nil, fmt.Errorf("corrupt attestation.json: %w", err)
	}

	gotActionDigest, err := env.ActionDigest()
	if err != nil || gotActionDigest != actionDigest || att.ActionDigest != actionDigest {
		return ActionEnvelope{}, ResultAttestation{}, nil, fmt.Errorf("cci integrity failure: action_digest mismatch")
	}

	sum := sha256.Sum256(payload)
	gotOutDigest := hex.EncodeToString(sum[:])
	if gotOutDigest != att.OutputDigest || int64(len(payload)) != att.OutputByteLen {
		return ActionEnvelope{}, ResultAttestation{}, nil, fmt.Errorf("cci integrity failure: payload sha256 %q != expected %q", gotOutDigest, att.OutputDigest)
	}

	return env, att, payload, nil
}

func atomicWriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpName := tmp.Name()
	if err := writeTempFn(tmp, data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("writing temp file: %w", err)
	}
	if err := osRenameFn(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("renaming temp file: %w", err)
	}
	return nil
}
