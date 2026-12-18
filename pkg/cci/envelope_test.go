package cci

import (
	"strings"
	"testing"
)

func sampleEnvelope() ActionEnvelope {
	return ActionEnvelope{
		EnvelopeVersion: EnvelopeVersionV01,
		ArtifactKind:    "A:codegrapher_intel",
		InputDigests: []InputDigest{
			{Role: "source", URI: "pkg/cci/jcs.go", SHA256: strings.Repeat("a", 64), ByteLen: 1200},
			{Role: "config", URI: "specscore.yaml", SHA256: strings.Repeat("b", 64), ByteLen: 200},
		},
		CanonicalNormalization: CanonicalNormalizationJCS,
		DependencyClosure: []DependencyPin{
			{Alias: "core", RepoURI: "github.com/specscore/specscore", CommitSHA40: strings.Repeat("1", 40), Digest: strings.Repeat("c", 64)},
			{Alias: "alpha", RepoURI: "github.com/openflange/spec", CommitSHA40: strings.Repeat("2", 40), Digest: strings.Repeat("d", 64)},
		},
		ToolChain: ToolChain{
			ToolID:       "specscore",
			Version:      "0.63.0",
			BinarySHA256: strings.Repeat("e", 64),
		},
		EnvironmentFingerprint: EnvironmentFingerprint{
			OS:           "linux",
			Arch:         "amd64",
			EnvClass:     "ci",
			RuntimeFlags: []string{"--offline", "--strict"},
		},
		ModelSpecifier:     nil,
		PromptOrRuleDigest: strings.Repeat("f", 64),
		DeterminismClass:   DeterminismPureDeterministic,
	}
}

func TestActionEnvelope_DigestOrderInvarianceAndPolicyIsolation(t *testing.T) {
	e1 := sampleEnvelope()
	d1, err := e1.ActionDigest()
	if err != nil {
		t.Fatalf("e1.ActionDigest error: %v", err)
	}
	if len(d1) != 64 {
		t.Fatalf("digest len = %d, want 64", len(d1))
	}

	// Reorder InputDigests, DependencyClosure, RuntimeFlags — digest must stay identical.
	e2 := sampleEnvelope()
	e2.InputDigests = []InputDigest{e1.InputDigests[1], e1.InputDigests[0]}
	e2.DependencyClosure = []DependencyPin{e1.DependencyClosure[1], e1.DependencyClosure[0]}
	e2.EnvironmentFingerprint.RuntimeFlags = []string{"--strict", "--offline"}

	d2, err := e2.ActionDigest()
	if err != nil {
		t.Fatalf("e2.ActionDigest error: %v", err)
	}
	if d1 != d2 {
		t.Fatalf("digest changed on permutation: %s vs %s", d1, d2)
	}

	// Tie-breaker sorting when Role/URI/SHA or Alias/RepoURI/CommitSHA match.
	e3 := sampleEnvelope()
	e3.InputDigests = []InputDigest{
		{Role: "a", URI: "u", SHA256: "s", ByteLen: 2},
		{Role: "a", URI: "u", SHA256: "s", ByteLen: 1},
		{Role: "a", URI: "u", SHA256: "r", ByteLen: 1},
		{Role: "a", URI: "t", SHA256: "s", ByteLen: 1},
	}
	e3.DependencyClosure = []DependencyPin{
		{Alias: "x", RepoURI: "r", CommitSHA40: strings.Repeat("2", 40), Digest: "b"},
		{Alias: "x", RepoURI: "r", CommitSHA40: strings.Repeat("2", 40), Digest: "a"},
		{Alias: "x", RepoURI: "r", CommitSHA40: strings.Repeat("1", 40), Digest: "a"},
		{Alias: "x", RepoURI: "q", CommitSHA40: strings.Repeat("1", 40), Digest: "a"},
	}
	if _, err := e3.ActionDigest(); err != nil {
		t.Fatalf("tie-break normalization failed: %v", err)
	}

	// Changing ModelSpecifier or ArtifactKind changes digest.
	e4 := sampleEnvelope()
	e4.ModelSpecifier = &ModelSpec{Provider: "google", ModelID: "gemini-2.5-pro"}
	d4, err := e4.ActionDigest()
	if err != nil {
		t.Fatalf("e4.ActionDigest error: %v", err)
	}
	if d4 == d1 {
		t.Fatal("adding ModelSpecifier must change ActionDigest")
	}

	// Invalid UTF-8 in envelope string causes Canonicalize error in ActionDigest.
	eBadUTF8 := sampleEnvelope()
	eBadUTF8.PromptOrRuleDigest = string([]byte{0xff})
	if _, err := eBadUTF8.ActionDigest(); err == nil {
		t.Fatal("expected ActionDigest error on invalid UTF-8")
	}
}

