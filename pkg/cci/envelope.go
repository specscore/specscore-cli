package cci

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// EnvelopeVersionV01 is the canonical version string for cci/action-envelope/v0.1.
const EnvelopeVersionV01 = "cci/action-envelope/v0.1"

// CanonicalNormalizationJCS is the standard normalization profile name.
const CanonicalNormalizationJCS = "rfc8785-jcs-ascii-int"

// Determinism classes for ActionEnvelope.DeterminismClass (field 10).
const (
	DeterminismPureDeterministic = "pure_deterministic"
	DeterminismBoundedStochastic = "bounded_stochastic"
	DeterminismEnvSensitive      = "env_sensitive"
)

// Visibility scopes for PolicyMetadata.VisibilityScope (field 12).
const (
	VisibilitySession      = "session"
	VisibilityDeveloper    = "developer"
	VisibilityWorktree     = "worktree"
	VisibilityRepository   = "repository"
	VisibilityTeam         = "team"
	VisibilityOrganization = "organization"
	VisibilityPublic       = "public"
)

// Evidence classes for ResultAttestation.EvidenceClass (field 11).
const (
	EvidenceDeterministicallyVerified = "deterministically_verified"
	EvidenceEmpiricallyAttested       = "empirically_attested"
	EvidenceRuntimeObserved           = "runtime_observed"
	EvidenceDiscoveredCandidate       = "discovered_candidate"
	EvidenceProposedUnapproved        = "proposed_unapproved"
	// EvidenceModelProved marks a formal model check that passed the proof
	// policy, with every linked proposition approved, on a clean working tree.
	// It is evidence about the formal model only: it never sets or implies an
	// implementation verification status, and only ArtifactKindFormalModel
	// can derive it.
	EvidenceModelProved = "model_proved"
)

// ArtifactKindFormalModel is the artifact kind of a formal provider's model
// check. It is the only kind that can derive EvidenceModelProved, and it never
// derives an implementation class such as EvidenceDeterministicallyVerified.
const ArtifactKindFormalModel = "formal_model_check"

// EvidenceInputs are the facts the executing runner derives field 11
// (evidence_class) from. The zero value derives no authority: CleanTree false
// means the working tree is dirty or its state is unknown.
type EvidenceInputs struct {
	ArtifactKind     string
	DeterminismClass string
	Outcome          string
	// HumanApproved is the recorded human approval. For a formal model check
	// it is true only when every linked proposition is approved.
	HumanApproved bool
	// CleanTree is true only when the run was on a clean working tree at a
	// known commit. A formal model check is model_proved only on a clean tree.
	CleanTree bool
}

// InputDigest describes one content-addressed input to an action.
type InputDigest struct {
	Role    string `json:"role"`
	URI     string `json:"uri"`
	SHA256  string `json:"sha256"`
	ByteLen int64  `json:"byte_len"`
}

// DependencyPin pins one external repository dependency at an immutable 40-hex commit SHA.
type DependencyPin struct {
	Alias       string `json:"alias"`
	RepoURI     string `json:"repo_uri"`
	CommitSHA40 string `json:"commit_sha40"`
	Digest      string `json:"digest"`
}

// ToolChain identifies the deterministic tool binary/version executing the action.
type ToolChain struct {
	ToolID       string `json:"tool_id"`
	Version      string `json:"version"`
	BinarySHA256 string `json:"binary_sha256"`
}

// EnvironmentFingerprint describes the canonical execution environment with volatile paths stripped.
type EnvironmentFingerprint struct {
	OS              string   `json:"os"`
	Arch            string   `json:"arch"`
	EnvClass        string   `json:"env_class"`
	ContainerDigest string   `json:"container_digest"`
	RuntimeFlags    []string `json:"runtime_flags"`
}

// ModelSpec identifies a model used by bounded-stochastic actions; nil (JSON null) for Category A.
type ModelSpec struct {
	Provider     string `json:"provider"`
	ModelID      string `json:"model_id"`
	Effort       string `json:"effort"`
	Quantization string `json:"quantization"`
}

// ActionEnvelope holds fields 1..10 hashed into ActionDigest.
type ActionEnvelope struct {
	EnvelopeVersion        string                 `json:"envelope_version"`
	ArtifactKind           string                 `json:"artifact_kind"`
	InputDigests           []InputDigest          `json:"input_digests"`
	CanonicalNormalization string                 `json:"canonical_normalization"`
	DependencyClosure      []DependencyPin        `json:"dependency_closure"`
	ToolChain              ToolChain              `json:"tool_chain"`
	EnvironmentFingerprint EnvironmentFingerprint `json:"environment_fingerprint"`
	ModelSpecifier         *ModelSpec             `json:"model_specifier"`
	PromptOrRuleDigest     string                 `json:"prompt_or_rule_digest"`
	DeterminismClass       string                 `json:"determinism_class"`
}

