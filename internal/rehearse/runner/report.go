package runner

import (
	"fmt"
	"io"
	"strings"
)

// RenderHuman writes the human report: one line per scenario — status, file
// path, Verifies AC ids, duration — plus a totals line (REQ: run-report).
// Failing and inconclusive scenarios additionally get their detail and the
// failing or inconclusive step's captured output as indented diagnostic lines
// (REQ: bash-block); a skipped scenario gets its warning.
func RenderHuman(w io.Writer, reports []ScenarioReport) {
	counts := map[string]int{}
	for _, r := range reports {
		counts[r.Status]++
		label := r.File
		if r.Case != "" {
			// One case of a nested suite — distinguish it by its `### When` branch.
			label += " › " + r.Case
		}
		_, _ = fmt.Fprintf(w, "%-8s  %s  [%s]  %dms\n",
			r.Status, label, strings.Join(r.Verifies, ", "), r.DurationMS)
		if r.Status != StatusFail && r.Status != StatusSkipped && r.Status != StatusInconclusive {
			continue
		}
		// Failure detail, skipped missing-binary warning, or inconclusive reason.
		writeIndented(w, r.Detail)
		if r.Status == StatusSkipped {
			continue
		}
		// Then what the failing or inconclusive step printed; an inconclusive
		// step's detail is the scenario's, already written.
		for _, s := range r.Steps {
			if s.Status != r.Status {
				continue
			}
			if s.Status == StatusFail {
				writeIndented(w, fmt.Sprintf("%s step: %s", s.Kind, s.Detail))
			}
			writeIndented(w, s.Output)
		}
	}
	incSuffix := ""
	if counts[StatusInconclusive] > 0 {
		incSuffix = fmt.Sprintf(", %d inconclusive", counts[StatusInconclusive])
	}
	_, _ = fmt.Fprintf(w, "Total: %d scenario(s) — %d pass, %d fail, %d skipped, %d no-steps%s\n",
		len(reports), counts[StatusPass], counts[StatusFail], counts[StatusSkipped], counts[StatusNoSteps], incSuffix)
}

// writeIndented writes each line of text indented as a diagnostic under a
// scenario line. Empty text writes nothing.
func writeIndented(w io.Writer, text string) {
	if text == "" {
		return
	}
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		_, _ = fmt.Fprintf(w, "    %s\n", line)
	}
}

// CountFailed returns how many scenarios failed (drives exit code 1,
// REQ: run-report).
func CountFailed(reports []ScenarioReport) int {
	failed := 0
	for _, r := range reports {
		if r.Status == StatusFail {
			failed++
		}
	}
	return failed
}

// CountInconclusive returns how many scenarios ended with StatusInconclusive.
func CountInconclusive(reports []ScenarioReport) int {
	inconclusive := 0
	for _, r := range reports {
		if r.Status == StatusInconclusive {
			inconclusive++
		}
	}
	return inconclusive
}