func TestActionEnvelope_ValidateRejections(t *testing.T) {
	mutate := func(fn func(*ActionEnvelope)) ActionEnvelope {
		e := sampleEnvelope()
		fn(&e)
		return e
	}

	cases := []struct {
		name string
		env  ActionEnvelope
	}{
		{"bad-version", mutate(func(e *ActionEnvelope) { e.EnvelopeVersion = "v0.0" })},
		{"empty-artifact-kind", mutate(func(e *ActionEnvelope) { e.ArtifactKind = "" })},
		{"empty-normalization", mutate(func(e *ActionEnvelope) { e.CanonicalNormalization = "" })},
		{"bad-determinism", mutate(func(e *ActionEnvelope) { e.DeterminismClass = "random" })},
		{"empty-toolchain", mutate(func(e *ActionEnvelope) { e.ToolChain.ToolID = "" })},
		{"empty-env", mutate(func(e *ActionEnvelope) { e.EnvironmentFingerprint.OS = "" })},
		{"bad-model-spec", mutate(func(e *ActionEnvelope) { e.ModelSpecifier = &ModelSpec{Provider: "p"} })},
		{"empty-input-role", mutate(func(e *ActionEnvelope) { e.InputDigests[0].Role = "" })},
		{"neg-input-bytelen", mutate(func(e *ActionEnvelope) { e.InputDigests[0].ByteLen = -1 })},
		{"empty-dep-alias", mutate(func(e *ActionEnvelope) { e.DependencyClosure[0].Alias = "" })},
		{"head-dep-sha", mutate(func(e *ActionEnvelope) { e.DependencyClosure[0].CommitSHA40 = "HEAD" })},
		{"short-dep-sha", mutate(func(e *ActionEnvelope) { e.DependencyClosure[0].CommitSHA40 = "abc123" })},
		{"upper-dep-sha", mutate(func(e *ActionEnvelope) { e.DependencyClosure[0].CommitSHA40 = strings.Repeat("A", 40) })},
		{"nonhex-dep-sha", mutate(func(e *ActionEnvelope) { e.DependencyClosure[0].CommitSHA40 = strings.Repeat("z", 40) })},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.env.Validate(); err == nil {
				t.Fatalf("expected Validate error for %s", tc.name)
			}
			if _, err := tc.env.ActionDigest(); err == nil {
				t.Fatalf("expected ActionDigest error for %s", tc.name)
			}
		})
	}
}

