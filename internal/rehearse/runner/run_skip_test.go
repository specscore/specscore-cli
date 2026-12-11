package runner

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
)

// binaryBlock is a fake executor that declares an external-binary dependency
// (the shape of the hurl and graphql executors).
type binaryBlock struct {
	fakeBlock
	binary string
}

func (b binaryBlock) RequiredBinary() string { return b.binary }

// noLookPath makes every binary lookup fail, simulating a PATH without the
// binary.
func noLookPath(t *testing.T) {
	t.Helper()
	restore := lookPathFn
	lookPathFn = func(name string) (string, error) { return "", errors.New(name + " not found") }
	t.Cleanup(func() { lookPathFn = restore })
}

// TestRun_MissingBinaryIsInconclusiveUpfront pins REQ hurl-block's upfront
// scan: a scenario containing a hurl-derived block is reported inconclusive
// before ANY of its steps run — including an earlier bash-like step — the
// detail names the missing binary, and the run counts it, so it exits non-zero.
func TestRun_MissingBinaryIsInconclusiveUpfront(t *testing.T) {
	noLookPath(t)
	executed := false
	reg := blocks.NewRegistry(
		fakeBlock{kind: "bash", run: func(blocks.StepCtx) blocks.StepResult {
			executed = true
			return blocks.StepResult{Status: blocks.StatusPass}
		}},
		binaryBlock{fakeBlock: fakeBlock{kind: "hurl", run: func(blocks.StepCtx) blocks.StepResult {
			executed = true
			return blocks.StepResult{Status: blocks.StatusPass}
		}}, binary: "hurl"},
	)
	file := filepath.Join(t.TempDir(), "skip.md")
	writeFile(t, file, "**Verifies:** demo/x#ac:one\n\n```bash\necho first\n```\n\n```hurl\nGET http://x\n```\n")

	r := Run(reg, []string{file})[0]
	if r.Status != StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive (detail: %s)", r.Status, r.Detail)
	}
	if executed {
		t.Error("a step executed despite the upfront scan")
	}
	if len(r.Steps) != 0 {
		t.Errorf("steps = %+v, want none reported (none ran)", r.Steps)
	}
	if !strings.Contains(r.Detail, `"hurl"`) || !strings.Contains(r.Detail, "not on PATH") {
		t.Errorf("detail does not name the missing binary: %q", r.Detail)
	}
	if CountInconclusive([]ScenarioReport{r}) != 1 {
		t.Error("a missing binary must count as inconclusive, which fails the run")
	}
}

// TestRun_MissingCommandMakesScenarioInconclusive: a bash step that calls a
// command not on PATH makes the whole scenario inconclusive, never fail or
// pass, and later steps do not run (REQ: bash-block).
func TestRun_MissingCommandMakesScenarioInconclusive(t *testing.T) {
	file := filepath.Join(t.TempDir(), "needs-tool.md")
	writeFile(t, file, "```bash\nrehearse-no-such-tool build\n```\n\n```bash\necho later\n```\n")

	r := Run(bashRegistry(), []string{file})[0]
	if r.Status != StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive (detail: %s)", r.Status, r.Detail)
	}
	if !strings.Contains(r.Detail, `"rehearse-no-such-tool"`) {
		t.Errorf("detail does not name the missing command: %q", r.Detail)
	}
	if len(r.Steps) != 2 || r.Steps[0].Status != blocks.StatusInconclusive || r.Steps[1].Status != StepStatusSkipped {
		t.Errorf("steps = %+v, want the inconclusive step then one skipped-after-failure", r.Steps)
	}
}

// TestRun_MissingCommandNotInvertedByExpectFail: **Expect:** fail inverts
// only pass and fail, so a scenario whose tool is missing stays inconclusive
// instead of passing (cli/rehearse/expected-fail).
func TestRun_MissingCommandNotInvertedByExpectFail(t *testing.T) {
	file := filepath.Join(t.TempDir(), "expect-fail.md")
	writeFile(t, file, "**Expect:** fail\n\n```bash\nrehearse-no-such-tool check\n```\n")

	r := Run(bashRegistry(), []string{file})[0]
	if r.Status != StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive (detail: %s)", r.Status, r.Detail)
	}
}

