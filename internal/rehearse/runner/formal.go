package runner

// Feature: cli/rehearse/formal-evidence — formal model and conformance
// evidence. A formal scenario (`**Formal:** model|conformance`) runs ordinary
// steps that write a JSON file into the scenario's working directory
// (`**Evidence-Output:**`). For a model scenario that file is a formal
// provider's check output: facts per linked declaration and no evidence class.
// Rehearse validates it, adds provenance, and derives the class itself through
// cci.DeriveEvidenceClass. For a conformance scenario it is the result of a
// differential, property-based or model-based test, recorded as testing.

import (
	"crypto/sha256"
	"encoding/hex"
	jsonv1 "encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/cci"
)

// Provider and conformance results, as the outputs spell them.
const (
	formalResultPass         = "pass"
	formalResultFail         = "fail"
	formalResultInconclusive = "inconclusive"
)

// What each record is about and how reports present it.
const (
	AboutFormalModel    = "formal_model"
	AboutImplementation = "implementation"
	PresentedAsTesting  = "testing"
)

// ModelEvidence is the model evidence record Rehearse derives from a formal
// provider's check output (rehearse-differential model-evidence-record). It is
// about the formal model only: it carries no implementation verification
// status for any REQ or AC.
type ModelEvidence struct {
	About string `json:"about"`
	// EvidenceClass is derived by Rehearse: model_proved only when the check
	// passed, every linked proposition is approved and the tree was clean;
	// proposed_unapproved otherwise.
	EvidenceClass string `json:"evidence_class"`
	// Result is the check's outcome as Rehearse read it: the worst of the
	// provider's result, its per-declaration results, its violations and its
	// inconclusive reasons (pass, fail or inconclusive).
	Result                   string                `json:"result"`
	Detail                   string                `json:"detail,omitempty"`
	Commit                   string                `json:"commit"`
	GitDirty                 bool                  `json:"git_dirty"`
	DependencyManifestDigest string                `json:"dependency_manifest_digest"`
	Inputs                   FormalInputs          `json:"inputs"`
	Declarations             []DeclarationEvidence `json:"declarations"`
	// ProviderOutput is the provider's check output, unchanged.
	ProviderOutput jsonv1.RawMessage `json:"provider_output"`

	// provider holds the decoded output until the class is derived.
	provider providerOutput
}

// DeclarationEvidence is Rehearse's derivation for one linked declaration.
type DeclarationEvidence struct {
	Declaration   string   `json:"declaration"`
	Formalizes    []string `json:"formalizes"`
	Approved      bool     `json:"approved"`
	EvidenceClass string   `json:"evidence_class"`
}

// ConformanceEvidence is the conformance evidence record
// (rehearse-differential conformance-evidence-record): testing of an
// implementation against a formal model on the inputs tried, never proof. The
// scenario keeps the evidence class its run earns; this record never carries
// one, and never model_proved.
type ConformanceEvidence struct {
	About          string               `json:"about"`
	PresentedAs    string               `json:"presented_as"`
	Method         string               `json:"method"`
	Implementation ConformanceSubject   `json:"implementation"`
	ReferenceModel ConformanceReference `json:"reference_model"`
	Generator      string               `json:"generator"`
	Seed           string               `json:"seed"`
	Cases          int64                `json:"cases"`
	Domain         string               `json:"domain"`
	Exclusions     []string             `json:"exclusions"`
	Mismatches     int64                `json:"mismatches"`
	Result         string               `json:"result"`
	Commit         string               `json:"commit"`
	GitDirty       bool                 `json:"git_dirty"`
	Inputs         FormalInputs         `json:"inputs"`
}

// ConformanceSubject is the implementation under test.
type ConformanceSubject struct {
	Name   string   `json:"name"`
	Commit string   `json:"commit"`
	Paths  []string `json:"paths,omitempty"`
}

// ConformanceReference is the formal model the implementation was tested
// against.
type ConformanceReference struct {
	Provider     string   `json:"provider"`
	Project      string   `json:"project"`
	Declarations []string `json:"declarations"`
	Toolchain    string   `json:"toolchain"`
	Commit       string   `json:"commit"`
}

