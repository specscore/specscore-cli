package runner

// Feature: cli/rehearse/evidence (REQ: report-out, REQ: report-provenance)

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// RunReport is the persisted report envelope written by --report-out.
// It carries run provenance alongside the scenario results.
// Feature: cli/rehearse/evidence (REQ: report-provenance)
type RunReport struct {
	RunnerVersion     string           `json:"runner_version"`
	GitSHA            string           `json:"git_sha"`
	GitDirty          bool             `json:"git_dirty"`
	Environment       string           `json:"environment,omitempty"`
	BuildID           string           `json:"build_id,omitempty"`
	EvidenceClass     string           `json:"evidence_class,omitempty"`
	EvidenceAuthority string           `json:"evidence_authority,omitempty"`
	StartedAt         string           `json:"started_at"`
	Scenarios         []ScenarioReport `json:"scenarios"`
}

// Staleness statuses returned by EvaluateStaleness (Effort 007 / IG-4).
const (
	StalenessFresh        = "fresh"
	StalenessStale        = "stale"
	StalenessInconclusive = "inconclusive"
)

// Staleness summarizes whether a persisted Rehearse RunReport still matches the
// current repository revision and working-tree cleanliness.
type Staleness struct {
	Fresh        bool   `json:"fresh"`
	Status       string `json:"status"`
	Reason       string `json:"reason,omitempty"`
	ReportSHA    string `json:"report_sha,omitempty"`
	CurrentSHA   string `json:"current_sha,omitempty"`
	ReportDirty  bool   `json:"report_dirty,omitempty"`
	CurrentDirty bool   `json:"current_dirty,omitempty"`
}

// EnvironmentProvenance reads optional, explicit environment and build
// identifiers from process environment variables without inventing values.
// Unauthenticated GITHUB_RUN_ID fallbacks are explicitly prefixed
// "self_reported:github:" with optional repo and attempt modifiers.
func EnvironmentProvenance() (environment string, buildID string) {
	environment = strings.TrimSpace(os.Getenv("SPECSCORE_REHEARSE_ENV"))
	buildID = strings.TrimSpace(os.Getenv("SPECSCORE_REHEARSE_BUILD_ID"))
	if buildID == "" {
		if runID := strings.TrimSpace(os.Getenv("GITHUB_RUN_ID")); runID != "" {
			repo := strings.TrimSpace(os.Getenv("GITHUB_REPOSITORY"))
			attempt := strings.TrimSpace(os.Getenv("GITHUB_RUN_ATTEMPT"))
			buildID = "self_reported:github:"
			if repo != "" {
				buildID += repo + ":"
			}
			buildID += runID
			if attempt != "" {
				buildID += "." + attempt
			}
		}
	}
	return environment, buildID
}

// EvaluateStaleness deterministically determines whether a Rehearse RunReport
// is fresh, stale, or inconclusive against the current Git HEAD SHA and dirty
// state (Effort 007 / IG-4).
func EvaluateStaleness(report RunReport, currentSHA string, currentDirty bool) Staleness {
	reportSHA := strings.TrimSpace(report.GitSHA)
	headSHA := strings.TrimSpace(currentSHA)
	base := Staleness{
		ReportSHA:    reportSHA,
		CurrentSHA:   headSHA,
		ReportDirty:  report.GitDirty,
		CurrentDirty: currentDirty,
	}
	if reportSHA == "" || headSHA == "" {
		base.Status = StalenessInconclusive
		base.Reason = "missing_git_sha"
		return base
	}
	if report.GitDirty {
		base.Status = StalenessStale
		base.Reason = "recorded_from_dirty_worktree"
		return base
	}
	if reportSHA != headSHA {
		base.Status = StalenessStale
		base.Reason = "head_advanced"
		return base
	}
	if currentDirty {
		base.Status = StalenessStale
		base.Reason = "worktree_dirty"
		return base
	}
	base.Fresh = true
	base.Status = StalenessFresh
	return base
}

// GitProvenance collects HEAD SHA and dirty flag from the working tree at dir.
// Outside a git work tree (or when git is unavailable) it returns empty SHA and
// dirty=false — provenance is honest, never invented.
// Feature: cli/rehearse/evidence (REQ: report-provenance)
func GitProvenance(dir string) (sha string, dirty bool) {
	// HEAD SHA
	shaOut, err := ExecCommandFn(dir, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", false
	}
	sha = strings.TrimSpace(string(shaOut))
	if sha == "" {
		return "", false
	}

	// Dirty flag: "git status --porcelain" is empty when clean.
	statusOut, err := ExecCommandFn(dir, "git", "status", "--porcelain")
	if err != nil {
		// Fail closed: working-tree cleanliness is unknown, so clear SHA to yield
		// StalenessInconclusive (missing_git_sha) rather than falsely claiming clean.
		return "", false
	}
	dirty = len(strings.TrimSpace(string(statusOut))) > 0
	return sha, dirty
}

