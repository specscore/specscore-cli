// Package bash implements the ```bash rehearse step block: the block body
// runs via `bash -euo pipefail` in the scenario's working directory; a
// non-zero exit fails the step, except a missing binary — bash itself, or a
// command bash cannot find (exit 127) — which makes the step inconclusive
// (REQ: bash-block). The step captures context
// bag variables by appending `name=value` lines to the file at
// `$REHEARSE_CAPTURES` (REQ: context-bag).
package bash

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/specscore/specscore-cli/internal/rehearse/blocks"
)

// Test seams — package-level vars wrapping external functions.
var (
	createTempFn = os.CreateTemp
	readFileFn   = os.ReadFile
)

// Executor runs bash step blocks.
type Executor struct{}

// New returns the bash block executor.
func New() *Executor { return &Executor{} }

// Kind returns "bash".
func (*Executor) Kind() string { return "bash" }

// Run executes the block body via `bash -euo pipefail -c`, capturing
// combined stdout/stderr (truncated per blocks.Truncate). The step gets a
// fresh empty file at $REHEARSE_CAPTURES; the `name=value` lines it appends
// there become the step's captures (REQ: context-bag).
func (*Executor) Run(ctx blocks.StepCtx) blocks.StepResult {
	capturesFile, err := createTempFn(ctx.WorkDir, ".rehearse-captures-*")
	if err != nil {
		return fail("creating $REHEARSE_CAPTURES file: %v", err)
	}
	capturesPath := capturesFile.Name()
	_ = capturesFile.Close()
	defer func() { _ = os.Remove(capturesPath) }()

	cmd := exec.Command("bash", "-euo", "pipefail", "-c", ctx.Body)
	cmd.Dir = ctx.WorkDir
	env := append(os.Environ(), "REHEARSE_CAPTURES="+capturesPath)
	if ctx.RepoRoot != "" {
		env = append(env, "REHEARSE_REPO_ROOT="+ctx.RepoRoot)
	}
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	runErr := cmd.Run()
	res := blocks.StepResult{Status: blocks.StatusPass, Output: blocks.Truncate(out.String())}
	if detail, missing := missingCommand(runErr, out.String()); missing {
		res.Status = blocks.StatusInconclusive
		res.Detail = detail
		return res
	}
	if runErr != nil {
		res.Status = blocks.StatusFail
		res.Detail = fmt.Sprintf("bash step failed: %v", runErr)
		return res
	}
	captures, err := parseCaptures(capturesPath)
	if err != nil {
		res.Status = blocks.StatusFail
		res.Detail = fmt.Sprintf("bash step failed: %v", err)
		return res
	}
	res.Captures = captures
	return res
}

// commandNotFound matches a shell's report for a command it cannot find, from
// the step's own bash or from a script the step runs, such as
// "bash: line 2: lake: command not found" or
// "./run.sh: line 4: lake: command not found". The command is the last
// segment before ": command not found", whatever prefixes precede it, and is
// one word: a line whose last segment is prose or blank names no command.
var commandNotFound = regexp.MustCompile(`(?m)^[^:\n]+: (?:.*: )?([^\s:]+): command not found$`)

// missingCommand reports whether runErr means the step could not run because
// a binary it needs is missing: bash itself is not on PATH, or bash exited
// with 127, its "command not found" status. The detail names the binary when
// a shell reported it; with several, the last one is the command that stopped
// the step, and an earlier miss the step tolerated is not.
// specscore:implements https://specscore.org/github.com/specscore/specscore-cli/spec/features/cli/rehearse/run#req:bash-block
func missingCommand(runErr error, output string) (string, bool) {
	if errors.Is(runErr, exec.ErrNotFound) {
		return `inconclusive: the step needs "bash", which is not on PATH`, true
	}
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != 127 {
		return "", false
	}
	matches := commandNotFound.FindAllStringSubmatch(output, -1)
	if len(matches) == 0 {
		return "inconclusive: a command the step needs was not found (bash exit 127)", true
	}
	return fmt.Sprintf("inconclusive: the step needs %q, which is not on PATH (bash exit 127)", matches[len(matches)-1][1]), true
}

// parseCaptures reads the step's $REHEARSE_CAPTURES file: one `name=value`
// line per capture, blank lines ignored. Any other line is an error so a
// malformed capture fails loudly instead of silently dropping a variable.
func parseCaptures(path string) ([]blocks.Capture, error) {
	data, err := readFileFn(path)
	if err != nil {
		return nil, fmt.Errorf("reading $REHEARSE_CAPTURES file: %v", err)
	}
	var captures []blocks.Capture
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, fmt.Errorf("$REHEARSE_CAPTURES line %q does not match `name=value`", line)
		}
		captures = append(captures, blocks.Capture{Name: name, Value: value})
	}
	return captures, nil
}

// fail builds a failing StepResult with a formatted diagnostic.
func fail(format string, args ...any) blocks.StepResult {
	return blocks.StepResult{Status: blocks.StatusFail, Detail: fmt.Sprintf("bash step failed: "+format, args...)}
}
