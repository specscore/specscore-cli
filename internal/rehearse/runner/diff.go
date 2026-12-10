package runner

import (
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/internal/rehearse/scenario"
	"github.com/specscore/specscore-cli/pkg/exitcode"
)

// Differential verification verdicts (REQ: compare-baseline-proposed).
const (
	DiffVerdictZeroRegression       = "zero_regression"
	DiffVerdictDeclaredExpectedDiff = "declared_expected_diff"
	DiffVerdictSemanticRegression   = "FAIL_SEMANTIC_REGRESSION"
	DiffVerdictInconclusive         = "inconclusive"
)

// DiffEntry records the baseline-vs-proposed comparison for one (scenario, AC).
type DiffEntry struct {
	File           string `json:"file"`
	Case           string `json:"case,omitempty"`
	ACID           string `json:"ac_id,omitempty"`
	Verdict        string `json:"verdict"`
	BaselineStatus string `json:"baseline_status,omitempty"`
	ProposedStatus string `json:"proposed_status,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// DiffSummary aggregates counts across all DiffEntries.
type DiffSummary struct {
	Total                int `json:"total"`
	ZeroRegression       int `json:"zero_regression"`
	DeclaredExpectedDiff int `json:"declared_expected_diff"`
	SemanticRegression   int `json:"semantic_regression"`
	Inconclusive         int `json:"inconclusive"`
}

// DiffReport is the structured result of `specscore rehearse run --compare`.
type DiffReport struct {
	BaselineRef string      `json:"baseline_ref"`
	ProposedRef string      `json:"proposed_ref"`
	BaselineSHA string      `json:"baseline_sha,omitempty"`
	ProposedSHA string      `json:"proposed_sha,omitempty"`
	Verdict     string      `json:"verdict"`
	Detail      string      `json:"detail,omitempty"`
	Entries     []DiffEntry `json:"entries"`
	Summary     DiffSummary `json:"summary"`
}

// HasFailure reports whether the diff report must fail the CLI gate (exit 1).
func (r DiffReport) HasFailure() bool {
	return r.Verdict == DiffVerdictSemanticRegression || r.Verdict == DiffVerdictInconclusive
}

// CompareOptions configures a differential Rehearse comparison.
type CompareOptions struct {
	RepoDir         string
	BaselineRef     string
	ProposedRef     string
	Paths           []string
	ExpectedDiffACs []string
	Strict          bool
	Impact          *ChangeImpact
	Registry        blocks.Registry
}

type checkoutRunResult struct {
	Reports      []ScenarioReport
	ExpectedDiff map[string][]string
}

var runCheckoutFn = runCheckoutScenarios

// ParseCompareRange parses `<baseline>..<proposed>` syntax, rejecting empty
// sides, triple-dot ranges, or whitespace inside refs.
func ParseCompareRange(spec string) (string, string, error) {
	trimmed := strings.TrimSpace(spec)
	before, after, ok := strings.Cut(trimmed, "..")
	if !ok || before == "" || after == "" ||
		strings.Contains(before, "..") || strings.Contains(after, "..") ||
		strings.HasPrefix(after, ".") || strings.HasSuffix(before, ".") ||
		strings.ContainsAny(before+after, " \t\n\r") {
		return "", "", exitcode.InvalidArgsErrorf(
			"invalid --compare range %q (expected <baseline>..<proposed>)", spec,
		)
	}
	return before, after, nil
}

// Compare runs scenarios against baseline and proposed refs using temporary
// detached git worktrees and returns AC-bound differential verdicts.
func Compare(opts CompareOptions) DiffReport {
	rep := DiffReport{
		BaselineRef: opts.BaselineRef,
		ProposedRef: opts.ProposedRef,
		Entries:     []DiffEntry{},
	}
	failInconclusive := func(detail string) DiffReport {
		rep.Verdict = DiffVerdictInconclusive
		rep.Detail = detail
		return rep
	}

	repoRoot := repoRootForDir(opts.RepoDir)
	if repoRoot == "" {
		return failInconclusive("cannot run --compare outside a git repository")
	}
	if opts.Strict {
		if _, dirty := GitProvenance(repoRoot); dirty {
			return failInconclusive("strict mode: dirty git worktree (git_dirty=true)")
		}
	}

	baseSHA, err := resolveCommitSHA(repoRoot, opts.BaselineRef)
	if err != nil {
		return failInconclusive(fmt.Sprintf("cannot resolve baseline ref %q: %v", opts.BaselineRef, err))
	}
	propSHA, err := resolveCommitSHA(repoRoot, opts.ProposedRef)
	if err != nil {
		return failInconclusive(fmt.Sprintf("cannot resolve proposed ref %q: %v", opts.ProposedRef, err))
	}
	rep.BaselineSHA = baseSHA
	rep.ProposedSHA = propSHA

	baseDir, cleanupBase, err := checkoutTempWorktree(repoRoot, baseSHA, "rehearse-diff-base-")
	if err != nil {
		return failInconclusive(fmt.Sprintf("checking out baseline %s: %v", opts.BaselineRef, err))
	}
	defer cleanupBase()

	propDir, cleanupProp, err := checkoutTempWorktree(repoRoot, propSHA, "rehearse-diff-prop-")
	if err != nil {
		return failInconclusive(fmt.Sprintf("checking out proposed %s: %v", opts.ProposedRef, err))
	}
	defer cleanupProp()

	baseRes, err := runCheckoutFn(baseDir, repoRoot, baseSHA, opts)
	if err != nil {
		return failInconclusive(fmt.Sprintf("running baseline %s: %v", opts.BaselineRef, err))
	}
	propRes, err := runCheckoutFn(propDir, repoRoot, propSHA, opts)
	if err != nil {
		return failInconclusive(fmt.Sprintf("running proposed %s: %v", opts.ProposedRef, err))
	}

	rep.Entries = evaluateDiffEntries(baseRes, propRes, opts.ExpectedDiffACs, opts.Strict)
	rep.Summary, rep.Verdict = summarizeDiffEntries(rep.Entries)
	return rep
}

func resolveCommitSHA(repoRoot, ref string) (string, error) {
	out, err := ExecCommandFn(repoRoot, "git", "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(string(out))
	if sha == "" {
		return "", fmt.Errorf("empty commit SHA for %q", ref)
	}
	return sha, nil
}

func checkoutTempWorktree(repoRoot, sha, prefix string) (string, func(), error) {
	dir, err := mkdirTempFn("", prefix)
	if err != nil {
		return "", nil, err
	}
	if _, err := ExecCommandFn(repoRoot, "git", "worktree", "add", "--detach", dir, sha); err != nil {
		_ = osRemoveAllFn(dir)
		return "", nil, err
	}
	cleanup := func() {
		_, _ = ExecCommandFn(repoRoot, "git", "worktree", "remove", "--force", dir)
		_ = osRemoveAllFn(dir)
	}
	return dir, cleanup, nil
}

func runCheckoutScenarios(checkoutDir, repoRoot, sha string, opts CompareOptions) (checkoutRunResult, error) {
	var candidatePaths []string
	if len(opts.Paths) > 0 {
		for _, p := range opts.Paths {
			rel := normalizeImpactPath(p, repoRoot)
			mapped := filepath.Join(checkoutDir, filepath.FromSlash(rel))
			if _, err := osStatFn(mapped); err == nil {
				candidatePaths = append(candidatePaths, mapped)
			}
		}
		if len(candidatePaths) == 0 {
			return checkoutRunResult{}, nil
		}
	}

	var files []string
	if len(candidatePaths) > 0 {
		discovered, err := Discover(candidatePaths, checkoutDir)
		if err != nil {
			return checkoutRunResult{}, err
		}
		files = discovered
	} else {
		discovered, err := Discover(nil, checkoutDir)
		if err != nil {
			// A baseline revision before scenarios existed yields zero scenarios.
			return checkoutRunResult{}, nil
		}
		files = discovered
	}

	if opts.Impact != nil {
		files = FilterAffectedScenarios(files, *opts.Impact, checkoutDir)
	}
	if len(files) == 0 {
		return checkoutRunResult{}, nil
	}

	reports := runWithOptions(opts.Registry, files, RunOptions{
		Strict:             opts.Strict,
		Dir:                checkoutDir,
		GitSHA:             sha,
		GitDirty:           false,
		ProvenanceResolved: true,
	})

	expectedDiff := map[string][]string{}
	for i := range reports {
		rel := normalizeImpactPath(reports[i].File, checkoutDir)
		if sc, err := scenario.Parse(reports[i].File); err == nil && len(sc.ExpectedDiff) > 0 {
			expectedDiff[rel] = sc.ExpectedDiff
		}
		reports[i].File = rel
	}
	return checkoutRunResult{Reports: reports, ExpectedDiff: expectedDiff}, nil
}

type scenarioKey struct {
	File string
	Case string
}

func evaluateDiffEntries(baseRes, propRes checkoutRunResult, flagExpectedACs []string, strict bool) []DiffEntry {
	baseMap := map[scenarioKey]ScenarioReport{}
	propMap := map[scenarioKey]ScenarioReport{}
	keysMap := map[scenarioKey]bool{}

	for _, r := range baseRes.Reports {
		k := scenarioKey{File: r.File, Case: r.Case}
		baseMap[k] = r
		keysMap[k] = true
	}
	for _, r := range propRes.Reports {
		k := scenarioKey{File: r.File, Case: r.Case}
		propMap[k] = r
		keysMap[k] = true
	}

	keys := make([]scenarioKey, 0, len(keysMap))
	for k := range keysMap {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].File != keys[j].File {
			return keys[i].File < keys[j].File
		}
		return keys[i].Case < keys[j].Case
	})

	flagExpected := map[string]bool{}
	for _, ac := range flagExpectedACs {
		if trimmed := strings.TrimSpace(ac); trimmed != "" {
			flagExpected[trimmed] = true
		}
	}

	entries := make([]DiffEntry, 0, len(keys))
	for _, k := range keys {
		b, hasB := baseMap[k]
		p, hasP := propMap[k]

		acSet := map[string]bool{}
		var acs []string
		for _, src := range []ScenarioReport{b, p} {
			for _, ac := range src.Verifies {
				if !acSet[ac] {
					acSet[ac] = true
					acs = append(acs, ac)
				}
			}
		}
		if len(acs) == 0 {
			acs = []string{""}
		}

		// B4b/B4c security guard: honor Expected-Diff annotations ONLY from the
		// baseline revision or explicit caller --expected-diff-ac flags; never let
		// a proposed revision edit a scenario file to waive its own regression.
		fileExpected := map[string]bool{}
		for _, ac := range baseRes.ExpectedDiff[k.File] {
			fileExpected[strings.TrimSpace(ac)] = true
		}

		var bPtr, pPtr *ScenarioReport
		if hasB {
			bPtr = &b
		}
		if hasP {
			pPtr = &p
		}

		for _, ac := range acs {
			expected := flagExpected[ac] || fileExpected[ac] || fileExpected["*"] || fileExpected["all"]
			entries = append(entries, classifyScenarioACDiff(k, ac, bPtr, pPtr, expected, strict))
		}
	}
	return entries
}

func classifyScenarioACDiff(k scenarioKey, acID string, base, prop *ScenarioReport, expectedDiff, strict bool) DiffEntry {
	entry := DiffEntry{
		File: k.File,
		Case: k.Case,
		ACID: acID,
	}
	if base != nil {
		entry.BaselineStatus = base.Status
	}
	if prop != nil {
		entry.ProposedStatus = prop.Status
	}

	if isDiffInconclusiveStatus(base) || isDiffInconclusiveStatus(prop) {
		entry.Verdict = DiffVerdictInconclusive
		entry.Reason = "missing dependency or inconclusive provenance in baseline/proposed run"
		return entry
	}

	if base == nil {
		if prop.Status == StatusFail {
			if expectedDiff {
				entry.Verdict = DiffVerdictDeclaredExpectedDiff
				entry.Reason = "added failing scenario matches declared expected diff"
				return entry
			}
			entry.Verdict = DiffVerdictSemanticRegression
			entry.Reason = "added scenario failed in proposed revision"
			return entry
		}
		entry.Verdict = DiffVerdictZeroRegression
		return entry
	}

	if prop == nil {
		if expectedDiff {
			entry.Verdict = DiffVerdictDeclaredExpectedDiff
			entry.Reason = "removed scenario matches declared expected diff"
			return entry
		}
		entry.Verdict = DiffVerdictSemanticRegression
		entry.Reason = "baseline scenario missing in proposed revision"
		return entry
	}

	if base.Status != prop.Status {
		if expectedDiff {
			entry.Verdict = DiffVerdictDeclaredExpectedDiff
			entry.Reason = fmt.Sprintf("status changed %s -> %s (declared expected diff)", base.Status, prop.Status)
			return entry
		}
		if prop.Status == StatusFail || base.Status == StatusPass || strict {
			entry.Verdict = DiffVerdictSemanticRegression
			entry.Reason = fmt.Sprintf("unexpected status change %s -> %s", base.Status, prop.Status)
			return entry
		}
		entry.Verdict = DiffVerdictZeroRegression
		return entry
	}

	if prop.Status == StatusFail {
		if expectedDiff {
			entry.Verdict = DiffVerdictDeclaredExpectedDiff
			entry.Reason = "both fail (declared expected diff)"
			return entry
		}
		entry.Verdict = DiffVerdictSemanticRegression
		entry.Reason = "scenario fails in proposed revision"
		return entry
	}

	if !reflect.DeepEqual(nonNilBag(base.Bag), nonNilBag(prop.Bag)) {
		if expectedDiff {
			entry.Verdict = DiffVerdictDeclaredExpectedDiff
			entry.Reason = "bag delta matches declared expected diff"
			return entry
		}
		entry.Verdict = DiffVerdictSemanticRegression
		entry.Reason = "unexpected context bag divergence between baseline and proposed"
		return entry
	}

	if strict && !stepOutputsEqual(base.Steps, prop.Steps) {
		if expectedDiff {
			entry.Verdict = DiffVerdictDeclaredExpectedDiff
			entry.Reason = "step output delta matches declared expected diff"
			return entry
		}
		entry.Verdict = DiffVerdictSemanticRegression
		entry.Reason = "unexpected step output divergence under strict comparison"
		return entry
	}

	entry.Verdict = DiffVerdictZeroRegression
	return entry
}

func isDiffInconclusiveStatus(r *ScenarioReport) bool {
	if r == nil {
		return false
	}
	return r.Status == StatusInconclusive || r.Status == StatusSkipped
}

func nonNilBag(b map[string]string) map[string]string {
	if b == nil {
		return map[string]string{}
	}
	return b
}

func stepOutputsEqual(a, b []StepReport) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Status != b[i].Status || a[i].Output != b[i].Output {
			return false
		}
	}
	return true
}

func summarizeDiffEntries(entries []DiffEntry) (DiffSummary, string) {
	sum := DiffSummary{Total: len(entries)}
	for _, e := range entries {
		switch e.Verdict {
		case DiffVerdictZeroRegression:
			sum.ZeroRegression++
		case DiffVerdictDeclaredExpectedDiff:
			sum.DeclaredExpectedDiff++
		case DiffVerdictSemanticRegression:
			sum.SemanticRegression++
		case DiffVerdictInconclusive:
			sum.Inconclusive++
		}
	}
	verdict := DiffVerdictZeroRegression
	switch {
	case sum.SemanticRegression > 0:
		verdict = DiffVerdictSemanticRegression
	case sum.Inconclusive > 0:
		verdict = DiffVerdictInconclusive
	case sum.DeclaredExpectedDiff > 0:
		verdict = DiffVerdictDeclaredExpectedDiff
	}
	return sum, verdict
}

// RenderDiffHuman writes a human-readable differential verification report.
func RenderDiffHuman(w io.Writer, rep DiffReport) {
	_, _ = fmt.Fprintf(w, "Differential Rehearse: %s..%s -> %s\n", rep.BaselineRef, rep.ProposedRef, rep.Verdict)
	if rep.Detail != "" {
		writeIndented(w, rep.Detail)
	}
	for _, e := range rep.Entries {
		label := e.File
		if e.Case != "" {
			label += " › " + e.Case
		}
		if e.ACID != "" {
			label += " [" + e.ACID + "]"
		}
		_, _ = fmt.Fprintf(w, "%-24s  %s  (%s -> %s)\n", e.Verdict, label, e.BaselineStatus, e.ProposedStatus)
		writeIndented(w, e.Reason)
	}
	_, _ = fmt.Fprintf(w, "Diff Total: %d — %d zero_regression, %d declared_expected_diff, %d FAIL_SEMANTIC_REGRESSION, %d inconclusive\n",
		rep.Summary.Total, rep.Summary.ZeroRegression, rep.Summary.DeclaredExpectedDiff, rep.Summary.SemanticRegression, rep.Summary.Inconclusive)
}