func TestGuards_CanWriteAndCanRead(t *testing.T) {
	env := sampleEnvelope()
	if err := env.CanWrite(false, "passed"); err != nil {
		t.Fatalf("CanWrite valid failed: %v", err)
	}
	if err := env.CanWrite(true, "passed"); err == nil {
		t.Fatal("CanWrite must fail when gitDirty=true")
	}
	if err := env.CanWrite(false, "inconclusive"); err == nil {
		t.Fatal("CanWrite must fail for inconclusive")
	}
	if err := env.CanWrite(false, "skipped"); err == nil {
		t.Fatal("CanWrite must fail for skipped")
	}
	envEnv := sampleEnvelope()
	envEnv.DeterminismClass = DeterminismEnvSensitive
	if err := envEnv.CanWrite(false, "passed"); err == nil {
		t.Fatal("CanWrite must fail for env_sensitive")
	}
	badEnv := ActionEnvelope{}
	if err := badEnv.CanWrite(false, "passed"); err == nil {
		t.Fatal("CanWrite must fail for invalid envelope")
	}

	att := ResultAttestation{
		ActionDigest:  strings.Repeat("a", 64),
		OutputDigest:  strings.Repeat("b", 64),
		OutputByteLen: 128,
		EvidenceClass: EvidenceDeterministicallyVerified,
		ProvenanceAttestation: ProvenanceAttestation{
			PredicateType: "https://specscore.org/cci-attestation/v0.1",
			BuilderID:     "specscore-cli",
			IssuedAt:      1000,
		},
	}
	pol := PolicyMetadata{
		VisibilityScope: VisibilityWorktree,
		TTLAndLicensePolicy: TTLAndLicensePolicy{
			MaxTTLSeconds: 60,
		},
	}
	if err := CanRead(att, pol, 1060); err != nil {
		t.Fatalf("CanRead at boundary failed: %v", err)
	}
	if err := CanRead(att, pol, 1061); err == nil {
		t.Fatal("CanRead must fail when expired")
	}
	badAtt := att
	badAtt.ActionDigest = ""
	if err := CanRead(badAtt, pol, 1010); err == nil {
		t.Fatal("CanRead must fail on empty action_digest")
	}
	badAtt = att
	badAtt.OutputDigest = ""
	if err := CanRead(badAtt, pol, 1010); err == nil {
		t.Fatal("CanRead must fail on empty output_digest")
	}
	badAtt = att
	badAtt.OutputByteLen = -1
	if err := CanRead(badAtt, pol, 1010); err == nil {
		t.Fatal("CanRead must fail on negative output_byte_len")
	}
	badAtt = att
	badAtt.EvidenceClass = "forged"
	if err := CanRead(badAtt, pol, 1010); err == nil {
		t.Fatal("CanRead must fail on invalid evidence_class")
	}
	badPol := pol
	badPol.VisibilityScope = "mars"
	if err := CanRead(att, badPol, 1010); err == nil {
		t.Fatal("CanRead must fail on invalid visibility_scope")
	}
}

func TestDeriveAndValidateEvidenceClass(t *testing.T) {
	cases := []struct {
		in   EvidenceInputs
		want string
	}{
		{EvidenceInputs{ArtifactKind: "A:codegraph", DeterminismClass: DeterminismPureDeterministic, Outcome: "passed"}, EvidenceDeterministicallyVerified},
		{EvidenceInputs{ArtifactKind: "F:rehearse", DeterminismClass: DeterminismBoundedStochastic, Outcome: "passed", HumanApproved: true}, EvidenceEmpiricallyAttested},
		{EvidenceInputs{ArtifactKind: "F:rehearse", DeterminismClass: DeterminismBoundedStochastic, Outcome: "passed"}, EvidenceProposedUnapproved},
		{EvidenceInputs{ArtifactKind: "R:runtime", DeterminismClass: DeterminismEnvSensitive, Outcome: "passed", HumanApproved: true}, EvidenceRuntimeObserved},
		{EvidenceInputs{ArtifactKind: "R:runtime", DeterminismClass: DeterminismEnvSensitive, Outcome: "passed"}, EvidenceProposedUnapproved},
		{EvidenceInputs{ArtifactKind: "D:probe", DeterminismClass: DeterminismPureDeterministic, Outcome: "discovered"}, EvidenceDiscoveredCandidate},
		{EvidenceInputs{ArtifactKind: "F:rehearse", DeterminismClass: DeterminismPureDeterministic, Outcome: "failed", HumanApproved: true}, EvidenceProposedUnapproved},
		{EvidenceInputs{ArtifactKind: "F:rehearse", DeterminismClass: "other", Outcome: "passed", HumanApproved: true}, EvidenceProposedUnapproved},
		// An ordinary artifact never derives model_proved, whatever else holds.
		{EvidenceInputs{ArtifactKind: "F:rehearse", DeterminismClass: DeterminismPureDeterministic, Outcome: "pass", HumanApproved: true, CleanTree: true}, EvidenceDeterministicallyVerified},
	}
	for _, c := range cases {
		if got := DeriveEvidenceClassFromInputs(c.in); got != c.want {
			t.Errorf("DeriveEvidenceClass(%+v) = %q, want %q", c.in, got, c.want)
		}
	}

	if err := ValidateEvidenceClassFromInputs(EvidenceInputs{ArtifactKind: "F:rehearse", DeterminismClass: DeterminismBoundedStochastic, Outcome: "passed"}, EvidenceDeterministicallyVerified); err == nil {
		t.Fatal("caller-forged deterministically_verified must be rejected")
	}
	if err := ValidateEvidenceClassFromInputs(EvidenceInputs{ArtifactKind: "A:codegraph", DeterminismClass: DeterminismPureDeterministic, Outcome: "passed"}, EvidenceDeterministicallyVerified); err != nil {
		t.Fatalf("valid derived class rejected: %v", err)
	}
}

