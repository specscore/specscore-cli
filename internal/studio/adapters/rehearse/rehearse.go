// Package rehearse is the rehearse-report ingestion adapter: it reads
// `.specscore/rehearse/latest.json` from the repo and emits `verified-behavior`
// facts — one `verified-by` and one `has-verification-status` pair for every
// scenario–AC combination whose status is `pass` or `fail`.
//
// Feature: cli/rehearse/evidence (REQ: adapter-rehearse, REQ: verification-facts,
// REQ: verified-behavior-class, REQ: observed-at-run-time)
//
// Subjects are emitted repo-relative (`#<verifies-entry>`, e.g.
// `#x#ac:y`); the pipeline prefixes them with the workspace-scoped repo
// slug. Scenarios with status `skipped` or `no-steps`, or with an empty
// `verifies` list, emit no facts. A missing report file is silent; an
// unreadable or unparsable file emits one warning (REQ: partial-tolerance).
package rehearse

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/specscore/specscore-cli/internal/studio/fact"
)

const (
	adapterID = "rehearse"
	// adapterVersion bumps when the emitted fact vocabulary or shapes change.
	adapterVersion = "0.1.0"

	// reportPath is the conventional repo-relative path of the persisted
	// rehearse report (REQ: adapter-rehearse).
	reportPath = ".specscore/rehearse/latest.json"
)

// Test seams — package-level vars wrapping external functions.
// Production code calls these vars; tests replace them via t.Cleanup.
var (
	osReadFileFn    = os.ReadFile
	gitProvenanceFn = defaultGitProvenance
	execGitFn       = execGitOutput
)

// Adapter is the rehearse-report ingestion adapter. The zero value is ready
// to use.
type Adapter struct{}

// New returns the adapter.
func New() Adapter { return Adapter{} }

// ID returns the stable adapter id stamped into every emitted fact.
func (Adapter) ID() string { return adapterID }

// Version returns the adapter version stamped into every emitted fact.
func (Adapter) Version() string { return adapterVersion }

// runReport is the minimal decode shape for the persisted report envelope.
// Field names match the JSON produced by internal/rehearse/runner/provenance.go.
// This package does NOT import the runner package; the JSON file is the contract.
type runReport struct {
	GitSHA            string           `json:"git_sha"`
	GitDirty          bool             `json:"git_dirty"`
	EvidenceClass     string           `json:"evidence_class,omitempty"`
	EvidenceAuthority string           `json:"evidence_authority,omitempty"`
	StartedAt         string           `json:"started_at"`
	Scenarios         []scenarioReport `json:"scenarios"`
}

// scenarioReport is the per-scenario entry in the report.
type scenarioReport struct {
	File              string   `json:"file"`
	Status            string   `json:"status"`
	Verifies          []string `json:"verifies"`
	EvidenceClass     string   `json:"evidence_class,omitempty"`
	EvidenceAuthority string   `json:"evidence_authority,omitempty"`
	// Formal is "model" for a formal model check (Feature:
	// cli/rehearse/formal-evidence). Its evidence is about the formal model,
	// never the implementation, so it yields no verified-behavior facts.
	Formal string `json:"formal,omitempty"`
	// ModelEvidence is a formal model check's record; its presence alone
	// marks the scenario as model evidence.
	ModelEvidence jsonv1.RawMessage `json:"model_evidence,omitempty"`
}

// isModelEvidence reports whether a scenario carries evidence about a formal
// model by any sign: the formal field, a model record, or a class only a
// model check writes into evidence_class. A model_proved or
// proposed_unapproved authority is refused, with a warning, by
// checkEvidenceAuthority.
func (sc scenarioReport) isModelEvidence() bool {
	return sc.Formal == formalModel || len(sc.ModelEvidence) > 0 ||
		sc.EvidenceClass == "model_proved" || sc.EvidenceClass == "proposed_unapproved"
}

// formalModel is the scenarioReport.Formal value of a formal model check.
const formalModel = "model"

