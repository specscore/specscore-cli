package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/specscore/specscore-cli/internal/rehearse/runner"
	"github.com/specscore/specscore-cli/pkg/exitcode"
)

// recordRequirementDigestsFn is a seam over runner.RecordRequirementDigests.
var recordRequirementDigestsFn = runner.RecordRequirementDigests

// rehearseRequirementDigestsCommand returns the "rehearse requirement-digests"
// subcommand: it records, in a Lean approval record, the digest of the text of
// each REQ or AC an approved declaration formalizes, the baseline Rehearse
// judges requirement text against. Feature: cli/rehearse/formal-evidence
// (specscore/specscore-cli#266).
func rehearseRequirementDigestsCommand() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "requirement-digests <approvals-file>",
		Short: "Record the linked REQ/AC text in a formal approval record, for review and commit",
		Long: `Add to each declaration of a Lean approval record (formal-approvals.json, written
by specscore-lean-check --write-approvals) the digest of the text of each REQ or
AC its formalizes links name, resolved as Rehearse resolves them. It records the
current text for a person to review and commit with the record; it approves
nothing. A Rehearse run compares the text with the committed digests: a wording
change, or a record without them, shows statement approval as reconfirm.
Values are kept as written; the file is laid out again (indented, keys sorted).

--write-approvals rewrites the record without the digests: run this command
again after it. A link that does not resolve is never recorded: the command
names it, writes nothing and exits 3.`,
		Example: `  specscore rehearse requirement-digests specs/credits/formal/formal-approvals.json`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRehearseRequirementDigests(args[0], project, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&project, "project-path", "", "the formal project's path from the repository root (default: the approval record's directory)")
	return cmd
}

// runRehearseRequirementDigests is the testable body of
// `rehearse requirement-digests`.
func runRehearseRequirementDigests(file, project string, out io.Writer) error {
	unresolved, err := recordRequirementDigestsFn(file, project)
	if err != nil {
		return exitcode.InvalidArgsErrorf("%v", err)
	}
	if len(unresolved) > 0 {
		return exitcode.NotFoundErrorf("these links do not resolve to a REQ or AC; nothing was written:\n  %s", strings.Join(unresolved, "\n  "))
	}
	_, _ = fmt.Fprintf(out, "recorded the requirement text digests in %s; review the change and commit it\n", file)
	return nil
}
