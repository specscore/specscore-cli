package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/internal/rehearse/blocks/bash"
	"github.com/specscore/specscore-cli/internal/rehearse/blocks/fileblock"
	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
)

// Scenario statuses (REQ: scenario-shape, REQ: run-report).
const (
	StatusPass         = "pass"
	StatusFail         = "fail"
	StatusSkipped      = "skipped"
	StatusNoSteps      = "no-steps"
	StatusInconclusive = "inconclusive"
	// StatusNotRun marks a scenario the caller excluded (--exclude,
	// --exclude-tag): reported, counted separately, never a pass.
	// Feature: cli/rehearse/formal-evidence.
	StatusNotRun = "not-run"
)

// StepStatusSkipped marks steps after the first failing step
// (REQ: scenario-shape).
const StepStatusSkipped = "skipped-after-failure"

// StepReport is one executed (or skipped) step in the JSON report
// (REQ: run-report).
type StepReport struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Output string `json:"output,omitempty"`
}

// ScenarioReport is one scenario's outcome in the JSON report
// (REQ: run-report).
type ScenarioReport struct {
	File       string            `json:"file"`
	Status     string            `json:"status"`
	Verifies   []string          `json:"verifies"`
	DurationMS int64             `json:"duration_ms"`
	Bag        map[string]string `json:"bag"`
	Steps      []StepReport      `json:"steps"`
	// Detail carries scenario-level failure detail (e.g. a parse error).
	Detail string `json:"detail,omitempty"`
	// FilterStatus is "match" or "skip" when --filter is active; omitted otherwise.
	// Feature: cli/rehearse/run-filter (REQ: filter-output-labels)
	FilterStatus string `json:"filter_status,omitempty"`
	// Expect is "fail" when the scenario declared `**Expect:** fail`; omitted for
	// the default. A reported "pass" with Expect=="fail" is a correctly-failing
	// negative scenario. Feature: cli/rehearse/expected-fail (REQ: expect-in-report)
	Expect string `json:"expect,omitempty"`
	// Case is the `### When …` branch label when this report is one case of a
	// nested scenario suite; omitted for a flat scenario. Feature:
	// cli/rehearse/nested-suites.
	Case string `json:"case,omitempty"`
	// EvidenceClass is one of the five canonical epistemic evidence classes.
	EvidenceClass string `json:"evidence_class,omitempty"`
	// EvidenceAuthority is the derived authority classification (e.g.
	// deterministically_verified, proposed_unapproved, discovered_candidate).
	EvidenceAuthority string `json:"evidence_authority,omitempty"`
	// CacheHit is true when this report was reused from the Category F CCI cache.
	CacheHit bool `json:"cache_hit,omitempty"`
	// Formal is the scenario's `**Formal:**` kind (model or conformance);
	// omitted for an ordinary scenario. Feature: cli/rehearse/formal-evidence.
	Formal string `json:"formal,omitempty"`
	// ModelEvidence is the model evidence record of a formal model scenario.
	ModelEvidence *ModelEvidence `json:"model_evidence,omitempty"`
	// ConformanceEvidence is the conformance record of a conformance scenario.
	ConformanceEvidence *ConformanceEvidence `json:"conformance_evidence,omitempty"`
	// PriorEvidence lists, for an excluded (not-run) scenario, the formal
	// evidence a previous report recorded for it and whether that evidence is
	// still current. It is history, never evidence of this run.
	PriorEvidence []PriorEvidence `json:"prior_evidence,omitempty"`
}

// RunOptions controls strictness and provenance checks for RunStrict.
type RunOptions struct {
	Strict             bool
	Dir                string
	GitSHA             string
	GitDirty           bool
	ProvenanceResolved bool
}

// Run executes the scenario files in order and returns one report per
// scenario. Failures never abort the run; they are reported per scenario.
func Run(reg blocks.Registry, files []string) []ScenarioReport {
	return runWithOptions(reg, files, RunOptions{})
}

// RunStrict executes scenario files with fail-closed strictness checks:
// missing binaries, unknown git provenance, dirty worktrees, or unapproved
// discovered/proposed artifacts yield StatusInconclusive instead of silent pass.
func RunStrict(reg blocks.Registry, files []string, opts RunOptions) []ScenarioReport {
	opts.Strict = true
	if !opts.ProvenanceResolved {
		dir := opts.Dir
		if dir == "" && len(files) > 0 {
			dir = filepath.Dir(files[0])
		}
		opts.GitSHA, opts.GitDirty = GitProvenance(dir)
		opts.ProvenanceResolved = true
	}
	return runWithOptions(reg, files, opts)
}