// repoRootForDir returns the git work tree root for dir, or "" if dir is not
// inside a git work tree.
func repoRootForDir(dir string) string {
	out, err := ExecCommandFn(dir, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// relativeScenarioPaths returns reports with file paths made relative to
// repoRoot. Paths that cannot be made relative are kept as-is.
func relativeScenarioPaths(reports []ScenarioReport, repoRoot string) []ScenarioReport {
	if repoRoot == "" {
		return reports
	}
	out := make([]ScenarioReport, len(reports))
	copy(out, reports)
	for i, r := range out {
		rel, err := filepath.Rel(repoRoot, r.File)
		if err == nil {
			out[i].File = rel
		}
	}
	return out
}

// WriteReport persists the run report envelope to path, creating parent
// directories as needed. The scenarios' file paths are made repo-root-relative
// when dir is inside a git work tree (the stdout report keeps its paths as-is).
//
// Feature: cli/rehearse/evidence (REQ: report-out, REQ: report-provenance)
func WriteReport(path string, runnerVersion string, startedAt time.Time, reports []ScenarioReport, dir string) error {
	sha, dirty := GitProvenance(dir)
	environment, buildID := EnvironmentProvenance()
	repoRoot := repoRootForDir(dir)
	scenarios := relativeScenarioPaths(reports, repoRoot)

	evClass, evAuth := deriveRunEvidence(scenarios, sha, dirty)

	envelope := RunReport{
		RunnerVersion:     runnerVersion,
		GitSHA:            sha,
		GitDirty:          dirty,
		Environment:       environment,
		BuildID:           buildID,
		EvidenceClass:     evClass,
		EvidenceAuthority: evAuth,
		StartedAt:         startedAt.UTC().Format(time.RFC3339),
		Scenarios:         scenarios,
	}

	data, err := jsonMarshalIndentFn(envelope, "", "  ")
	if err != nil {
		return err
	}
	// Append a trailing newline so the file is terminated like standard JSON output.
	data = append(data, '\n')

	if err := osMkdirAllFn(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return osWriteFileFn(path, data, 0o644)
}

func deriveRunEvidence(scenarios []ScenarioReport, sha string, dirty bool) (string, string) {
	if len(scenarios) == 0 || sha == "" || dirty || CountInconclusive(scenarios) > 0 {
		return "", ""
	}
	hasPass := false
	hasFail := false
	for _, s := range scenarios {
		// Model evidence is about a formal model, never the implementation,
		// so it never contributes to the run's implementation evidence.
		if s.Formal == scenario.FormalModel {
			continue
		}
		if s.EvidenceClass == EvidenceClassAIInferred {
			return EvidenceClassAIInferred, ""
		}
		if s.Status == StatusFail {
			hasFail = true
		}
		if s.Status == StatusPass {
			hasPass = true
		}
	}
	if hasFail {
		return EvidenceClassVerificationEvidence, ""
	}
	if hasPass {
		return EvidenceClassVerificationEvidence, cci.EvidenceDeterministicallyVerified
	}
	return "", ""
}

// execCommandOutput runs a command in dir and returns its combined stdout.
// This is the production implementation behind ExecCommandFn.
func execCommandOutput(dir string, name string, args ...string) ([]byte, error) {
	cmd := execNewCommandFn(name, args...)
	cmd.Dir = dir
	return cmd.Output()
}

// NowFn is the test seam for time.Now. The CLI calls this to capture the
// run start time before dispatching to Run, so tests can control started_at.
// Feature: cli/rehearse/evidence (REQ: report-provenance)
var NowFn = func() time.Time { return time.Now() }

// jsonMarshalIndentFn is the test seam for json.MarshalIndent, used to cover
// the encoding-error path in WriteReport.
var jsonMarshalIndentFn = func(v any, prefix, indent string) ([]byte, error) {
	return jsonv2.Marshal(v, jsonv1.DefaultOptionsV1(), jsontext.WithIndentPrefix(prefix), jsontext.WithIndent(indent))
}

// osMkdirAllFn is the test seam for os.MkdirAll.
var osMkdirAllFn = func(path string, perm os.FileMode) error {
	return os.MkdirAll(path, perm)
}

// osWriteFileFn is the test seam for os.WriteFile.
var osWriteFileFn = func(path string, data []byte, perm os.FileMode) error {
	return os.WriteFile(path, data, perm)
}
