package runner

// Feature: cli/rehearse/formal-evidence — invalidation of formal evidence
// (formal-specifications invalidation-rules, rehearse-differential
// evidence-invalidation). Formal records are never judged by the report-level
// commit rule of EvaluateStaleness: an implementation-only commit must not make
// a model proof stale. Each record is judged by its recorded inputs instead,
// column by column as the invalidation table marks them.

import (
	"maps"
	"path/filepath"
	"slices"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// Evidence dimensions: the columns of the invalidation table.
const (
	DimensionModelProof        = "model_proof"
	DimensionStatementApproval = "statement_approval"
	DimensionFidelityReview    = "fidelity_review"
	DimensionConformance       = "conformance"
)

// Input changes: the rows of the invalidation table.
const (
	ChangeProofBody       = "proof_body"
	ChangeStatement       = "proposition_statement"
	ChangeModel           = "model_definitions"
	ChangeRequirementText = "requirement_text"
	ChangeImplementation  = "implementation_code"
	ChangeToolchain       = "toolchain_or_formal_dependency"
)

// Formal staleness statuses. ApprovalReconfirm is a statement approval that
// needs re-confirmation.
const (
	FormalCurrent     = "current"
	FormalStale       = "stale"
	ApprovalReconfirm = "reconfirm"
)

// Statement approval reasons that are not input changes.
const (
	// ReasonRequirementBaselineMissing: a linked REQ or AC has no approved
	// digest to compare its text with.
	ReasonRequirementBaselineMissing = "requirement_baseline_missing"
	// ReasonDeclarationNotApproved: a declaration of a live check is not
	// approved as it stands.
	ReasonDeclarationNotApproved = "declaration_not_approved"
)

// dimensionOrder is the table's column order, used for stable output.
var dimensionOrder = []string{DimensionModelProof, DimensionStatementApproval, DimensionFidelityReview, DimensionConformance}

// invalidationTable is formal-specifications invalidation-rules: the
// dimensions each change makes stale ("re-check", "invalid", "re-review" and
// "re-confirm" all mean stale until redone). Anything not listed stays valid.
// The toolchain row's conditional statement re-confirmation is applied by
// Invalidated.
var invalidationTable = map[string][]string{
	ChangeProofBody:       {DimensionModelProof},
	ChangeStatement:       {DimensionModelProof, DimensionStatementApproval, DimensionFidelityReview},
	ChangeModel:           {DimensionModelProof, DimensionStatementApproval, DimensionFidelityReview, DimensionConformance},
	ChangeRequirementText: {DimensionStatementApproval, DimensionFidelityReview},
	ChangeImplementation:  {DimensionConformance},
	ChangeToolchain:       {DimensionModelProof, DimensionConformance},
}

// Invalidated returns, in column order, the dimensions the changes make
// stale. fingerprintChanged applies the toolchain row's "re-confirm if the
// fingerprint changed" to statement approval.
func Invalidated(changes []string, fingerprintChanged bool) []string {
	stale := map[string]bool{}
	for _, c := range changes {
		for _, d := range invalidationTable[c] {
			stale[d] = true
		}
		if c == ChangeToolchain && fingerprintChanged {
			stale[DimensionStatementApproval] = true
		}
	}
	var out []string
	for _, d := range dimensionOrder {
		if stale[d] {
			out = append(out, d)
		}
	}
	return out
}

// DetectChanges compares a record's inputs with the current ones and names
// the table rows that changed. Fingerprints and model digests are a function
// of the sources, the toolchain and the dependencies, so they are unchanged
// when those are, unless both sides report them and they differ. An input
// that is unknown on either side counts as changed. When fingerprints may have
// changed and are not known on both sides (no fresh provider check), it fails
// closed: a source change counts as both a statement and a model change, and
// a toolchain change as a fingerprint change. A record's fingerprints are
// compared declaration by declaration: one missing on the current side is
// unknown. Requirement text is not compared here: EvaluateFormalStaleness
// compares a model record's requirement digests (formal_requirements.go).
func DetectChanges(recorded, current FormalInputs) (changes []string, fingerprintChanged bool) {
	sourceChanged := recorded.SourceDigest != current.SourceDigest || recorded.SourceDigest == ""
	toolchainChanged := recorded.ToolchainPin != current.ToolchainPin || recorded.ToolchainPin == "" ||
		recorded.DependencyManifestDigest != current.DependencyManifestDigest || recorded.DependencyManifestDigest == ""
	if toolchainChanged {
		changes = append(changes, ChangeToolchain)
	}
	known := len(recorded.Fingerprints) > 0 && len(recorded.ModelDigests) > 0 &&
		len(current.Fingerprints) > 0 && len(current.ModelDigests) > 0
	statement, model := sourceChanged || toolchainChanged, sourceChanged || toolchainChanged
	if known {
		statement = !recordedMatch(recorded.Fingerprints, current.Fingerprints)
		model = !recordedMatch(recorded.ModelDigests, current.ModelDigests)
	}
	fingerprintChanged = statement || model
	if sourceChanged || (!toolchainChanged && fingerprintChanged) {
		if statement {
			changes = append(changes, ChangeStatement)
		}
		if model {
			changes = append(changes, ChangeModel)
		}
		if !statement && !model {
			changes = append(changes, ChangeProofBody)
		}
	}
	if recorded.ImplementationDigest != current.ImplementationDigest {
		changes = append(changes, ChangeImplementation)
	}
	return changes, fingerprintChanged
}

// recordedMatch reports whether every recorded value is present, and equal,
// in current.
func recordedMatch(recorded, current map[string]string) bool {
	for k, v := range recorded {
		if cv, ok := current[k]; !ok || cv != v {
			return false
		}
	}
	return true
}

// FormalStaleness says whether one formal record is still current.
type FormalStaleness struct {
	// Dimension is the one the record carries: model_proof for model
	// evidence, conformance for conformance evidence.
	Dimension string `json:"dimension"`
	// Status is current or stale; never current when an input is unknown.
	Status string `json:"status"`
	// Changes are the detected input changes (invalidation table rows).
	Changes []string `json:"changes,omitempty"`
	// Reason explains a stale status, or a statement approval to re-confirm,
	// that no input change explains: the record was made from a dirty or
	// unknown tree, its project is no longer bound, a linked REQ or AC has no
	// approved baseline (requirement_baseline_missing), or a declaration is
	// not approved (declaration_not_approved, live runs).
	Reason string `json:"reason,omitempty"`
	// StatementApproval (model records only) is current, or reconfirm when
	// a change the table marks for statement approval happened: a statement
	// or model change, a fingerprint change under a toolchain change, or a
	// change to the text of a formalized REQ or AC. The table's fidelity
	// review column has no counterpart: the MVP keeps no fidelity-review
	// record, so there is nothing to mark invalid.
	StatementApproval string `json:"statement_approval,omitempty"`
}

// EvaluateFormalStaleness judges a formal record of kind (scenario.FormalModel
// or scenario.FormalConformance) by its recorded inputs against the current
// ones.
func EvaluateFormalStaleness(kind string, recorded, current FormalInputs) FormalStaleness {
	dim := DimensionModelProof
	if kind == scenario.FormalConformance {
		dim = DimensionConformance
	}
	changes, fpChanged := DetectChanges(recorded, current)
	// Conformance evidence depends on the implementation: an implementation
	// that is unknown on either side is never current.
	if dim == DimensionConformance && !slices.Contains(changes, ChangeImplementation) &&
		(recorded.ImplementationDigest == "" || current.ImplementationDigest == "") {
		changes = append(changes, ChangeImplementation)
	}
	baselineMissing := false
	if dim == DimensionModelProof {
		var changed bool
		changed, baselineMissing = requirementTextStatus(recorded.RequirementDigests, current.RequirementDigests)
		if changed {
			changes = append(changes, ChangeRequirementText)
		}
	}
	st := FormalStaleness{Dimension: dim, Status: FormalCurrent, Changes: changes}
	invalidated := Invalidated(changes, fpChanged)
	if slices.Contains(invalidated, dim) {
		st.Status = FormalStale
	}
	if dim == DimensionModelProof {
		st.StatementApproval = FormalCurrent
		if slices.Contains(invalidated, DimensionStatementApproval) || baselineMissing {
			st.StatementApproval = ApprovalReconfirm
		}
		if baselineMissing {
			st.Reason = ReasonRequirementBaselineMissing
		}
	}
	return st
}

// PriorEvidence is formal evidence a previous report recorded for a scenario
// this run did not run, with whether it is still current.
type PriorEvidence struct {
	Formal        string          `json:"formal"`
	Case          string          `json:"case,omitempty"`
	Commit        string          `json:"commit"`
	Result        string          `json:"result"`
	EvidenceClass string          `json:"evidence_class,omitempty"`
	Staleness     FormalStaleness `json:"staleness"`
	// Inputs and ImplementationPaths are carried forward from the record,
	// so a report written by an excluded run can be judged again by the next
	// one.
	Inputs              FormalInputs `json:"inputs"`
	ImplementationPaths []string     `json:"implementation_paths,omitempty"`
	// GitDirty is true when the record was made from a dirty tree; such
	// evidence is never shown as current.
	GitDirty bool `json:"git_dirty,omitempty"`
}

// ReadReport reads a persisted run report (--report-out). ok is false when
// the file is missing or is not a report.
func ReadReport(path string) (RunReport, bool) {
	var rep RunReport
	data, err := osReadFileFn(path)
	if err != nil {
		return rep, false
	}
	if err := cciJSONUnmarshalFn(data, &rep); err != nil {
		return rep, false
	}
	return rep, true
}

// AttachPriorEvidence adds to each not-run report the formal evidence prior
// recorded for the same scenario file, judged against the current tree. cwd is
// the directory this run was started from, which is also where the report
// was written from (WriteReport's dir): a scenario matches a prior entry when
// both name the same file, whether given relative to cwd, relative to the
// repository root or absolute. ran are the reports of this run; a model check
// among them that saw the same project state supplies fresh fingerprints and
// model digests.
func AttachPriorEvidence(excluded []ScenarioReport, prior RunReport, cwd string, ran []ScenarioReport) {
	reportRoot := repoRootForDir(cwd)
	var fresh []FormalInputs
	for _, r := range ran {
		if suppliesFingerprints(r.ModelEvidence) {
			fresh = append(fresh, r.ModelEvidence.Inputs)
		}
	}
	for i := range excluded {
		file := absUnder(cwd, excluded[i].File)
		for _, p := range prior.Scenarios {
			if !samePriorFile(file, p.File, cwd, reportRoot) {
				continue
			}
			for _, ev := range priorEntries(p) {
				excluded[i].PriorEvidence = append(excluded[i].PriorEvidence, judgePrior(ev, file, fresh))
			}
		}
	}
}

// absUnder returns p made absolute against dir.
func absUnder(dir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(dir, p)
}

// samePriorFile reports whether the prior report's path names file. A
// persisted path is repo-root-relative, relative to the directory the report
// was written from, or absolute (WriteReport keeps a path it cannot relate).
func samePriorFile(file, priorFile, cwd, reportRoot string) bool {
	want := canonicalPath(file)
	candidates := []string{absUnder(cwd, priorFile)}
	if reportRoot != "" {
		candidates = append(candidates, absUnder(reportRoot, priorFile))
	}
	for _, c := range candidates {
		if canonicalPath(c) == want {
			return true
		}
	}
	return false
}

// canonicalPath resolves symbolic links (so /var and /private/var match),
// falling back to the cleaned path when the file does not exist.
func canonicalPath(p string) string {
	if resolved, err := evalSymlinksFn(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}

// priorEntries returns the formal evidence a prior scenario report holds:
// its model or conformance record, or, for a scenario that run did not run
// either, the evidence it carried forward.
func priorEntries(p ScenarioReport) []PriorEvidence {
	switch {
	case p.ModelEvidence != nil:
		m := p.ModelEvidence
		return []PriorEvidence{{Formal: p.Formal, Case: p.Case, Commit: m.Commit, Result: m.Result, EvidenceClass: m.EvidenceClass,
			Inputs: m.Inputs, GitDirty: m.GitDirty}}
	case p.ConformanceEvidence != nil:
		c := p.ConformanceEvidence
		return []PriorEvidence{{Formal: p.Formal, Case: p.Case, Commit: c.Commit, Result: c.Result, EvidenceClass: p.EvidenceAuthority,
			Inputs: c.Inputs, ImplementationPaths: c.Implementation.Paths, GitDirty: c.GitDirty}}
	default:
		return p.PriorEvidence
	}
}

// judgePrior judges carried-forward evidence against the current tree of the
// repository holding file (absolute). fresh are the inputs of this run's
// model checks; one of the same provider, project and source state supplies
// current fingerprints and model digests.
func judgePrior(ev PriorEvidence, file string, fresh []FormalInputs) PriorEvidence {
	recorded := ev.Inputs
	dir := filepath.Dir(file)
	sha, dirty := GitProvenance(dir)
	root := repoRootForDir(dir)
	if root == "" {
		root = dir
	}
	current, _ := inspectFormalProject(recorded.Provider, root, recorded.Project)
	baseline := recorded
	for _, f := range fresh {
		if sameProjectState(f, current) {
			current.Fingerprints = mergeMaps(current.Fingerprints, f.Fingerprints)
			current.ModelDigests = mergeMaps(current.ModelDigests, f.ModelDigests)
		}
	}
	if ev.Formal == scenario.FormalConformance {
		current.ImplementationDigest = implementationDigest(root, ev.ImplementationPaths, sha, dirty)
	} else {
		current.RequirementDigests = requirementDigests(root, recorded.Provider, recorded.Project, declarationLinks(recorded.RequirementDigests))
		// The requirement text is judged against what a person approved: the
		// record as committed when it is in the repository (gone or unreadable
		// there is no baseline), else the snapshot the check took of it; never
		// the text an earlier run read (#266).
		source := recorded.ApprovedRequirementDigests
		if recorded.Approvals != "" {
			source = snapshotApproved(readApprovalRecord(root, sha, recorded.Approvals), recorded.Fingerprints, recorded.ModelDigests,
				declarationLinks(recorded.RequirementDigests))
		}
		baseline.RequirementDigests = baselineFor(source, recorded.RequirementDigests)
	}
	ev.Staleness = EvaluateFormalStaleness(ev.Formal, baseline, current)
	if ev.Formal != scenario.FormalConformance {
		applyApprovalVerdict(&ev.Staleness, recorded.UnapprovedDeclarations)
	}
	switch {
	case ev.GitDirty:
		ev.Staleness.Status, ev.Staleness.Reason = FormalStale, "recorded_from_dirty_worktree"
	case ev.Commit == "":
		ev.Staleness.Status, ev.Staleness.Reason = FormalStale, "recorded_without_commit"
	case ev.Formal != scenario.FormalConformance && !stillBound(root, file, recorded):
		ev.Staleness.Status, ev.Staleness.Reason = FormalStale, "formal_project_not_bound"
	}
	return ev
}

// mergeMaps returns a copy of a with b's entries added.
func mergeMaps(a, b map[string]string) map[string]string {
	out := make(map[string]string, len(a)+len(b))
	maps.Copy(out, a)
	maps.Copy(out, b)
	return out
}

// LinkConformanceToModels copies into each conformance record the statement
// fingerprints and model digests of a model record of this run for the same
// formal project, when both saw the project in the same state. A conformance
// record then distinguishes a proof-only change (it stays current) from a
// model change (it goes stale); without them it fails closed on any change
// to the formal sources.
func LinkConformanceToModels(reports []ScenarioReport) {
	models := map[string][]FormalInputs{}
	for _, r := range reports {
		if suppliesFingerprints(r.ModelEvidence) {
			in := r.ModelEvidence.Inputs
			models[in.Provider+"\x00"+in.Project] = append(models[in.Provider+"\x00"+in.Project], in)
		}
	}
	for _, r := range reports {
		c := r.ConformanceEvidence
		if c == nil {
			continue
		}
		for _, m := range models[c.Inputs.Provider+"\x00"+c.Inputs.Project] {
			if sameProjectState(m, c.Inputs) {
				c.Inputs.Fingerprints = mergeMaps(c.Inputs.Fingerprints, m.Fingerprints)
				c.Inputs.ModelDigests = mergeMaps(c.Inputs.ModelDigests, m.ModelDigests)
			}
		}
	}
}

// suppliesFingerprints reports whether a model record of this run may supply
// current fingerprints and model digests: only a model_proved check (its
// steps passed, its output validated, every declaration approved) whose
// project was inspected without error.
func suppliesFingerprints(m *ModelEvidence) bool {
	return m != nil && m.EvidenceClass == cci.EvidenceModelProved && m.Detail == "" && len(m.Inputs.Fingerprints) > 0
}

// sameProjectState reports whether two input records saw the same formal
// project in the same state.
func sameProjectState(a, b FormalInputs) bool {
	return a.Provider == b.Provider && a.Project == b.Project && a.SourceDigest != "" &&
		a.SourceDigest == b.SourceDigest && a.ToolchainPin == b.ToolchainPin &&
		a.DependencyManifestDigest == b.DependencyManifestDigest
}
