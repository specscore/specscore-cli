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

// Formal staleness statuses.
const (
	FormalCurrent = "current"
	FormalStale   = "stale"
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
// when those are. When they may have changed and the current values are
// unknown (no fresh provider check), it fails closed: a source change counts
// as both a statement and a model change, and a toolchain change as a
// fingerprint change. Requirement text is not among a Rehearse record's
// inputs: it invalidates no dimension Rehearse records.
func DetectChanges(recorded, current FormalInputs) (changes []string, fingerprintChanged bool) {
	sourceChanged := recorded.SourceDigest != current.SourceDigest || recorded.SourceDigest == ""
	toolchainChanged := recorded.ToolchainPin != current.ToolchainPin ||
		recorded.DependencyManifestDigest != current.DependencyManifestDigest
	if toolchainChanged {
		changes = append(changes, ChangeToolchain)
	}
	if sourceChanged || toolchainChanged {
		known := recorded.Fingerprints != nil && current.Fingerprints != nil &&
			recorded.ModelDigests != nil && current.ModelDigests != nil
		statement, model := true, true
		if known {
			statement = !maps.Equal(recorded.Fingerprints, current.Fingerprints)
			model = !maps.Equal(recorded.ModelDigests, current.ModelDigests)
		}
		fingerprintChanged = statement || model
		if sourceChanged {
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
	}
	if recorded.ImplementationDigest != current.ImplementationDigest {
		changes = append(changes, ChangeImplementation)
	}
	return changes, fingerprintChanged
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
	st := FormalStaleness{Dimension: dim, Status: FormalCurrent, Changes: changes}
	if slices.Contains(Invalidated(changes, fpChanged), dim) {
		st.Status = FormalStale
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
// the directory the report was written from (WriteReport's dir). Fresh
// fingerprints and model digests come from the model records in ran, the
// reports of this run, when a model scenario of the same project ran.
func AttachPriorEvidence(excluded []ScenarioReport, prior RunReport, cwd string, ran []ScenarioReport) {
	reportRoot := repoRootForDir(cwd)
	fresh := map[string]FormalInputs{}
	for _, r := range ran {
		if r.ModelEvidence != nil {
			in := r.ModelEvidence.Inputs
			fresh[in.Provider+"\x00"+in.Project] = in
		}
	}
	for i := range excluded {
		key := priorKey(excluded[i].File, reportRoot)
		for _, p := range prior.Scenarios {
			if filepath.ToSlash(p.File) != key {
				continue
			}
			for _, ev := range priorEntries(p) {
				excluded[i].PriorEvidence = append(excluded[i].PriorEvidence, judgePrior(ev, excluded[i].File, fresh))
			}
		}
	}
}

// priorKey is the path under which a persisted report lists file: the
// same rule WriteReport applies (relative to the repository root when
// filepath.Rel can relate them, the path as given otherwise).
func priorKey(file, reportRoot string) string {
	if reportRoot != "" {
		if rel, err := filepath.Rel(reportRoot, file); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(file)
}

// priorEntries returns the formal evidence a prior scenario report holds:
// its model or conformance record, or, for a scenario that run did not run
// either, the evidence it carried forward.
func priorEntries(p ScenarioReport) []PriorEvidence {
	switch {
	case p.ModelEvidence != nil:
		m := p.ModelEvidence
		return []PriorEvidence{{Formal: p.Formal, Case: p.Case, Commit: m.Commit, Result: m.Result, EvidenceClass: m.EvidenceClass, Inputs: m.Inputs}}
	case p.ConformanceEvidence != nil:
		c := p.ConformanceEvidence
		return []PriorEvidence{{Formal: p.Formal, Case: p.Case, Commit: c.Commit, Result: c.Result, EvidenceClass: p.EvidenceAuthority,
			Inputs: c.Inputs, ImplementationPaths: c.Implementation.Paths}}
	default:
		return p.PriorEvidence
	}
}

// judgePrior judges carried-forward evidence against the current tree of the
// repository holding file. fresh holds fingerprints and model digests from
// this run's model checks, by provider and project.
func judgePrior(ev PriorEvidence, file string, fresh map[string]FormalInputs) PriorEvidence {
	recorded := ev.Inputs
	dir := filepath.Dir(file)
	sha, dirty := GitProvenance(dir)
	root := repoRootForDir(dir)
	if root == "" {
		root = dir
	}
	current, _ := inspectFormalProject(recorded.Provider, root, recorded.Project)
	if f, ok := fresh[recorded.Provider+"\x00"+recorded.Project]; ok {
		current.Fingerprints, current.ModelDigests = f.Fingerprints, f.ModelDigests
	}
	if ev.Formal == scenario.FormalConformance {
		current.ImplementationDigest = implementationDigest(root, ev.ImplementationPaths, sha, dirty)
	}
	ev.Staleness = EvaluateFormalStaleness(ev.Formal, recorded, current)
	return ev
}

// LinkConformanceToModels copies into each conformance record the statement
// fingerprints and model digests of a model record of this run for the same
// formal project, when both saw the project in the same state. A conformance
// record then distinguishes a proof-only change (it stays current) from a
// model change (it goes stale); without them it fails closed on any change
// to the formal sources.
func LinkConformanceToModels(reports []ScenarioReport) {
	models := map[string]FormalInputs{}
	for _, r := range reports {
		if r.ModelEvidence != nil {
			in := r.ModelEvidence.Inputs
			models[in.Provider+"\x00"+in.Project] = in
		}
	}
	for _, r := range reports {
		c := r.ConformanceEvidence
		if c == nil {
			continue
		}
		m, ok := models[c.Inputs.Provider+"\x00"+c.Inputs.Project]
		if !ok || m.SourceDigest != c.Inputs.SourceDigest || m.ToolchainPin != c.Inputs.ToolchainPin ||
			m.DependencyManifestDigest != c.Inputs.DependencyManifestDigest {
			continue
		}
		c.Inputs.Fingerprints, c.Inputs.ModelDigests = m.Fingerprints, m.ModelDigests
	}
}