// Ingest reads the rehearse report at <repoPath>/.specscore/rehearse/latest.json
// and emits two facts per scenario–AC pair for pass/fail scenarios:
//
//  1. subject `#<verifies-entry>`, predicate `verified-by`, object = scenario file
//  2. subject `#<verifies-entry>`, predicate `has-verification-status`, object = status
//
// A missing report is silently ignored. An unreadable, unparsable, stale, dirty,
// or unapproved report produces a warning and refuses to emit verified-behavior
// facts (REQ: partial-tolerance).
func (Adapter) Ingest(repoPath string) ([]fact.Fact, []fact.Warning) {
	relPath := reportPath
	absPath := filepath.Join(repoPath, filepath.FromSlash(relPath))

	data, err := osReadFileFn(absPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // absence is normal
	}
	if err != nil {
		return nil, []fact.Warning{{Message: fmt.Sprintf("reading %s: %v", relPath, err)}}
	}

	var report runReport
	if err := jsonv2.Unmarshal(data, &report, jsonv1.DefaultOptionsV1()); err != nil {
		return nil, []fact.Warning{{Message: fmt.Sprintf("parsing %s: %v", relPath, err)}}
	}

	if msg := checkReportProvenance(relPath, repoPath, report); msg != "" {
		return nil, []fact.Warning{{Message: msg}}
	}

	var facts []fact.Fact
	var warnings []fact.Warning
	ev := fact.Evidence{Class: fact.VerifiedBehavior, Pointer: relPath}
	for _, sc := range report.Scenarios {
		if sc.Status != "pass" && sc.Status != "fail" {
			continue // skipped / no-steps / inconclusive / not-run → no evidence
		}
		if sc.isModelEvidence() {
			continue // model evidence never sets an implementation verification status
		}
		// checkEvidenceAuthority refuses model_proved however it is marked.
		if msg := checkEvidenceAuthority(sc.EvidenceClass, sc.EvidenceAuthority); msg != "" {
			warnings = append(warnings, fact.Warning{Message: fmt.Sprintf("rejecting scenario %s in %s: %s", sc.File, relPath, msg)})
			continue
		}
		for _, ref := range sc.Verifies {
			subject := "#" + ref
			facts = append(facts,
				fact.Fact{
					Subject:    subject,
					Predicate:  "verified-by",
					Object:     sc.File,
					Evidence:   ev,
					ObservedAt: report.StartedAt,
				},
				fact.Fact{
					Subject:    subject,
					Predicate:  "has-verification-status",
					Object:     sc.Status,
					Evidence:   ev,
					ObservedAt: report.StartedAt,
				},
			)
		}
	}
	return facts, warnings
}

func checkReportProvenance(relPath, repoPath string, report runReport) string {
	if report.GitDirty {
		return fmt.Sprintf("rejecting %s: stale/inconclusive (recorded_from_dirty_worktree)", relPath)
	}
	if report.GitSHA != "" {
		curSHA, curDirty := gitProvenanceFn(repoPath)
		if curSHA == "" {
			return fmt.Sprintf("rejecting %s: inconclusive git provenance (unknown current git state for report sha %s)", relPath, report.GitSHA)
		}
		if curSHA != report.GitSHA {
			return fmt.Sprintf("rejecting %s: stale report (head_advanced: report=%s current=%s)", relPath, report.GitSHA, curSHA)
		}
		if curDirty {
			return fmt.Sprintf("rejecting %s: stale report (worktree_dirty at %s)", relPath, curSHA)
		}
	}
	if msg := checkEvidenceAuthority(report.EvidenceClass, report.EvidenceAuthority); msg != "" {
		return fmt.Sprintf("rejecting %s: %s", relPath, msg)
	}
	return ""
}

func checkEvidenceAuthority(evidenceClass, evidenceAuthority string) string {
	if evidenceClass != "" {
		if !isValidEvidenceClass(evidenceClass) {
			return fmt.Sprintf("invalid evidence_class %q", evidenceClass)
		}
		if evidenceClass == "ai_inferred" {
			return "unapproved ai_inferred evidence cannot emit verified-behavior facts"
		}
	}
	if evidenceAuthority == "discovered_candidate" || evidenceAuthority == "proposed_unapproved" {
		return fmt.Sprintf("unapproved %s evidence cannot emit verified-behavior facts", evidenceAuthority)
	}
	if evidenceAuthority == "model_proved" {
		return "model_proved evidence is about a formal model and cannot emit verified-behavior facts"
	}
	return ""
}

func isValidEvidenceClass(c string) bool {
	switch c {
	case "authoritative_spec", "deterministic_fact", "ai_inferred", "observed_runtime", "verification_evidence":
		return true
	default:
		return false
	}
}

func defaultGitProvenance(dir string) (string, bool) {
	shaOut, err := execGitFn(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", false
	}
	sha := strings.TrimSpace(string(shaOut))
	if sha == "" {
		return "", false
	}
	statusOut, err := execGitFn(dir, "status", "--porcelain")
	if err != nil {
		return "", false
	}
	return sha, len(strings.TrimSpace(string(statusOut))) > 0
}

func execGitOutput(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	return cmd.Output()
}