// FormalInputs are the inputs a formal record depends on, recorded when the
// record is made and compared with the current ones to decide whether it is
// stale (rehearse-differential evidence-invalidation).
type FormalInputs struct {
	// Provider and Project locate the formal project (repo-root-relative).
	Provider string `json:"provider"`
	Project  string `json:"project"`
	// SourceDigest covers the formal project's sources, proofs included.
	SourceDigest string `json:"source_digest"`
	// ToolchainPin is the provider's pinned toolchain file, verbatim.
	ToolchainPin string `json:"toolchain_pin"`
	// DependencyManifestDigest covers the provider's dependency manifest.
	DependencyManifestDigest string `json:"dependency_manifest_digest"`
	// Fingerprints and ModelDigests map each linked declaration to its
	// statement fingerprint and model digest, as the provider reported them.
	// Absent when no provider check supplied them.
	Fingerprints map[string]string `json:"fingerprints,omitempty"`
	ModelDigests map[string]string `json:"model_digests,omitempty"`
	// ImplementationDigest (conformance only) covers the implementation's
	// declared paths, or names the commit when none were declared.
	ImplementationDigest string `json:"implementation_digest,omitempty"`
}

// formalProvider describes where a provider keeps the files Rehearse digests.
type formalProvider struct {
	toolchainFile string
	manifestFile  string
	sourceExts    []string
	sourceFiles   []string
}

// formalProviders lists the supported providers. Lean 4 is the only one in
// the MVP (formal-specifications minimal-provider-contract).
var formalProviders = map[string]formalProvider{
	"lean4": {
		toolchainFile: "lean-toolchain",
		manifestFile:  "lake-manifest.json",
		sourceExts:    []string{".lean"},
		sourceFiles:   []string{"lakefile.toml", "lakefile.lean"},
	},
}

// providerOutput is the decoded part of a provider check output that Rehearse
// relies on. Other keys (modules, approvals, kernel_check, statement,
// model_deps, …) are tolerated and kept in the raw output.
type providerOutput struct {
	Provider     string                `json:"provider"`
	Toolchain    string                `json:"toolchain"`
	Project      string                `json:"project"`
	Policy       providerPolicy        `json:"policy"`
	Declarations []providerDeclaration `json:"declarations"`
	Violations   []string              `json:"violations"`
	Inconclusive []string              `json:"inconclusive"`
	Result       string                `json:"result"`
}

type providerPolicy struct {
	ID string `json:"id"`
}

type providerDeclaration struct {
	Declaration         string   `json:"declaration"`
	Formalizes          []string `json:"formalizes"`
	Fingerprint         string   `json:"fingerprint"`
	ApprovedFingerprint *string  `json:"approved_fingerprint"`
	Model               string   `json:"model"`
	ApprovedModel       *string  `json:"approved_model"`
	Violations          []string `json:"violations"`
	Result              string   `json:"result"`
}

// Keys a provider check output and each of its declarations must carry
// (formal-specifications model-evidence-record). A null value is allowed
// where the provider has no value (an unapproved declaration's approved
// values, a proposition without hypotheses' non-vacuity).
var (
	providerRequiredKeys    = []string{"provider", "toolchain", "project", "policy", "declarations", "result"}
	declarationRequiredKeys = []string{
		"declaration", "kind", "formalizes", "fingerprint", "approved_fingerprint", "model",
		"approved_model", "axioms", "placeholders", "nonvacuous", "violations", "result",
	}
)

// formalRun is what a formal scenario's evaluation needs from the run.
type formalRun struct {
	file    string
	workDir string
	opts    RunOptions
}

// provenance returns the commit, dirty flag and repository root for the
// scenario. Unknown provenance (no git) yields an empty commit, so the run is
// never treated as clean.
func (fr formalRun) provenance() (sha string, dirty bool, root string) {
	dir := filepath.Dir(fr.file)
	sha, dirty = fr.opts.GitSHA, fr.opts.GitDirty
	if !fr.opts.ProvenanceResolved {
		sha, dirty = GitProvenance(dir)
	}
	root = repoRootForDir(dir)
	if root == "" {
		root = fr.opts.Dir
	}
	if root == "" {
		root = dir
	}
	return sha, dirty, root
}

// applyFormalEvidence reads a formal scenario's evidence output after its
// steps ran, records it on rep, and returns the scenario status combined with
// the output's result. stepStatus is the raw outcome of the steps; the output
// is read even when a step failed, because a provider exits non-zero on fail
// and on inconclusive. It never upgrades a non-passing status.
func applyFormalEvidence(rep *ScenarioReport, sc *scenario.Scenario, fr formalRun, stepStatus string) string {
	data, err := osReadFileFn(filepath.Join(fr.workDir, sc.EvidenceOutput))
	if err != nil {
		if stepStatus != StatusPass {
			return stepStatus
		}
		rep.Detail = fmt.Sprintf("inconclusive: formal %s scenario wrote no evidence output at %s", sc.Formal, filepath.ToSlash(sc.EvidenceOutput))
		return StatusInconclusive
	}
	sha, dirty, root := fr.provenance()
	if sc.Formal == scenario.FormalModel {
		return applyModelEvidence(rep, data, stepStatus, sha, dirty, root)
	}
	return applyConformanceEvidence(rep, data, stepStatus, sha, dirty, root)
}

