package runner

import (
	"fmt"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// Five-class epistemic evidence taxonomy for Rehearse reports and scenarios.
const (
	EvidenceClassAuthoritativeSpec    = "authoritative_spec"
	EvidenceClassDeterministicFact    = "deterministic_fact"
	EvidenceClassAIInferred           = "ai_inferred"
	EvidenceClassObservedRuntime      = "observed_runtime"
	EvidenceClassVerificationEvidence = "verification_evidence"
)

// IsValidEvidenceClass reports whether class is one of the five canonical
// EvidenceClass values.
func IsValidEvidenceClass(class string) bool {
	switch class {
	case EvidenceClassAuthoritativeSpec,
		EvidenceClassDeterministicFact,
		EvidenceClassAIInferred,
		EvidenceClassObservedRuntime,
		EvidenceClassVerificationEvidence:
		return true
	default:
		return false
	}
}

// isUnapprovedOriginStatus reports whether a scenario/artifact status denotes
// an unapproved discovered or proposed candidate.
func isUnapprovedOriginStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "discovered", "proposed", cci.EvidenceDiscoveredCandidate, cci.EvidenceProposedUnapproved:
		return true
	default:
		return false
	}
}

// ValidateEvidenceAuthority rejects attempts to stamp unapproved discovered or
// proposed artifacts (or ai_inferred evidence) as verification_evidence or
// deterministically_verified, and rejects unknown evidence_class tokens.
func ValidateEvidenceAuthority(originStatus, evidenceClass, evidenceAuthority string, humanApproved bool) error {
	// model_proved is derived by Rehearse from a formal provider's check
	// (Feature: cli/rehearse/formal-evidence); no declaration may assign it.
	if evidenceClass == cci.EvidenceModelProved || evidenceAuthority == cci.EvidenceModelProved {
		return fmt.Errorf("authority violation: %s is derived from a formal provider's check, never declared", cci.EvidenceModelProved)
	}
	if evidenceClass != "" && !IsValidEvidenceClass(evidenceClass) {
		return fmt.Errorf("invalid evidence_class %q", evidenceClass)
	}
	if isUnapprovedOriginStatus(originStatus) && !humanApproved {
		if evidenceClass == EvidenceClassVerificationEvidence || evidenceAuthority == cci.EvidenceDeterministicallyVerified {
			return fmt.Errorf(
				"authority violation: unapproved %q artifact cannot be stamped %s/%s without human approval",
				originStatus, EvidenceClassVerificationEvidence, cci.EvidenceDeterministicallyVerified,
			)
		}
	}
	if evidenceClass == EvidenceClassAIInferred && evidenceAuthority == cci.EvidenceDeterministicallyVerified && !humanApproved {
		return fmt.Errorf("authority violation: %s artifact cannot be stamped %s without human approval",
			EvidenceClassAIInferred, cci.EvidenceDeterministicallyVerified)
	}
	if evidenceAuthority == cci.EvidenceDeterministicallyVerified && evidenceClass != "" && evidenceClass != EvidenceClassVerificationEvidence {
		return fmt.Errorf("authority violation: %s requires evidence_class %s, got %s",
			cci.EvidenceDeterministicallyVerified, EvidenceClassVerificationEvidence, evidenceClass)
	}
	return nil
}

// deriveScenarioEvidence validates scenario evidence declarations and returns
// the derived (evidence_class, evidence_authority) pair for the run outcome.
func deriveScenarioEvidence(sc *scenario.Scenario, status string) (string, string, error) {
	if err := ValidateEvidenceAuthority(sc.Status, sc.EvidenceClass, sc.EvidenceAuthority, sc.HumanApproved); err != nil {
		return "", "", err
	}
	if sc.Formal != "" && (sc.EvidenceClass != "" || sc.EvidenceAuthority != "") {
		return "", "", fmt.Errorf("authority violation: a formal scenario's evidence class is derived by Rehearse; remove **Evidence-Class:** and **Authority:**")
	}

	normStatus := strings.ToLower(strings.TrimSpace(sc.Status))
	unapproved := isUnapprovedOriginStatus(sc.Status) && !sc.HumanApproved

	evClass := sc.EvidenceClass
	if evClass == "" {
		switch {
		case unapproved:
			evClass = EvidenceClassAIInferred
		case status == StatusPass || status == StatusFail:
			evClass = EvidenceClassVerificationEvidence
		}
	}

	evAuth := sc.EvidenceAuthority
	if evAuth == "" {
		switch {
		case unapproved && (normStatus == "discovered" || normStatus == cci.EvidenceDiscoveredCandidate):
			evAuth = cci.EvidenceDiscoveredCandidate
		case unapproved:
			evAuth = cci.EvidenceProposedUnapproved
		case status == StatusPass:
			evAuth = cci.EvidenceDeterministicallyVerified
		}
	}

	return evClass, evAuth, nil
}