// TTLAndLicensePolicy holds retention and licensing metadata (field 14).
type TTLAndLicensePolicy struct {
	SourceLicense      string `json:"source_license"`
	MaxTTLSeconds      int64  `json:"max_ttl_seconds"`
	TombstoneStreamURI string `json:"tombstone_stream_uri"`
	Redistributable    bool   `json:"redistributable"`
}

// PolicyMetadata holds fields 12..14, excluded from ActionDigest (no Phase D HMAC crypto).
type PolicyMetadata struct {
	VisibilityScope     string              `json:"visibility_scope"`
	TenantKeySaltID     string              `json:"tenant_key_salt_id"`
	TTLAndLicensePolicy TTLAndLicensePolicy `json:"ttl_and_license_policy"`
}

// ProvenanceAttestation holds post-execution provenance metadata (field 15).
type ProvenanceAttestation struct {
	PredicateType string `json:"predicate_type"`
	BuilderID     string `json:"builder_id"`
	Sig           string `json:"sig"`
	IssuedAt      int64  `json:"issued_at"`
}

// ResultAttestation holds the execution output binding, derived field 11, and field 15.
type ResultAttestation struct {
	ActionDigest          string                `json:"action_digest"`
	OutputDigest          string                `json:"output_digest"`
	OutputByteLen         int64                 `json:"output_byte_len"`
	EvidenceClass         string                `json:"evidence_class"`
	ProvenanceAttestation ProvenanceAttestation `json:"provenance_attestation"`
}

// ActionRecord represents the full 15-field cci/action-envelope/v0.1 record.
type ActionRecord struct {
	ActionEnvelope
	EvidenceClass         string                `json:"evidence_class"`
	VisibilityScope       string                `json:"visibility_scope"`
	TenantKeySaltID       string                `json:"tenant_key_salt_id"`
	TTLAndLicensePolicy   TTLAndLicensePolicy   `json:"ttl_and_license_policy"`
	ProvenanceAttestation ProvenanceAttestation `json:"provenance_attestation"`
}

// Validate checks all structural invariants on fields 1..10 of the ActionEnvelope.
func (e ActionEnvelope) Validate() error {
	if e.EnvelopeVersion != EnvelopeVersionV01 {
		return fmt.Errorf("envelope_version must be %q, got %q", EnvelopeVersionV01, e.EnvelopeVersion)
	}
	if strings.TrimSpace(e.ArtifactKind) == "" {
		return fmt.Errorf("artifact_kind must be non-empty")
	}
	if strings.TrimSpace(e.CanonicalNormalization) == "" {
		return fmt.Errorf("canonical_normalization must be non-empty")
	}
	if !isValidDeterminismClass(e.DeterminismClass) {
		return fmt.Errorf("invalid determinism_class %q", e.DeterminismClass)
	}
	if strings.TrimSpace(e.ToolChain.ToolID) == "" || strings.TrimSpace(e.ToolChain.Version) == "" {
		return fmt.Errorf("tool_chain.tool_id and tool_chain.version must be non-empty")
	}
	if strings.TrimSpace(e.EnvironmentFingerprint.OS) == "" || strings.TrimSpace(e.EnvironmentFingerprint.Arch) == "" {
		return fmt.Errorf("environment_fingerprint.os and environment_fingerprint.arch must be non-empty")
	}
	if e.ModelSpecifier != nil {
		if strings.TrimSpace(e.ModelSpecifier.Provider) == "" || strings.TrimSpace(e.ModelSpecifier.ModelID) == "" {
			return fmt.Errorf("model_specifier.provider and model_specifier.model_id must be non-empty when model_specifier is set")
		}
	}
	for i, in := range e.InputDigests {
		if strings.TrimSpace(in.Role) == "" || strings.TrimSpace(in.URI) == "" || strings.TrimSpace(in.SHA256) == "" {
			return fmt.Errorf("input_digests[%d] must have non-empty role, uri, and sha256", i)
		}
		if in.ByteLen < 0 {
			return fmt.Errorf("input_digests[%d].byte_len must be non-negative", i)
		}
	}
	for i, dep := range e.DependencyClosure {
		if strings.TrimSpace(dep.Alias) == "" || strings.TrimSpace(dep.RepoURI) == "" {
			return fmt.Errorf("dependency_closure[%d] must have non-empty alias and repo_uri", i)
		}
		if strings.EqualFold(strings.TrimSpace(dep.CommitSHA40), "HEAD") {
			return fmt.Errorf("dependency_closure[%d].commit_sha40 must not be symbolic HEAD", i)
		}
		if !isLowerHexN(dep.CommitSHA40, 40) {
			return fmt.Errorf("dependency_closure[%d].commit_sha40 must be a 40-char lowercase hex SHA, got %q", i, dep.CommitSHA40)
		}
	}
	return nil
}