func runWithOptions(reg blocks.Registry, files []string, opts RunOptions) []ScenarioReport {
	reports := make([]ScenarioReport, 0, len(files))
	for _, file := range files {
		reports = append(reports, runScenarioFile(reg, file, opts)...)
	}
	LinkConformanceToModels(reports)
	return reports
}

// runScenarioFile reads and runs one scenario file. A flat scenario yields one
// report; a nested *suite* (with `### When` branches) yields one report per
// branch — each Given+When path executed as an isolated case in its own working
// directory (Feature: cli/rehearse/nested-suites).
func runScenarioFile(reg blocks.Registry, file string, opts RunOptions) []ScenarioReport {
	data, err := os.ReadFile(file)
	if err != nil {
		return []ScenarioReport{{
			File:     file,
			Verifies: []string{},
			Steps:    []StepReport{},
			Status:   StatusFail,
			Detail:   fmt.Sprintf("reading scenario: %v", err),
		}}
	}
	given, whens, nested := scenario.SplitSuite(data)
	if !nested {
		return []ScenarioReport{runScenarioData(reg, file, "", data, opts)}
	}
	reports := make([]ScenarioReport, 0, len(whens))
	for _, w := range whens {
		caseData := []byte(given + "\n" + w.Content)
		reports = append(reports, runScenarioData(reg, file, w.Label, caseData, opts))
	}
	return reports
}