// applyModelEvidence validates a provider check output and records the model
// evidence. Output that supplies its own evidence class, or is malformed, is
// rejected: the scenario is inconclusive and nothing is recorded.
func applyModelEvidence(rep *ScenarioReport, data []byte, stepStatus, sha string, dirty bool, root string) string {
	out, err := parseProviderOutput(data)
	if err != nil {
		rep.Detail = "inconclusive: provider output rejected: " + err.Error()
		return StatusInconclusive
	}
	rec := &ModelEvidence{
		About:          AboutFormalModel,
		Result:         out.outcome(),
		Commit:         sha,
		GitDirty:       dirty,
		ProviderOutput: jsonv1.RawMessage(data),
		Declarations:   []DeclarationEvidence{},
		provider:       out,
	}
	inputs, projErr := inspectFormalProject(out.Provider, root, out.Project)
	inputs.Fingerprints = map[string]string{}
	inputs.ModelDigests = map[string]string{}
	for _, d := range out.Declarations {
		inputs.Fingerprints[d.Declaration] = d.Fingerprint
		inputs.ModelDigests[d.Declaration] = d.Model
	}
	rec.Inputs = inputs
	rec.DependencyManifestDigest = inputs.DependencyManifestDigest
	if projErr != nil {
		rec.Result = formalResultInconclusive
		rec.Detail = "formal project: " + projErr.Error()
	}
	switch rec.Result {
	case formalResultFail:
		rep.Detail = "provider check failed: " + out.reasons()
	case formalResultInconclusive:
		rep.Detail = "inconclusive: " + firstNonEmpty(rec.Detail, "provider check inconclusive: "+out.reasons())
	}
	rep.ModelEvidence = rec
	return combineFormalStatus(stepStatus, rec.Result)
}

// finishModelEvidence derives the classes of a model scenario once its final
// status is known (after **Expect:** inversion and strict-mode provenance
// checks). Only a passing scenario whose record passed, with every linked
// declaration approved and passing, on a clean tree, is model_proved; anything
// else is proposed_unapproved. It returns the scenario's class.
func finishModelEvidence(rep *ScenarioReport, status string) string {
	rec := rep.ModelEvidence
	if rec == nil {
		return cci.DeriveEvidenceClass(cci.EvidenceInputs{ArtifactKind: cci.ArtifactKindFormalModel, Outcome: status})
	}
	out := rec.provider
	clean := rec.Commit != "" && !rec.GitDirty
	recordPassed := status == StatusPass && rec.Result == formalResultPass
	allApproved := len(out.Declarations) > 0
	rec.Declarations = rec.Declarations[:0]
	for _, d := range out.Declarations {
		approved := d.approved()
		allApproved = allApproved && approved
		outcome := formalResultFail
		if recordPassed && d.Result == formalResultPass {
			outcome = formalResultPass
		}
		rec.Declarations = append(rec.Declarations, DeclarationEvidence{
			Declaration: d.Declaration,
			Formalizes:  nonNilStrings(d.Formalizes),
			Approved:    approved,
			EvidenceClass: cci.DeriveEvidenceClass(cci.EvidenceInputs{
				ArtifactKind:     cci.ArtifactKindFormalModel,
				DeterminismClass: cci.DeterminismPureDeterministic,
				Outcome:          outcome,
				HumanApproved:    approved,
				CleanTree:        clean,
			}),
		})
	}
	outcome := formalResultFail
	if recordPassed {
		outcome = formalResultPass
	}
	rec.EvidenceClass = cci.DeriveEvidenceClass(cci.EvidenceInputs{
		ArtifactKind:     cci.ArtifactKindFormalModel,
		DeterminismClass: cci.DeterminismPureDeterministic,
		Outcome:          outcome,
		HumanApproved:    allApproved,
		CleanTree:        clean,
	})
	return rec.EvidenceClass
}

