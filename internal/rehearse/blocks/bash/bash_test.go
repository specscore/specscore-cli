package bash_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
	"github.com/specscore/specscore-cli/internal/rehearse/blocks/bash"
)

func TestKind(t *testing.T) {
	if got := bash.New().Kind(); got != "bash" {
		t.Fatalf("Kind() = %q, want bash", got)
	}
}

func TestRun_PassCapturesOutput(t *testing.T) {
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: "echo hello; echo oops >&2"})
	if res.Status != blocks.StatusPass {
		t.Fatalf("status = %q, want pass (detail: %s)", res.Status, res.Detail)
	}
	if res.Detail != "" {
		t.Errorf("pass carries detail %q", res.Detail)
	}
	if !strings.Contains(res.Output, "hello") || !strings.Contains(res.Output, "oops") {
		t.Errorf("combined stdout/stderr not captured: %q", res.Output)
	}
}

func TestRun_NonZeroExitFails(t *testing.T) {
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: "echo before; exit 3"})
	if res.Status != blocks.StatusFail {
		t.Fatalf("status = %q, want fail", res.Status)
	}
	if !strings.Contains(res.Detail, "exit status 3") {
		t.Errorf("detail lacks the exit status: %q", res.Detail)
	}
	if !strings.Contains(res.Output, "before") {
		t.Errorf("output before the failure not captured: %q", res.Output)
	}
}

func TestRun_PipefailAndErrexitApply(t *testing.T) {
	// Without pipefail this pipeline exits 0; with -o pipefail it must fail.
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: "false | true"})
	if res.Status != blocks.StatusFail {
		t.Fatalf("pipefail not in effect: status = %q", res.Status)
	}
}

func TestRun_RunsInWorkDir(t *testing.T) {
	dir := t.TempDir()
	res := bash.New().Run(blocks.StepCtx{WorkDir: dir, Body: "touch marker"})
	if res.Status != blocks.StatusPass {
		t.Fatalf("status = %q, want pass (detail: %s)", res.Status, res.Detail)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker")); err != nil {
		t.Errorf("step did not run in WorkDir: %v", err)
	}
}

func TestRun_CapturesFromRehearseCapturesFile(t *testing.T) {
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: `
echo "uid=42" >> "$REHEARSE_CAPTURES"
echo "" >> "$REHEARSE_CAPTURES"
echo "url=http://x/?a=1&b=2" >> "$REHEARSE_CAPTURES"
`})
	if res.Status != blocks.StatusPass {
		t.Fatalf("status = %q, want pass (detail: %s)", res.Status, res.Detail)
	}
	want := []blocks.Capture{
		{Name: "uid", Value: "42"},
		// The value keeps everything after the first "=", verbatim.
		{Name: "url", Value: "http://x/?a=1&b=2"},
	}
	if !reflect.DeepEqual(res.Captures, want) {
		t.Errorf("captures = %v, want %v", res.Captures, want)
	}
}

func TestRun_NoCapturesWrittenMeansNoCaptures(t *testing.T) {
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: "true"})
	if res.Status != blocks.StatusPass {
		t.Fatalf("status = %q, want pass (detail: %s)", res.Status, res.Detail)
	}
	if len(res.Captures) != 0 {
		t.Errorf("captures = %v, want none", res.Captures)
	}
}

func TestRun_MalformedCaptureLineFails(t *testing.T) {
	for name, line := range map[string]string{
		"no equals sign": "just-a-word",
		"empty name":     "=value",
	} {
		t.Run(name, func(t *testing.T) {
			res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(),
				Body: `echo '` + line + `' >> "$REHEARSE_CAPTURES"`})
			if res.Status != blocks.StatusFail {
				t.Fatalf("status = %q, want fail", res.Status)
			}
			if !strings.Contains(res.Detail, "does not match `name=value`") || !strings.Contains(res.Detail, line) {
				t.Errorf("detail does not name the malformed line: %q", res.Detail)
			}
		})
	}
}

func TestRun_CapturesFileIsPerStepAndRemoved(t *testing.T) {
	dir := t.TempDir()
	exec := bash.New()
	if res := exec.Run(blocks.StepCtx{WorkDir: dir, Body: `echo "uid=42" >> "$REHEARSE_CAPTURES"`}); res.Status != blocks.StatusPass {
		t.Fatalf("first step: %q (detail: %s)", res.Status, res.Detail)
	}
	// The next step starts with a fresh file: no stale uid capture.
	res := exec.Run(blocks.StepCtx{WorkDir: dir, Body: `true`})
	if res.Status != blocks.StatusPass {
		t.Fatalf("second step: %q (detail: %s)", res.Status, res.Detail)
	}
	if len(res.Captures) != 0 {
		t.Errorf("stale captures leaked across steps: %v", res.Captures)
	}
	// And no captures files linger in the shared working dir after the steps.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading workdir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".rehearse-captures-") {
			t.Errorf("captures file left behind in workdir: %s", e.Name())
		}
	}
}