// specscore:verifies feature/cli/rehearse/formal-evidence#ac:model-proved-derived-not-supplied — the one derivation seam gives model_proved only to a passing, fully approved formal model check on a clean tree, and never an implementation class
func TestDeriveEvidenceClassFormalModel(t *testing.T) {
	proved := EvidenceInputs{ArtifactKind: ArtifactKindFormalModel, DeterminismClass: DeterminismPureDeterministic, Outcome: "pass", HumanApproved: true, CleanTree: true}
	if got := DeriveEvidenceClassFromInputs(proved); got != EvidenceModelProved {
		t.Fatalf("passing approved clean model check = %q, want model_proved", got)
	}
	unapproved := proved
	unapproved.HumanApproved = false
	dirty := proved
	dirty.CleanTree = false
	failed := proved
	failed.Outcome = "fail"
	inconclusive := proved
	inconclusive.Outcome = "inconclusive"
	stochastic := proved
	stochastic.DeterminismClass = DeterminismBoundedStochastic
	discovered := proved
	discovered.Outcome = "discovered"
	for name, in := range map[string]EvidenceInputs{
		"unapproved": unapproved, "dirty": dirty, "failed": failed,
		"inconclusive": inconclusive, "stochastic": stochastic, "discovered": discovered,
	} {
		if got := DeriveEvidenceClassFromInputs(in); got != EvidenceProposedUnapproved {
			t.Errorf("%s model check = %q, want proposed_unapproved", name, got)
		}
	}
	// A caller claiming model_proved, or an implementation class, for a model
	// check that did not earn it is rejected.
	if err := ValidateEvidenceClassFromInputs(dirty, EvidenceModelProved); err == nil {
		t.Error("model_proved claimed for a dirty run must be rejected")
	}
	if err := ValidateEvidenceClassFromInputs(proved, EvidenceDeterministicallyVerified); err == nil {
		t.Error("deterministically_verified claimed for a model check must be rejected")
	}
	if err := ValidateEvidenceClassFromInputs(proved, EvidenceModelProved); err != nil {
		t.Errorf("derived model_proved rejected: %v", err)
	}
}

// TestCanReadKnowsModelProved: a cache entry carrying model_proved is a known
// class for this reader. Rehearse never writes one: formal scenarios bypass
// the cache.
func TestCanReadKnowsModelProved(t *testing.T) {
	att := ResultAttestation{ActionDigest: "a", OutputDigest: "b", EvidenceClass: EvidenceModelProved}
	if err := CanRead(att, PolicyMetadata{VisibilityScope: VisibilityRepository}, 1); err != nil {
		t.Fatalf("CanRead(model_proved) = %v, want nil", err)
	}
}

// The original signatures stay for callers outside the CLI (review finding
// 6) and delegate to the EvidenceInputs forms; without tree state a formal
// model check never derives model_proved through them.
func TestDeriveEvidenceClassOriginalSignatures(t *testing.T) {
	if got := DeriveEvidenceClass("A:codegraph", DeterminismPureDeterministic, "passed", false); got != EvidenceDeterministicallyVerified {
		t.Fatalf("DeriveEvidenceClass = %q", got)
	}
	if got := DeriveEvidenceClass(ArtifactKindFormalModel, DeterminismPureDeterministic, "pass", true); got != EvidenceProposedUnapproved {
		t.Fatalf("formal model check without tree state = %q", got)
	}
	if err := ValidateEvidenceClass("A:codegraph", DeterminismPureDeterministic, "passed", false, EvidenceDeterministicallyVerified); err != nil {
		t.Fatal(err)
	}
	if err := ValidateEvidenceClass(ArtifactKindFormalModel, DeterminismPureDeterministic, "pass", true, EvidenceModelProved); err == nil {
		t.Fatal("model_proved without tree state must be rejected")
	}
}