// runScenarioData parses and executes one scenario (flat, or a single case of a
// nested suite) from its raw markdown: steps run in order in one scenario-scoped
// temp working dir; the first failing step fails the scenario and the remaining
// steps are skipped-after-failure; a scenario with zero step blocks is no-steps
// (REQ: scenario-shape). caseLabel is the `### When` branch label for a suite
// case, or "" for a flat scenario.
func runScenarioData(reg blocks.Registry, file, caseLabel string, data []byte, opts RunOptions) ScenarioReport {
	start := time.Now()
	bag := NewBag()
	rep := ScenarioReport{
		File:     file,
		Case:     caseLabel,
		Verifies: []string{},
		Steps:    []StepReport{},
	}
	// expect is the scenario's declared expectation ("pass" until a successful
	// parse says otherwise). finish inverts the terminal pass/fail outcome for
	// expected-fail scenarios (Feature: cli/rehearse/expected-fail).
	expect := "pass"
	var parsedSc *scenario.Scenario
	// workDir is the scenario's working directory once created; a formal
	// scenario's evidence output is read from it before it is removed.
	var workDir string
	finish := func(status string) ScenarioReport {
		if parsedSc != nil && parsedSc.Formal != "" && workDir != "" {
			status = applyFormalEvidence(&rep, parsedSc, formalRun{file: file, workDir: workDir, opts: opts}, status)
		}
		if expect == "fail" {
			switch status {
			case StatusFail:
				// Correctly failed → meets expectation; the failing step detail
				// stays in rep.Steps for transparency.
				status = StatusPass
			case StatusPass:
				status = StatusFail
				rep.Detail = "scenario was expected to fail (**Expect:** fail) but passed"
			}
		}
		if opts.Strict && status == StatusPass {
			if opts.GitSHA == "" {
				status = StatusInconclusive
				rep.Detail = "strict mode: unknown git provenance (missing git_sha)"
			} else if opts.GitDirty {
				status = StatusInconclusive
				rep.Detail = "strict mode: dirty git worktree (git_dirty=true)"
			}
		}
		switch {
		case parsedSc != nil && parsedSc.Formal == scenario.FormalModel:
			// Model evidence is about the formal model: its class is derived
			// from the provider's check, never an implementation class.
			class := finishModelEvidence(&rep, status)
			rep.EvidenceClass = class
			rep.EvidenceAuthority = class
		case parsedSc != nil:
			evClass, evAuth, _ := deriveScenarioEvidence(parsedSc, status)
			rep.EvidenceClass = evClass
			rep.EvidenceAuthority = evAuth
		}
		rep.Status = status
		rep.Bag = bag.Map()
		rep.DurationMS = time.Since(start).Milliseconds()
		return rep
	}

	sc, err := scenario.ParseBytes(file, data)
	if err != nil {
		// An unparsable scenario is a reported fail, not a run abort — and never
		// inverted: a malformed scenario is a real defect regardless of Expect.
		rep.Detail = err.Error()
		return finish(StatusFail)
	}
	parsedSc = sc
	rep.Verifies = sc.Verifies
	rep.Formal = sc.Formal
	if sc.Expect == "fail" {
		expect = "fail"
		rep.Expect = "fail"
	}
	if _, _, authErr := deriveScenarioEvidence(sc, StatusPass); authErr != nil {
		rep.Detail = authErr.Error()
		parsedSc = nil
		rep.EvidenceClass = EvidenceClassAIInferred
		return finish(StatusInconclusive)
	}
	if opts.Strict && isUnapprovedOriginStatus(sc.Status) && !sc.HumanApproved {
		rep.Detail = fmt.Sprintf("strict mode: unapproved %q scenario requires human approval", sc.Status)
		return finish(StatusInconclusive)
	}

	steps := stepBlocks(reg, sc.Blocks)
	// A scenario is only "no-steps" when it has nothing to do at all — no step
	// blocks, no file assertions, and no reusable-check invocations.
	if len(steps) == 0 && len(sc.FileAssertions) == 0 && len(sc.Uses) == 0 {
		return finish(StatusNoSteps)
	}

	// Upfront missing-binary scan: a scenario containing any binary-dependent
	// block (hurl-derived) whose binary is not on PATH is inconclusive before
	// ANY of its steps run, with a detail naming the binary, so a missing tool
	// never looks like a pass and the run exits non-zero (REQ: hurl-block).
	if binary := missingBinary(reg, steps); binary != "" {
		rep.Detail = fmt.Sprintf("inconclusive: scenario needs the %q binary, which is not on PATH", binary)
		return finish(StatusInconclusive)
	}

	dir, err := mkdirTempFn("", "rehearse-scenario-")
	if err != nil {
		rep.Detail = fmt.Sprintf("creating scenario working dir: %v", err)
		return finish(StatusFail)
	}
	workDir = dir
	defer func() { _ = os.RemoveAll(dir) }()

	failed := false
	// inconclusive holds the detail of the first step or check that could not
	// run because a binary it needs is missing (REQ: bash-block). Such a
	// scenario is inconclusive, which **Expect:** fail never inverts.
	inconclusive := ""
	for _, b := range steps {
		if failed {
			rep.Steps = append(rep.Steps, StepReport{Kind: b.Kind, Status: StepStatusSkipped})
			continue
		}
		stepCtx, err := stepContext(bag, workDir, opts.Dir, b)
		if err != nil {
			// Interpolation failed: the step fails without dispatching.
			rep.Steps = append(rep.Steps, StepReport{Kind: b.Kind, Status: blocks.StatusFail, Detail: err.Error()})
			failed = true
			continue
		}
		res := runStep(reg[b.Kind], stepCtx)
		rep.Steps = append(rep.Steps, StepReport{
			Kind:   b.Kind,
			Status: res.Status,
			Detail: res.Detail,
			Output: res.Output,
		})
		bag.Merge(res.Captures)
		if res.Status == blocks.StatusInconclusive {
			inconclusive = res.Detail
		}
		failed = failed || res.Status == blocks.StatusFail || res.Status == blocks.StatusInconclusive
	}
	if inconclusive != "" {
		rep.Detail = inconclusive
		return finish(StatusInconclusive)
	}
	if failed {
		return finish(StatusFail)
	}

	// Evaluate file assertions after bash steps (REQ: runner-parses-file-blocks)
	for _, fa := range sc.FileAssertions {
		passed, message := fileblock.Eval(fa, workDir)
		if !passed {
			// Assertion failed: append a synthetic file step and fail the scenario.
			rep.Steps = append(rep.Steps, StepReport{
				Kind:   "file",
				Status: blocks.StatusFail,
				Detail: message,
			})
			failed = true
		}
		// Silent on pass (matching bash assert behavior)
	}

	// Run reusable checks (**Use:**) after assertions, in the workdir, reusing
	// the bash executor (Feature: cli/rehearse/reusable-checks).
	scenarioDir := filepath.Dir(file)
	for _, use := range sc.Uses {
		if step := runCheck(bag, workDir, scenarioDir, opts.Dir, use); step != nil {
			rep.Steps = append(rep.Steps, *step)
			if step.Status == blocks.StatusInconclusive && inconclusive == "" {
				inconclusive = step.Detail
			}
			failed = true
		}
	}
	if inconclusive != "" {
		rep.Detail = inconclusive
		return finish(StatusInconclusive)
	}

	if failed {
		return finish(StatusFail)
	}
	return finish(StatusPass)
}