func TestRun_OutputTruncatedAt8KiB(t *testing.T) {
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: `head -c 10000 /dev/zero | tr '\0' 'x'`})
	if res.Status != blocks.StatusPass {
		t.Fatalf("status = %q, want pass (detail: %s)", res.Status, res.Detail)
	}
	if !strings.Contains(res.Output, "[step output truncated at 8 KiB]") {
		t.Error("oversized output lacks the truncation note")
	}
	if strings.Count(res.Output, "x") != blocks.MaxStepOutput {
		t.Errorf("kept %d bytes of payload, want %d", strings.Count(res.Output, "x"), blocks.MaxStepOutput)
	}
}

func TestRun_RepoRootEnvVar(t *testing.T) {
	resUnset := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: `test -z "${REHEARSE_REPO_ROOT:-}"`})
	if resUnset.Status != blocks.StatusPass {
		t.Fatalf("expected REHEARSE_REPO_ROOT unset when RepoRoot empty: %+v", resUnset)
	}
	repoRoot := t.TempDir()
	resSet := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), RepoRoot: repoRoot, Body: `test "$REHEARSE_REPO_ROOT" = "` + repoRoot + `"`})
	if resSet.Status != blocks.StatusPass {
		t.Fatalf("expected REHEARSE_REPO_ROOT=%q: %+v", repoRoot, resSet)
	}
}

// A command bash cannot find (exit 127) means the step could not run, not that
// the behavior under test is wrong: the step is inconclusive and names the
// missing command (REQ: bash-block).
func TestRun_MissingCommandIsInconclusive(t *testing.T) {
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: "echo before\nrehearse-no-such-tool --version\necho after"})
	if res.Status != blocks.StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive (detail: %s)", res.Status, res.Detail)
	}
	if !strings.Contains(res.Detail, `"rehearse-no-such-tool"`) || !strings.Contains(res.Detail, "exit 127") {
		t.Errorf("detail does not name the missing command: %q", res.Detail)
	}
	if !strings.Contains(res.Output, "before") || strings.Contains(res.Output, "after") {
		t.Errorf("errexit must stop at the missing command: %q", res.Output)
	}
}

// The missing command is named from whichever program reported it: a script
// the step runs prints "./run.sh: line 2: <cmd>: command not found". An
// earlier, tolerated miss of an optional tool does not take its place.
func TestRun_MissingCommandInNestedScriptIsNamed(t *testing.T) {
	body := "rehearse-optional-tool || true\nprintf '#!/usr/bin/env bash\\nrehearse-needed-tool\\n' > run.sh\nchmod +x run.sh\n./run.sh"
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: body})
	if res.Status != blocks.StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive (detail: %s)", res.Status, res.Detail)
	}
	if !strings.Contains(res.Detail, `"rehearse-needed-tool"`) {
		t.Errorf("detail must name the command that stopped the step: %q\n%s", res.Detail, res.Output)
	}
}

// A report with more prefix segments, from eval or a wrapper that labels its
// output, still names the command itself, not the prefix.
func TestRun_MissingCommandNameIsLastSegment(t *testing.T) {
	for _, tc := range []struct{ line, name string }{
		{"bash: eval: line 1: rehearse-tool: command not found", "rehearse-tool"},
		{"step 1: bash: line 2: rehearse-tool: command not found", "rehearse-tool"},
		{"bash: rehearse-tool: command not found", "rehearse-tool"},
		// A name may hold dots, dashes, underscores and slashes.
		{"bash: line 1: python3.12: command not found", "python3.12"},
		{"bash: line 1: ./run_step: command not found", "./run_step"},
		{"bash: line 1: /opt/x/bin/lake: command not found", "/opt/x/bin/lake"},
	} {
		body := "echo '" + tc.line + "' >&2\nexit 127"
		res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: body})
		if want := `the step needs "` + tc.name + `"`; !strings.Contains(res.Detail, want) {
			t.Errorf("%s: detail = %q, want it to contain %s", tc.line, res.Detail, want)
		}
	}
}

// A line that ends in ": command not found" but names no single command, such
// as prose or a blank name, is not taken as the missing command: the detail
// falls back to the generic one.
func TestRun_MissingCommandNameIsOneWord(t *testing.T) {
	for _, line := range []string{
		"tool: line 1: command not found",
		"wrapper: failed to run step: command not found",
		"bash:  : command not found",
	} {
		body := "echo '" + line + "' >&2\nexit 127"
		res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: body})
		if want := "a command the step needs was not found"; !strings.Contains(res.Detail, want) {
			t.Errorf("%s: detail = %q, want the generic %q", line, res.Detail, want)
		}
	}
}

// An exit 127 without bash's "command not found" line is still the
// command-not-found status: inconclusive, without a command name.
func TestRun_Exit127IsInconclusive(t *testing.T) {
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: "exit 127"})
	if res.Status != blocks.StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive", res.Status)
	}
	if !strings.Contains(res.Detail, "exit 127") || strings.Contains(res.Detail, `""`) {
		t.Errorf("detail = %q", res.Detail)
	}
}

// bash itself is the step's required binary.
func TestRun_MissingBashIsInconclusive(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	res := bash.New().Run(blocks.StepCtx{WorkDir: t.TempDir(), Body: "echo hi"})
	if res.Status != blocks.StatusInconclusive {
		t.Fatalf("status = %q, want inconclusive (detail: %s)", res.Status, res.Detail)
	}
	if !strings.Contains(res.Detail, `"bash"`) || !strings.Contains(res.Detail, "not on PATH") {
		t.Errorf("detail does not name bash: %q", res.Detail)
	}
}
