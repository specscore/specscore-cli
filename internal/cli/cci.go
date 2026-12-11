package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/specscore/specscore-cli/pkg/cci"
	"github.com/specscore/specscore-cli/pkg/exitcode"
)

var defaultCCILedgerPathFn = cci.DefaultLedgerPath

func cciCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cci",
		Short: "Inspect Content-Addressed Invocation (CCI) cache and BLK-06 ledger",
	}
	cmd.AddCommand(cciReportCommand())
	return cmd
}

func cciReportCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "report",
		Short: "Evaluate the BLK-06 5-predicate empirical gate over the CCI JSONL ledger",
		Args:  cobra.NoArgs,
		RunE:  runCCIReport,
	}
	cmd.Flags().String("ledger", "", "path to CCI JSONL ledger (default: WB_CCI_LEDGER or ~/.cache/specscore/cci/ledger.jsonl)")
	cmd.Flags().String("format", "text", "output format: text or json")
	cmd.Flags().Bool("include-test-entries", false, "include synthetic Go test-worktree entries instead of filtering them out")
	return cmd
}

func runCCIReport(cmd *cobra.Command, _ []string) error {
	ledgerFlag, _ := cmd.Flags().GetString("ledger")
	format, _ := cmd.Flags().GetString("format")
	includeTestEntries, _ := cmd.Flags().GetBool("include-test-entries")
	if format != "text" && format != "json" {
		return exitcode.InvalidArgsErrorf("invalid --format %q (must be text or json)", format)
	}

	ledgerPath, err := defaultCCILedgerPathFn(ledgerFlag)
	if err != nil {
		return exitcode.UnexpectedErrorf("resolving CCI ledger path: %v", err)
	}

	entries, err := cci.ReadLedger(ledgerPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return exitcode.InvalidStateErrorf("reading CCI ledger %s: %v", ledgerPath, err)
	}

	cfg := cci.DefaultBLK06Config()
	cfg.IncludeTestEntries = includeTestEntries
	rep := cci.EvaluateBLK06(entries, cfg)
	w := cmd.OutOrStdout()
	if format == "json" {
		if err := newJSONEnc(w).Encode(rep); err != nil {
			return exitcode.UnexpectedErrorf("encoding CCI report: %v", err)
		}
		return nil
	}

	status := "FAIL"
	if rep.Passed {
		status = "PASS"
	}
	_, _ = fmt.Fprintf(w, "CCI BLK-06 Report (%s)\n", ledgerPath)
	if rep.EntryCount == 0 {
		_, _ = fmt.Fprintf(w, "Status: %s (empty ledger: 0 entries)\n", status)
	} else {
		_, _ = fmt.Fprintf(w, "Status: %s (%d entries)\n", status, rep.EntryCount)
	}
	if rep.ExcludedTestEntries > 0 {
		_, _ = fmt.Fprintf(w, "Excluded: %d synthetic test-worktree entries\n", rep.ExcludedTestEntries)
	}
	for _, p := range rep.Predicates {
		mark := "FAIL"
		if p.Passed {
			mark = "PASS"
		}
		_, _ = fmt.Fprintf(w, "  [%s] %s: %s\n", mark, p.Name, p.Reason)
	}
	return nil
}