// approved reports whether the declaration carries a recorded approval that
// matches its current statement fingerprint and model digest.
func (d providerDeclaration) approved() bool {
	if d.ApprovedFingerprint == nil || d.ApprovedModel == nil || slices.Contains(d.Violations, "not-approved") {
		return false
	}
	return *d.ApprovedFingerprint == d.Fingerprint && *d.ApprovedModel == d.Model
}

// outcome is the worst of the provider's result, its per-declaration results,
// its violations (fail) and its inconclusive reasons.
func (o providerOutput) outcome() string {
	worst := o.Result
	for _, d := range o.Declarations {
		worst = worseResult(worst, d.Result)
	}
	if len(o.Violations) > 0 {
		worst = formalResultFail
	}
	if len(o.Inconclusive) > 0 {
		worst = worseResult(worst, formalResultInconclusive)
	}
	return worst
}

// reasons summarizes why a check did not pass.
func (o providerOutput) reasons() string {
	var parts []string
	parts = append(parts, o.Violations...)
	parts = append(parts, o.Inconclusive...)
	for _, d := range o.Declarations {
		for _, v := range d.Violations {
			parts = append(parts, d.Declaration+": "+v)
		}
	}
	if len(parts) == 0 {
		return "result " + o.Result
	}
	return strings.Join(parts, "; ")
}

