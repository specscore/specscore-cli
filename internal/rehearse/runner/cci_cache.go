package runner

import (
	"crypto/sha256"
	"encoding/hex"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// CategoryRehearseVerify is the Category F ledger identifier for Rehearse
// verification caching.
const CategoryRehearseVerify = "F:rehearse_verify"

// CCIConfig configures Category F local/worktree CCI caching for Rehearse.
type CCIConfig struct {
	Enabled       bool
	Dir           string
	LedgerPath    string
	Principal     string
	RunnerVersion string
}

var (
	cciDefaultStoreDirFn    = cci.DefaultStoreDir
	cciDefaultLedgerFn      = cci.DefaultLedgerPath
	cciAppendLedgerFn       = cci.AppendLedger
	buildScenarioEnvelopeFn = BuildScenarioEnvelope
	cciJSONMarshalFn        = func(v any) ([]byte, error) { return jsonv2.Marshal(v, jsonv1.DefaultOptionsV1()) }
	cciJSONUnmarshalFn      = func(data []byte, v any) error { return jsonv2.Unmarshal(data, v, jsonv1.DefaultOptionsV1()) }
)

// ResolveCCIPaths resolves the CCI object store directory, JSONL ledger path,
// and acting PrincipalID following the canonical precedence rules:
//
//	--cci-dir -> WB_CCI_DIR -> CODEGRAPH_CCI_DIR -> ~/.cache/specscore/cci
//	--cci-ledger -> WB_CCI_LEDGER -> <storeDir>/ledger.jsonl
//	--principal -> WB_CCI_PRINCIPAL -> agent/ci/human/local identity
func ResolveCCIPaths(cfg CCIConfig, repoDir string) (storeDir, ledgerPath, principalID string, err error) {
	storeDir, err = cciDefaultStoreDirFn(cfg.Dir)
	if err != nil {
		return "", "", "", err
	}
	switch {
	case strings.TrimSpace(cfg.LedgerPath) != "":
		ledgerPath = strings.TrimSpace(cfg.LedgerPath)
	case strings.TrimSpace(os.Getenv("WB_CCI_LEDGER")) != "":
		ledgerPath = strings.TrimSpace(os.Getenv("WB_CCI_LEDGER"))
	case strings.TrimSpace(cfg.Dir) != "" ||
		strings.TrimSpace(os.Getenv("WB_CCI_DIR")) != "" ||
		strings.TrimSpace(os.Getenv("CODEGRAPH_CCI_DIR")) != "":
		ledgerPath = filepath.Join(storeDir, "ledger.jsonl")
	default:
		ledgerPath, err = cciDefaultLedgerFn("")
		if err != nil {
			return "", "", "", err
		}
	}
	email := gitUserEmail(repoDir)
	principalID = cci.ResolvePrincipalID(cfg.Principal, email)
	return storeDir, ledgerPath, principalID, nil
}

func gitUserEmail(dir string) string {
	out, err := ExecCommandFn(dir, "git", "config", "user.email")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// BuildScenarioEnvelope builds a Category F cci.ActionEnvelope binding the
// scenario file digest, target git SHA, runner version, environment provenance,
// and registered block versions.
func BuildScenarioEnvelope(file string, reg blocks.Registry, gitSHA, runnerVersion, envName, repoRoot string) (cci.ActionEnvelope, error) {
	data, err := osReadFileFn(file)
	if err != nil {
		return cci.ActionEnvelope{}, err
	}

	relURI := normalizeImpactPath(file, repoRoot)
	inputs := []cci.InputDigest{
		{
			Role:    "scenario",
			URI:     relURI,
			SHA256:  sha256Hex(data),
			ByteLen: int64(len(data)),
		},
		{
			Role:    "git_commit",
			URI:     "git://HEAD",
			SHA256:  sha256Hex([]byte(gitSHA)),
			ByteLen: int64(len(gitSHA)),
		},
	}

	if sc, err := scenario.ParseBytes(file, data); err == nil {
		scenarioDir := filepath.Dir(file)
		for _, use := range sc.Uses {
			checkPath := use.Ref
			if !filepath.IsAbs(checkPath) {
				checkPath = filepath.Join(scenarioDir, use.Ref)
			}
			if checkBytes, rErr := osReadFileFn(checkPath); rErr == nil {
				inputs = append(inputs, cci.InputDigest{
					Role:    "reusable_check",
					URI:     use.Ref,
					SHA256:  sha256Hex(checkBytes),
					ByteLen: int64(len(checkBytes)),
				})
			}
		}
	}

	blockKinds := make([]string, 0, len(reg))
	for k := range reg {
		blockKinds = append(blockKinds, k)
	}
	sort.Strings(blockKinds)

	var flags []string
	for _, k := range blockKinds {
		flags = append(flags, "block:"+k+"=v1")
	}
	if sp := strings.TrimSpace(os.Getenv("SPECSCORE")); sp != "" {
		flags = append(flags, "specscore="+sp)
	}

	ver := strings.TrimSpace(runnerVersion)
	if ver == "" {
		ver = "dev"
	}
	envClass := strings.TrimSpace(envName)
	if envClass == "" {
		envClass = "local"
	}

	return cci.ActionEnvelope{
		EnvelopeVersion:        cci.EnvelopeVersionV01,
		ArtifactKind:           "rehearse_scenario",
		InputDigests:           inputs,
		CanonicalNormalization: cci.CanonicalNormalizationJCS,
		ToolChain: cci.ToolChain{
			ToolID:       "specscore-rehearse",
			Version:      ver,
			BinarySHA256: sha256Hex([]byte(strings.Join(flags, ","))),
		},
		EnvironmentFingerprint: cci.EnvironmentFingerprint{
			OS:           runtime.GOOS,
			Arch:         runtime.GOARCH,
			EnvClass:     envClass,
			RuntimeFlags: flags,
		},
		PromptOrRuleDigest: sha256Hex([]byte(EvidenceClassVerificationEvidence + ":" + gitSHA)),
		DeterminismClass:   cci.DeterminismPureDeterministic,
	}, nil
}

// RunWithCCI executes scenarios with Category F CCI caching when cfg.Enabled is
// true. Dirty working trees or missing git provenance bypass cache writes and
// reuse, ensuring unverified or uncommitted state is never cached as verified.
func RunWithCCI(reg blocks.Registry, files []string, opts RunOptions, cfg CCIConfig) ([]ScenarioReport, error) {
	if !cfg.Enabled {
		return runWithOptions(reg, files, opts), nil
	}

	baseDir := opts.Dir
	if baseDir == "" && len(files) > 0 {
		baseDir = filepath.Dir(files[0])
	}
	storeDir, ledgerPath, principalID, err := ResolveCCIPaths(cfg, baseDir)
	if err != nil {
		return nil, err
	}
	store := cci.NewLocalStore(storeDir)
	envName, _ := EnvironmentProvenance()

	reports := make([]ScenarioReport, 0, len(files))
	for _, file := range files {
		fileDir := filepath.Dir(file)
		gitSHA, gitDirty := opts.GitSHA, opts.GitDirty
		if !opts.ProvenanceResolved {
			gitSHA, gitDirty = GitProvenance(fileDir)
		}
		repoRoot := repoRootForDir(fileDir)
		if repoRoot == "" {
			repoRoot = fileDir
		}

		fileOpts := opts
		fileOpts.Dir = repoRoot
		fileOpts.GitSHA = gitSHA
		fileOpts.GitDirty = gitDirty
		fileOpts.ProvenanceResolved = true

		// Dirty worktree or missing git SHA: bypass cache read & write. A
		// formal scenario is never cached: its evidence depends on inputs the
		// action digest does not cover (the formal project, approvals) and,
		// for conformance, on the model checks of the same run.
		if gitDirty || gitSHA == "" || isFormalScenarioFile(file) {
			reports = append(reports, runScenarioFile(reg, file, fileOpts)...)
			continue
		}

		env, envErr := buildScenarioEnvelopeFn(file, reg, gitSHA, cfg.RunnerVersion, envName, repoRoot)
		if envErr != nil {
			reports = append(reports, runScenarioFile(reg, file, fileOpts)...)
			continue
		}
		digest, dErr := env.ActionDigest()
		if dErr != nil {
			reports = append(reports, runScenarioFile(reg, file, fileOpts)...)
			continue
		}

		nowUnix := NowFn().Unix()
		if cached, ok := tryCCIHit(store, digest, file, nowUnix); ok {
			baselineMS := sumScenarioDurationMS(cached)
			entry := cci.LedgerEntry{
				TimestampUnix:       nowUnix,
				PrincipalID:         principalID,
				Worktree:            repoRoot,
				Category:            CategoryRehearseVerify,
				ActionDigest:        digest,
				Outcome:             "hit",
				DurationMS:          0,
				BaselineDurationMS:  baselineMS,
				EstimatedCostMicros: 0,
				SavedCostMicros:     baselineMS*10 + 100,
				TaskPassed:          true,
				Audited:             true,
				AuditMismatch:       false,
			}
			if err := cciAppendLedgerFn(ledgerPath, entry); err != nil {
				return nil, fmt.Errorf("appending CCI ledger hit: %w", err)
			}
			reports = append(reports, cached...)
			continue
		}

		// Cache miss: run scenario and write clean verified evidence.
		fileReports := runScenarioFile(reg, file, fileOpts)
		reports = append(reports, fileReports...)

		if isCacheableVerifiedRun(env, gitDirty, fileReports) {
			if err := writeCCIEntry(store, ledgerPath, env, digest, principalID, repoRoot, fileReports, nowUnix); err != nil {
				return nil, err
			}
		}
	}
	LinkConformanceToModels(reports)
	return reports, nil
}

func tryCCIHit(store *cci.LocalStore, digest, file string, nowUnix int64) ([]ScenarioReport, bool) {
	_, att, payload, err := store.Get(digest)
	if err != nil {
		return nil, false
	}
	policy := cci.PolicyMetadata{
		VisibilityScope: cci.VisibilityRepository,
	}
	if err := cci.CanRead(att, policy, nowUnix); err != nil {
		return nil, false
	}
	if att.EvidenceClass != cci.EvidenceDeterministicallyVerified {
		return nil, false
	}
	var cached []ScenarioReport
	if err := cciJSONUnmarshalFn(payload, &cached); err != nil || len(cached) == 0 {
		return nil, false
	}
	for i := range cached {
		cached[i].CacheHit = true
		cached[i].File = file
	}
	return cached, true
}

func isCacheableVerifiedRun(env cci.ActionEnvelope, gitDirty bool, reports []ScenarioReport) bool {
	if len(reports) == 0 {
		return false
	}
	for _, r := range reports {
		if err := env.CanWrite(gitDirty, r.Status); err != nil {
			return false
		}
		if r.Status != StatusPass || r.EvidenceAuthority != cci.EvidenceDeterministicallyVerified {
			return false
		}
	}
	return true
}

func writeCCIEntry(
	store *cci.LocalStore,
	ledgerPath string,
	env cci.ActionEnvelope,
	digest string,
	principalID string,
	repoRoot string,
	reports []ScenarioReport,
	nowUnix int64,
) error {
	payload, err := cciJSONMarshalFn(reports)
	if err != nil {
		return fmt.Errorf("marshaling CCI scenario payload: %w", err)
	}
	sum := sha256.Sum256(payload)
	att := cci.ResultAttestation{
		ActionDigest:  digest,
		OutputDigest:  hex.EncodeToString(sum[:]),
		OutputByteLen: int64(len(payload)),
		EvidenceClass: cci.EvidenceDeterministicallyVerified,
		ProvenanceAttestation: cci.ProvenanceAttestation{
			PredicateType: "specscore/rehearse/v1",
			BuilderID:     principalID,
			IssuedAt:      nowUnix,
		},
	}
	if err := store.Put(env, att, payload); err != nil {
		return fmt.Errorf("writing CCI cache entry: %w", err)
	}
	durMS := sumScenarioDurationMS(reports)
	entry := cci.LedgerEntry{
		TimestampUnix:       nowUnix,
		PrincipalID:         principalID,
		Worktree:            repoRoot,
		Category:            CategoryRehearseVerify,
		ActionDigest:        digest,
		Outcome:             "miss",
		DurationMS:          durMS,
		BaselineDurationMS:  durMS,
		EstimatedCostMicros: durMS*10 + 100,
		SavedCostMicros:     0,
		TaskPassed:          true,
		Audited:             false,
		AuditMismatch:       false,
	}
	if err := cciAppendLedgerFn(ledgerPath, entry); err != nil {
		return fmt.Errorf("appending CCI ledger miss: %w", err)
	}
	return nil
}

func sumScenarioDurationMS(reports []ScenarioReport) int64 {
	var total int64
	for _, r := range reports {
		if r.DurationMS > 0 {
			total += r.DurationMS
		}
	}
	if total <= 0 {
		return 1
	}
	return total
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