// normalized returns a deep-copied envelope with sorted InputDigests,
// DependencyClosure, and RuntimeFlags for deterministic JCS hashing.
func (e ActionEnvelope) normalized() ActionEnvelope {
	out := e

	inputs := make([]InputDigest, len(e.InputDigests))
	copy(inputs, e.InputDigests)
	sort.Slice(inputs, func(i, j int) bool {
		if inputs[i].Role != inputs[j].Role {
			return inputs[i].Role < inputs[j].Role
		}
		if inputs[i].URI != inputs[j].URI {
			return inputs[i].URI < inputs[j].URI
		}
		if inputs[i].SHA256 != inputs[j].SHA256 {
			return inputs[i].SHA256 < inputs[j].SHA256
		}
		return inputs[i].ByteLen < inputs[j].ByteLen
	})
	out.InputDigests = inputs

	deps := make([]DependencyPin, len(e.DependencyClosure))
	copy(deps, e.DependencyClosure)
	sort.Slice(deps, func(i, j int) bool {
		if deps[i].Alias != deps[j].Alias {
			return deps[i].Alias < deps[j].Alias
		}
		if deps[i].RepoURI != deps[j].RepoURI {
			return deps[i].RepoURI < deps[j].RepoURI
		}
		if deps[i].CommitSHA40 != deps[j].CommitSHA40 {
			return deps[i].CommitSHA40 < deps[j].CommitSHA40
		}
		return deps[i].Digest < deps[j].Digest
	})
	out.DependencyClosure = deps

	flags := make([]string, len(e.EnvironmentFingerprint.RuntimeFlags))
	copy(flags, e.EnvironmentFingerprint.RuntimeFlags)
	sort.Strings(flags)
	out.EnvironmentFingerprint.RuntimeFlags = flags

	return out
}