// TestRun_MissingCommandInCheckIsInconclusive: a **Use:** check whose command
// is missing makes the scenario inconclusive too.
func TestRun_MissingCommandInCheckIsInconclusive(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "tool.check.md"), "# Check: tool\n\n```bash\nrehearse-no-such-tool verify\n```\n")
	file := filepath.Join(dir, "s.md")
	writeFile(t, file, "```bash\necho hi\n```\n\n**Use:** [tool](./tool.check.md)\n")

	r := Run(bashRegistry(), []string{file})[0]
	if r.Status != StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive (steps %+v)", r.Status, r.Steps)
	}
	if !strings.Contains(r.Detail, "tool.check.md") || !strings.Contains(r.Detail, `"rehearse-no-such-tool"`) {
		t.Errorf("detail must name the check and the command: %q", r.Detail)
	}
}

// TestRun_BinaryPresentRunsScenario: when the binary resolves, the scan is a
// no-op and the steps run (one lookup per distinct binary).
func TestRun_BinaryPresentRunsScenario(t *testing.T) {
	var lookups []string
	restore := lookPathFn
	lookPathFn = func(name string) (string, error) {
		lookups = append(lookups, name)
		return "/usr/bin/" + name, nil
	}
	t.Cleanup(func() { lookPathFn = restore })

	reg := blocks.NewRegistry(
		binaryBlock{fakeBlock: fakeBlock{kind: "hurl", run: func(blocks.StepCtx) blocks.StepResult {
			return blocks.StepResult{Status: blocks.StatusPass}
		}}, binary: "hurl"},
		binaryBlock{fakeBlock: fakeBlock{kind: "graphql", run: func(blocks.StepCtx) blocks.StepResult {
			return blocks.StepResult{Status: blocks.StatusPass}
		}}, binary: "hurl"},
	)
	file := filepath.Join(t.TempDir(), "run.md")
	writeFile(t, file, "```hurl\nGET http://x\n```\n\n```graphql url=http://x\nquery { ok }\n```\n")

	r := Run(reg, []string{file})[0]
	if r.Status != StatusPass {
		t.Fatalf("status = %q, want pass (detail: %s)", r.Status, r.Detail)
	}
	if len(lookups) != 1 || lookups[0] != "hurl" {
		t.Errorf("lookups = %v, want exactly one for the shared binary", lookups)
	}
}

// TestRun_NoBinaryDependentBlocksSkipsNothing: a bash-only scenario runs even
// on a PATH where every external-binary lookup would fail.
func TestRun_NoBinaryDependentBlocksSkipsNothing(t *testing.T) {
	noLookPath(t)
	file := filepath.Join(t.TempDir(), "plain.md")
	writeFile(t, file, "```bash\necho ok\n```\n")

	r := Run(bashRegistry(), []string{file})[0]
	if r.Status != StatusPass {
		t.Errorf("status = %q, want pass (detail: %s)", r.Status, r.Detail)
	}
}

// TestRenderHuman_SkippedWarningIsPrinted: the human report surfaces the
// skipped scenario's missing-binary warning (REQ: hurl-block).
func TestRenderHuman_SkippedWarningIsPrinted(t *testing.T) {
	var buf bytes.Buffer
	RenderHuman(&buf, []ScenarioReport{{
		File:     "s.md",
		Status:   StatusSkipped,
		Verifies: []string{"demo/x#ac:one"},
		Detail:   `warning: scenario skipped — it needs the "hurl" binary, which is not on PATH`,
	}})
	out := buf.String()
	if !strings.Contains(out, "skipped") || !strings.Contains(out, `"hurl"`) {
		t.Errorf("report does not surface the warning:\n%s", out)
	}
	if !strings.Contains(out, "1 skipped") {
		t.Errorf("totals line does not count the skip:\n%s", out)
	}
}

// An inconclusive scenario shows what its inconclusive step printed, so the
// missing command can be read even when bash did not name it; passing steps
// stay quiet.
// specscore:verifies https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/rehearse/run#ac:missing-command-inconclusive
func TestRenderHuman_InconclusiveShowsStepOutput(t *testing.T) {
	var buf bytes.Buffer
	RenderHuman(&buf, inconclusiveStepReports())
	out := buf.String()
	if !strings.Contains(out, "./run.sh: line 2: tool: command not found") || strings.Contains(out, "quiet-pass") {
		t.Errorf("report:\n%s", out)
	}
}

func inconclusiveStepReports() []ScenarioReport {
	return []ScenarioReport{{
		File:   "x.md",
		Status: StatusInconclusive,
		Detail: "inconclusive: a command the step needs was not found (bash exit 127)",
		Steps: []StepReport{
			{Kind: "bash", Status: StatusPass, Output: "quiet-pass"},
			{Kind: "bash", Status: StatusInconclusive, Detail: "inconclusive: a command the step needs was not found (bash exit 127)", Output: "./run.sh: line 2: tool: command not found"},
		},
	}}
}