// runCheck resolves and executes one `**Use:**` reusable check. It returns nil
// when the check passes, or a failed StepReport (naming the check ref) on a
// load/validation error or a non-zero verification (REQ: check-execution,
// REQ: use-validation).
func runCheck(bag *Bag, workDir, scenarioDir, repoRoot string, use scenario.CheckUse) *StepReport {
	fail := func(detail, output string) *StepReport {
		return &StepReport{Kind: "use", Status: blocks.StatusFail, Detail: detail, Output: output}
	}

	checkPath := use.Ref
	if !filepath.IsAbs(checkPath) {
		checkPath = filepath.Join(scenarioDir, use.Ref)
	}
	check, err := scenario.ParseCheck(checkPath)
	if err != nil {
		return fail(fmt.Sprintf("cannot load check %s: %v", use.Ref, err), "")
	}

	// Overlay the resolved params on a copy of the scenario bag; params are
	// bound but do not leak back into the scenario bag.
	pbag := NewBag()
	pbag.Merge(bag.Snapshot())
	var missing []string
	for _, p := range check.Params {
		raw, ok := use.Params[p]
		if !ok {
			missing = append(missing, p)
			continue
		}
		val, ierr := bag.Interpolate(raw)
		if ierr != nil {
			return fail(fmt.Sprintf("check %s: param %s: %v", use.Ref, p, ierr), "")
		}
		pbag.Merge([]blocks.Capture{{Name: p, Value: val}})
	}
	if len(missing) > 0 {
		return fail(fmt.Sprintf("check %s: missing required param(s): %s", use.Ref, strings.Join(missing, ", ")), "")
	}

	body, ierr := pbag.Interpolate(check.Body)
	if ierr != nil {
		return fail(fmt.Sprintf("check %s: %v", use.Ref, ierr), "")
	}
	res := runStep(bash.New(), blocks.StepCtx{WorkDir: workDir, RepoRoot: repoRoot, Body: body, Vars: pbag.Snapshot()})
	if res.Status == blocks.StatusInconclusive {
		return &StepReport{Kind: "use", Status: blocks.StatusInconclusive, Detail: fmt.Sprintf("check %s: %s", use.Ref, res.Detail), Output: res.Output}
	}
	if res.Status == blocks.StatusFail {
		return fail(fmt.Sprintf("check %s failed: %s", use.Ref, res.Detail), res.Output)
	}
	return nil
}

// textInterpolatedKinds are the block classes whose bodies and info-string
// params get {{name}} textual interpolation from the context bag before
// dispatch (REQ: context-bag). Hurl-derived kinds (hurl, graphql) are
// deliberately absent: Hurl owns the {{name}} syntax natively, so they
// receive the bag through StepCtx.Vars and pass it on as --variable flags.
var textInterpolatedKinds = map[string]bool{"bash": true, "sql": true, "tugql": true}

// stepContext builds one step's StepCtx from the context bag: every kind
// gets the ordered bag snapshot in Vars; text-interpolated kinds additionally
// get {{name}} resolved in the body and info-string param values. An unknown
// variable is an error naming it — the step fails before dispatch.
func stepContext(bag *Bag, workDir, repoRoot string, b scenario.Block) (blocks.StepCtx, error) {
	ctx := blocks.StepCtx{WorkDir: workDir, RepoRoot: repoRoot, Body: b.Body, Params: b.Params, Vars: bag.Snapshot()}
	if !textInterpolatedKinds[b.Kind] {
		return ctx, nil
	}
	body, err := bag.Interpolate(b.Body)
	if err != nil {
		return ctx, fmt.Errorf("%s step failed: %v", b.Kind, err)
	}
	params := make(map[string]string, len(b.Params))
	for key, value := range b.Params {
		interpolated, err := bag.Interpolate(value)
		if err != nil {
			return ctx, fmt.Errorf("%s step failed: info-string param %s: %v", b.Kind, key, err)
		}
		params[key] = interpolated
	}
	ctx.Body, ctx.Params = body, params
	return ctx, nil
}

// missingBinary scans the scenario's step kinds for executors that delegate
// to an external binary and returns the first required binary not found on
// PATH ("" when everything needed is available).
func missingBinary(reg blocks.Registry, steps []scenario.Block) string {
	checked := map[string]bool{}
	for _, b := range steps {
		dep, ok := reg[b.Kind].(blocks.BinaryDependent)
		if !ok {
			continue
		}
		binary := dep.RequiredBinary()
		if checked[binary] {
			continue
		}
		checked[binary] = true
		if _, err := lookPathFn(binary); err != nil {
			return binary
		}
	}
	return ""
}

// stepBlocks filters the scenario's fenced blocks down to executable step
// blocks: those whose kind has a registered executor. Other fenced blocks
// (yaml, json, prose samples) are documentation and are ignored.
func stepBlocks(reg blocks.Registry, all []scenario.Block) []scenario.Block {
	var steps []scenario.Block
	for _, b := range all {
		if _, ok := reg[b.Kind]; ok {
			steps = append(steps, b)
		}
	}
	return steps
}

// runStep dispatches one step to its executor, converting an executor panic
// into a step failure (the run never aborts on a broken executor).
func runStep(b blocks.Block, ctx blocks.StepCtx) (res blocks.StepResult) {
	defer func() {
		if r := recover(); r != nil {
			res = blocks.StepResult{
				Status: blocks.StatusFail,
				Detail: fmt.Sprintf("block executor panicked: %v", r),
			}
		}
	}()
	return b.Run(ctx)
}