// ActionDigest validates fields 1..10, normalizes order-independent slices,
// canonicalizes via RFC 8785 JCS, and returns the lowercase hex SHA-256 digest.
func (e ActionEnvelope) ActionDigest() (string, error) {
	if err := e.Validate(); err != nil {
		return "", err
	}
	norm := e.normalized()
	canonical, err := Canonicalize(norm)
	if err != nil {
		return "", fmt.Errorf("canonicalizing action envelope: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// CanWrite enforces the cache write guard, failing closed when the worktree is
// dirty, the action is env_sensitive, or the outcome is inconclusive or skipped.
func (e ActionEnvelope) CanWrite(gitDirty bool, outcome string) error {
	if err := e.Validate(); err != nil {
		return err
	}
	if gitDirty {
		return fmt.Errorf("cci write refused: worktree is dirty (git_dirty=true)")
	}
	if e.DeterminismClass == DeterminismEnvSensitive {
		return fmt.Errorf("cci write refused: determinism_class %q cannot be cached", e.DeterminismClass)
	}
	normOutcome := strings.ToLower(strings.TrimSpace(outcome))
	if normOutcome == "" || normOutcome == "inconclusive" || normOutcome == "skipped" {
		return fmt.Errorf("cci write refused: outcome %q is not cacheable", outcome)
	}
	return nil
}

// CanRead verifies output integrity metadata, visibility scope, evidence class,
// and TTL expiration for a cached attestation and policy.
func CanRead(att ResultAttestation, policy PolicyMetadata, nowUnix int64) error {
	if strings.TrimSpace(att.ActionDigest) == "" {
		return fmt.Errorf("cci read refused: empty action_digest")
	}
	if strings.TrimSpace(att.OutputDigest) == "" {
		return fmt.Errorf("cci read refused: empty output_digest")
	}
	if att.OutputByteLen < 0 {
		return fmt.Errorf("cci read refused: negative output_byte_len")
	}
	if !isValidEvidenceClass(att.EvidenceClass) {
		return fmt.Errorf("cci read refused: invalid evidence_class %q", att.EvidenceClass)
	}
	if !isValidVisibilityScope(policy.VisibilityScope) {
		return fmt.Errorf("cci read refused: invalid visibility_scope %q", policy.VisibilityScope)
	}
	if policy.TTLAndLicensePolicy.MaxTTLSeconds > 0 && nowUnix > att.ProvenanceAttestation.IssuedAt+policy.TTLAndLicensePolicy.MaxTTLSeconds {
		return fmt.Errorf("cci read refused: entry expired (issued_at=%d max_ttl=%d now=%d)",
			att.ProvenanceAttestation.IssuedAt, policy.TTLAndLicensePolicy.MaxTTLSeconds, nowUnix)
	}
	return nil
}

// DeriveEvidenceClass deterministically computes field 11 (evidence_class)
// from the runner's own facts; a caller never supplies the class. It keeps
// its original signature for existing callers and delegates to
// DeriveEvidenceClassFromInputs. It carries no tree state, so a formal model
// check derived through it is never model_proved.
func DeriveEvidenceClass(artifactKind, determinismClass, outcome string, humanApproved bool) string {
	return DeriveEvidenceClassFromInputs(EvidenceInputs{
		ArtifactKind:     artifactKind,
		DeterminismClass: determinismClass,
		Outcome:          outcome,
		HumanApproved:    humanApproved,
	})
}

// DeriveEvidenceClassFromInputs is DeriveEvidenceClass over EvidenceInputs.
// A formal model check derives only model_proved or proposed_unapproved;
// every other artifact kind derives from its determinism class as before,
// and never model_proved.
func DeriveEvidenceClassFromInputs(in EvidenceInputs) string {
	normOutcome := strings.ToLower(strings.TrimSpace(in.Outcome))
	passed := normOutcome == "passed" || normOutcome == "pass" || normOutcome == "verified" || normOutcome == "success"
	if in.ArtifactKind == ArtifactKindFormalModel {
		if passed && in.HumanApproved && in.CleanTree && in.DeterminismClass == DeterminismPureDeterministic {
			return EvidenceModelProved
		}
		return EvidenceProposedUnapproved
	}
	if normOutcome == "discovered" || normOutcome == "candidate" {
		return EvidenceDiscoveredCandidate
	}
	if !passed || strings.TrimSpace(in.ArtifactKind) == "" {
		return EvidenceProposedUnapproved
	}
	switch in.DeterminismClass {
	case DeterminismPureDeterministic:
		return EvidenceDeterministicallyVerified
	case DeterminismBoundedStochastic:
		if in.HumanApproved {
			return EvidenceEmpiricallyAttested
		}
		return EvidenceProposedUnapproved
	case DeterminismEnvSensitive:
		if in.HumanApproved {
			return EvidenceRuntimeObserved
		}
		return EvidenceProposedUnapproved
	default:
		return EvidenceProposedUnapproved
	}
}

// ValidateEvidenceClass rejects any caller-supplied evidence_class that does
// not match the value derived by DeriveEvidenceClass. It keeps its original
// signature and delegates to ValidateEvidenceClassFromInputs.
func ValidateEvidenceClass(artifactKind, determinismClass, outcome string, humanApproved bool, claimed string) error {
	return ValidateEvidenceClassFromInputs(EvidenceInputs{
		ArtifactKind:     artifactKind,
		DeterminismClass: determinismClass,
		Outcome:          outcome,
		HumanApproved:    humanApproved,
	}, claimed)
}

// ValidateEvidenceClassFromInputs rejects a claimed evidence_class that does
// not match DeriveEvidenceClassFromInputs.
func ValidateEvidenceClassFromInputs(in EvidenceInputs, claimed string) error {
	want := DeriveEvidenceClassFromInputs(in)
	if claimed != want {
		return fmt.Errorf("evidence_class %q rejected: derived class is %q", claimed, want)
	}
	return nil
}

func isValidDeterminismClass(c string) bool {
	return c == DeterminismPureDeterministic || c == DeterminismBoundedStochastic || c == DeterminismEnvSensitive
}

func isValidVisibilityScope(s string) bool {
	switch s {
	case VisibilitySession, VisibilityDeveloper, VisibilityWorktree, VisibilityRepository, VisibilityTeam, VisibilityOrganization, VisibilityPublic:
		return true
	default:
		return false
	}
}

func isValidEvidenceClass(c string) bool {
	switch c {
	case EvidenceDeterministicallyVerified, EvidenceEmpiricallyAttested, EvidenceRuntimeObserved, EvidenceDiscoveredCandidate, EvidenceProposedUnapproved, EvidenceModelProved:
		return true
	default:
		return false
	}
}

func isLowerHexN(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
