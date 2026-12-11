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
		WriteFormalLines(w, r)
		if r.Status != StatusFail && r.Status != StatusSkipped && r.Status != StatusInconclusive {
			continue
		}
		// The failure detail or the inconclusive reason.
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
	_, _ = fmt.Fprintf(w, "Total: %d scenario(s) — %d pass, %d fail, %d skipped, %d no-steps%s\n",
		len(reports), counts[StatusPass], counts[StatusFail], counts[StatusSkipped], counts[StatusNoSteps], TotalsSuffix(counts))
}

// TotalsSuffix is the end of the totals line: the inconclusive and not-run
// counts, each shown only when non-zero, so a run with neither prints the
// same totals line as before they existed.
func TotalsSuffix(counts map[string]int) string {
	suffix := ""
	if counts[StatusInconclusive] > 0 {
		suffix += fmt.Sprintf(", %d inconclusive", counts[StatusInconclusive])
	}
	if counts[StatusNotRun] > 0 {
		suffix += fmt.Sprintf(", %d not run", counts[StatusNotRun])
	}
	return suffix
}

// WriteFormalLines writes, under a scenario line, what its formal evidence is:
// model evidence is about the formal model, never the implementation;
// conformance evidence is testing on the inputs tried, never proof; a not-run
// scenario names its exclusion and whether its last recorded evidence is
// still current. An ordinary scenario gets no lines.
func WriteFormalLines(w io.Writer, r ScenarioReport) {
	if m := r.ModelEvidence; m != nil {
		line := fmt.Sprintf("model evidence: %s, result %s, %d linked declaration(s) — about the formal model, not the implementation",
			m.EvidenceClass, m.Result, len(m.Declarations))
		if st := m.Staleness; st != nil && st.StatementApproval == ApprovalReconfirm {
			line += approvalDetail(*st)
		}
		writeIndented(w, line)
	}
	if c := r.ConformanceEvidence; c != nil {
		writeIndented(w, fmt.Sprintf("conformance (%s): testing on %d input(s), seed %s, %d mismatch(es), result %s — not a proof",
			c.Method, c.Cases, c.Seed, c.Mismatches, c.Result))
	}
	if r.Status != StatusNotRun {
		return
	}
	writeIndented(w, r.Detail)
	for _, p := range r.PriorEvidence {
		commit := shortSHA(p.Commit)
		if p.GitDirty {
			commit += ", dirty"
		}
		line := fmt.Sprintf("last %s evidence (commit %s, %s, result %s): %s", p.Formal, commit, firstNonEmpty(p.EvidenceClass, "no class"), p.Result, p.Staleness.Status)
		writeIndented(w, line+approvalDetail(p.Staleness))
	}
}

// approvalDetail is what a staleness judgement adds to a formal evidence
// line: its reason, the input changes, and whether statement approval needs
// re-confirmation.
func approvalDetail(st FormalStaleness) string {
	var out string
	if st.Reason != "" {
		out += " — " + st.Reason
	}
	if len(st.Changes) > 0 {
		out += " — changed: " + strings.Join(st.Changes, ", ")
	}
	if st.StatementApproval == ApprovalReconfirm {
		out += " — statement approval: re-confirm"
	}
	return out
}

// shortSHA abbreviates a commit for the human report ("unknown" when empty).
func shortSHA(sha string) string {
	switch {
	case sha == "":
		return "unknown"
	case len(sha) > 12:
		return sha[:12]
	default:
		return sha
	}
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