// worseResult orders results fail > inconclusive > pass.
func worseResult(a, b string) string {
	rank := map[string]int{formalResultPass: 0, formalResultInconclusive: 1, formalResultFail: 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// combineFormalStatus combines the steps' raw outcome with the evidence
// output's result. An inconclusive step or output makes the scenario
// inconclusive (a provider that could not start exits non-zero, so its step
// fails); otherwise any failure fails it; only both passing is a pass.
func combineFormalStatus(stepStatus, result string) string {
	switch {
	case stepStatus == StatusInconclusive || result == formalResultInconclusive:
		return StatusInconclusive
	case stepStatus != StatusPass || result != formalResultPass:
		return StatusFail
	default:
		return StatusPass
	}
}

// parseProviderOutput decodes and validates a provider check output: valid
// JSON, every required key present, no evidence class anywhere it could be
// read as one, a supported provider and known result tokens.
func parseProviderOutput(data []byte) (providerOutput, error) {
	var out providerOutput
	var top map[string]jsonv1.RawMessage
	if err := cciJSONUnmarshalFn(data, &top); err != nil {
		return out, fmt.Errorf("not a JSON object: %v", err)
	}
	if err := checkKeys(top, providerRequiredKeys, "provider output"); err != nil {
		return out, err
	}
	var decls []map[string]jsonv1.RawMessage
	if err := cciJSONUnmarshalFn(top["declarations"], &decls); err != nil {
		return out, fmt.Errorf("declarations: %v", err)
	}
	for i, d := range decls {
		if err := checkKeys(d, declarationRequiredKeys, fmt.Sprintf("declarations[%d]", i)); err != nil {
			return out, err
		}
	}
	if err := cciJSONUnmarshalFn(data, &out); err != nil {
		return out, fmt.Errorf("decoding: %v", err)
	}
	if _, ok := formalProviders[out.Provider]; !ok {
		return out, fmt.Errorf("unsupported provider %q", out.Provider)
	}
	if strings.TrimSpace(out.Toolchain) == "" || strings.TrimSpace(out.Policy.ID) == "" {
		return out, fmt.Errorf("toolchain and policy.id must be non-empty")
	}
	if !isFormalResult(out.Result) {
		return out, fmt.Errorf("unknown result %q", out.Result)
	}
	for i, d := range out.Declarations {
		if strings.TrimSpace(d.Declaration) == "" || len(d.Formalizes) == 0 {
			return out, fmt.Errorf("declarations[%d]: declaration and formalizes must be non-empty", i)
		}
		if !isFormalResult(d.Result) {
			return out, fmt.Errorf("declarations[%d]: unknown result %q", i, d.Result)
		}
	}
	return out, nil
}

// checkKeys rejects an object that supplies evidence_class (the runner derives
// it, cci-action-envelope derived-evidence-class) or lacks a required key.
func checkKeys(obj map[string]jsonv1.RawMessage, required []string, what string) error {
	if _, ok := obj["evidence_class"]; ok {
		return fmt.Errorf("%s supplies evidence_class; Rehearse derives it", what)
	}
	for _, k := range required {
		if _, ok := obj[k]; !ok {
			return fmt.Errorf("%s has no %q", what, k)
		}
	}
	return nil
}

func isFormalResult(r string) bool {
	return r == formalResultPass || r == formalResultFail || r == formalResultInconclusive
}

// conformanceOutput is the decoded conformance result a conformance
// scenario's steps write.
type conformanceOutput struct {
	Method         string               `json:"method"`
	Implementation ConformanceSubject   `json:"implementation"`
	ReferenceModel ConformanceReference `json:"reference_model"`
	Generator      string               `json:"generator"`
	Seed           jsonv1.RawMessage    `json:"seed"`
	Cases          int64                `json:"cases"`
	Domain         string               `json:"domain"`
	Exclusions     []string             `json:"exclusions"`
	Mismatches     int64                `json:"mismatches"`
	Result         string               `json:"result"`
}

var conformanceRequiredKeys = []string{
	"method", "implementation", "reference_model", "generator", "seed", "cases",
	"domain", "exclusions", "mismatches", "result",
}

// conformanceMethods are the methods formal-specifications
// conformance-evidence-record names.
var conformanceMethods = []string{"differential", "property-based", "model-based"}

// applyConformanceEvidence validates a conformance result and records it as
// testing. The scenario keeps the class its run earns; a conformance result
// that supplies its own class, or omits a field the record needs, is
// rejected and the scenario is inconclusive.
func applyConformanceEvidence(rep *ScenarioReport, data []byte, stepStatus, sha string, dirty bool, root string) string {
	out, seed, err := parseConformanceOutput(data)
	if err != nil {
		rep.Detail = "inconclusive: conformance output rejected: " + err.Error()
		return StatusInconclusive
	}
	rec := &ConformanceEvidence{
		About:          AboutImplementation,
		PresentedAs:    PresentedAsTesting,
		Method:         out.Method,
		Implementation: out.Implementation,
		ReferenceModel: out.ReferenceModel,
		Generator:      out.Generator,
		Seed:           seed,
		Cases:          out.Cases,
		Domain:         out.Domain,
		Exclusions:     nonNilStrings(out.Exclusions),
		Mismatches:     out.Mismatches,
		Result:         out.Result,
		Commit:         sha,
		GitDirty:       dirty,
	}
	if rec.Implementation.Commit == "" {
		rec.Implementation.Commit = sha
	}
	if rec.ReferenceModel.Commit == "" {
		rec.ReferenceModel.Commit = sha
	}
	inputs, projErr := inspectFormalProject(out.ReferenceModel.Provider, root, out.ReferenceModel.Project)
	inputs.ImplementationDigest = implementationDigest(root, out.Implementation.Paths, sha, dirty)
	rec.Inputs = inputs
	rep.ConformanceEvidence = rec
	if projErr != nil {
		rep.Detail = "inconclusive: reference model: " + projErr.Error()
		return StatusInconclusive
	}
	if out.Result == formalResultFail {
		rep.Detail = fmt.Sprintf("conformance test failed: %d of %d cases disagree with the model (seed %s)", out.Mismatches, out.Cases, seed)
	}
	return combineFormalStatus(stepStatus, out.Result)
}

// parseConformanceOutput decodes and validates a conformance result and
// returns it with its seed as text.
func parseConformanceOutput(data []byte) (conformanceOutput, string, error) {
	var out conformanceOutput
	var top map[string]jsonv1.RawMessage
	if err := cciJSONUnmarshalFn(data, &top); err != nil {
		return out, "", fmt.Errorf("not a JSON object: %v", err)
	}
	if err := checkKeys(top, conformanceRequiredKeys, "conformance output"); err != nil {
		return out, "", err
	}
	if err := cciJSONUnmarshalFn(data, &out); err != nil {
		return out, "", fmt.Errorf("decoding: %v", err)
	}
	seed, err := seedText(out.Seed)
	if err != nil {
		return out, "", err
	}
	ref := out.ReferenceModel
	switch {
	case !slices.Contains(conformanceMethods, out.Method):
		return out, "", fmt.Errorf("method %q is not one of %s", out.Method, strings.Join(conformanceMethods, ", "))
	case strings.TrimSpace(out.Implementation.Name) == "":
		return out, "", fmt.Errorf("implementation.name must be non-empty")
	case ref.Provider == "" || ref.Project == "" || ref.Toolchain == "" || len(ref.Declarations) == 0:
		return out, "", fmt.Errorf("reference_model needs provider, project, toolchain and declarations")
	case strings.TrimSpace(out.Generator) == "" || strings.TrimSpace(out.Domain) == "":
		return out, "", fmt.Errorf("generator and domain must be non-empty")
	case out.Exclusions == nil:
		return out, "", fmt.Errorf("exclusions must be a list (empty when the domain excludes nothing)")
	case out.Cases < 0 || out.Mismatches < 0 || out.Mismatches > out.Cases:
		return out, "", fmt.Errorf("cases %d and mismatches %d are inconsistent", out.Cases, out.Mismatches)
	case out.Result != formalResultPass && out.Result != formalResultFail:
		return out, "", fmt.Errorf("unknown result %q", out.Result)
	case out.Result == formalResultPass && (out.Mismatches != 0 || out.Cases == 0):
		return out, "", fmt.Errorf("a pass needs at least one case and no mismatches (cases %d, mismatches %d)", out.Cases, out.Mismatches)
	}
	return out, seed, nil
}

// seedText returns a seed given as a JSON string or integer, as text, so a
// 64-bit seed keeps every digit.
func seedText(raw jsonv1.RawMessage) (string, error) {
	var s string
	if err := cciJSONUnmarshalFn(raw, &s); err == nil && strings.TrimSpace(s) != "" {
		return s, nil
	}
	text := strings.TrimSpace(string(raw))
	if _, err := strconv.ParseInt(text, 10, 64); err == nil {
		return text, nil
	}
	if _, err := strconv.ParseUint(text, 10, 64); err == nil {
		return text, nil
	}
	return "", fmt.Errorf("seed must be a non-empty string or an integer, got %s", text)
}

// inspectFormalProject computes the recorded inputs of the formal project at
// project (repo-root-relative) for provider. The project must stay inside the
// repository and pin its toolchain and dependencies.
func inspectFormalProject(provider, root, project string) (FormalInputs, error) {
	in := FormalInputs{Provider: provider, Project: project}
	p, ok := formalProviders[provider]
	if !ok {
		return in, fmt.Errorf("unsupported provider %q", provider)
	}
	rel := filepath.Clean(filepath.FromSlash(project))
	if filepath.IsAbs(project) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return in, fmt.Errorf("project %q must be a path inside the repository", project)
	}
	dir := filepath.Join(root, rel)
	pin, err := osReadFileFn(filepath.Join(dir, p.toolchainFile))
	if err != nil {
		return in, fmt.Errorf("project %q has no %s", project, p.toolchainFile)
	}
	in.ToolchainPin = strings.TrimSpace(string(pin))
	manifest, err := osReadFileFn(filepath.Join(dir, p.manifestFile))
	if err != nil {
		return in, fmt.Errorf("project %q has no %s", project, p.manifestFile)
	}
	in.DependencyManifestDigest = "sha256:" + sha256Hex(manifest)
	digest, err := digestTree(dir, func(rel string) bool {
		base := filepath.Base(rel)
		return slices.Contains(p.sourceFiles, base) || slices.Contains(p.sourceExts, filepath.Ext(base))
	})
	if err != nil {
		return in, err
	}
	in.SourceDigest = digest
	return in, nil
}

// implementationDigest digests the implementation's declared paths
// (repo-root-relative). Without declared paths it names the commit, and a
// dirty tree, so any commit or uncommitted change counts as a change.
func implementationDigest(root string, paths []string, sha string, dirty bool) string {
	if len(paths) == 0 {
		id := "commit:" + sha
		if dirty || sha == "" {
			id += "+dirty"
		}
		return id
	}
	h := sha256.New()
	for _, p := range slices.Sorted(slices.Values(paths)) {
		digest, err := digestTree(filepath.Join(root, filepath.FromSlash(p)), func(string) bool { return true })
		if err != nil {
			digest = "missing"
		}
		_, _ = fmt.Fprintf(h, "%s\x00%s\n", p, digest)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// digestTree digests every regular file under dir that keep selects, by
// slash-separated relative path and content, skipping hidden directories
// (build output such as .lake, and .git). dir may also be a single file.
func digestTree(dir string, keep func(rel string) bool) (string, error) {
	type entry struct{ rel, sum string }
	var entries []entry
	err := walkDirFn(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if !d.Type().IsRegular() || !keep(rel) {
			return nil
		}
		data, rErr := osReadFileFn(path)
		if rErr != nil {
			return rErr
		}
		entries = append(entries, entry{rel, sha256Hex(data)})
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("digesting %s: %v", dir, err)
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.rel, b.rel) })
	h := sha256.New()
	for _, e := range entries {
		_, _ = fmt.Fprintf(h, "%s\x00%s\n", e.rel, e.sum)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
