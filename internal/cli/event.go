package cli

import (
	"context"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/specscore/specscore-cli/pkg/event"
	"github.com/specscore/specscore-cli/pkg/exitcode"
	"github.com/specscore/specscore-cli/pkg/gitremote"
	"github.com/spf13/cobra"
)

// eventCommand returns the "event" command group — emits SpecsCore events
// onto the JSONL bus and (in later tasks) dispatches them to configured
// subscribers. See spec/features/cli/event/README.md.
func eventCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "event",
		Short: "Event emission — append SpecsCore events to .specscore/events.jsonl",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(eventEmitCommand())
	cmd.AddCommand(eventMergeCommand())
	cmd.AddCommand(eventMergeDriverCommand())
	cmd.AddCommand(eventReplayCommand())
	cmd.AddCommand(eventReconcileCommand())
	cmd.AddCommand(eventCheckCommand())
	return cmd
}

// eventMergeDriverCommand returns `event merge-driver` — a git custom merge
// driver (gitattributes(5) "Defining a custom merge driver") for the JSONL
// event ledger. It is not meant to be run by hand; git invokes it with the
// %O %A %B placeholders substituted by `merge.specscore-events.driver`,
// which `specscore merge-driver install` writes for you. See
// docs/merge-drivers.md.
func eventMergeDriverCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "merge-driver <base> <ours> <theirs>",
		Short: "Git custom merge driver for the JSONL event ledger (see `specscore merge-driver install`)",
		Long: `Implements the 3-argument contract a git custom merge driver command is
invoked with (the %O %A %B placeholders of a merge.<name>.driver config
entry — gitattributes(5)). <ours> (%A) is rewritten in place with the merged
ledger; when this command exits 0 that rewritten file IS what git keeps as
the merge result. <base> (%O) and <theirs> (%B) are read only.

Because the event ledger is an immutable, append-only JSONL log keyed by
event UUID, the merge is a deterministic union — the same algorithm as
'specscore event merge': <ours> keeps its exact bytes and order, and every
event present only in <theirs> is appended afterward in UUID order. The
result does not depend on which side git labeled "ours" vs "theirs", nor on
<base>, which this command accepts for the driver contract but does not need
to read.

A repeated event UUID is accepted only when its canonical content is
byte-identical on both sides (the ordinary case: the same emission reached
both branches, e.g. via a shared dependency or a rerun). When the same UUID
carries DIFFERENT content on the two sides, that is not a legitimate
concurrent append — it means one side's ledger was hand-edited or rewritten
after the fact — so the driver refuses to guess, leaves <ours> untouched,
and exits non-zero so git reports a normal merge conflict on the file for a
human to resolve. Nothing is ever silently dropped or overwritten.

Install once per repository with:

    specscore merge-driver install

Docs: docs/merge-drivers.md`,
		Args:          cobra.ExactArgs(3),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runEventMergeDriver,
	}
	return cmd
}

func runEventMergeDriver(cmd *cobra.Command, args []string) error {
	// args[0] is %O (base) — accepted for the git merge-driver contract but
	// not read: the union merge below is computed entirely from %A and %B.
	ours, theirs := args[1], args[2]
	result, err := event.MergeLedgersWithOptions(ours, []string{theirs}, event.MergeOptions{})
	if err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "specscore event merge-driver: %v\n", err)
		return exitcode.ConflictErrorf("event ledger merge conflict: %v", err)
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "target=%s existing=%d added=%d skipped=%d\n", ours, result.Existing, result.Added, result.Skipped)
	return nil
}

func eventMergeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "merge <source-ledger> [source-ledger...]",
		Short: "Union branch JSONL ledgers into the configured event ledger",
		Long: `Validates and unions one or more branch event ledgers into the
project's configured JSONL event ledger. Existing target bytes and order are
preserved; source-only events are appended in UUID order. Identical duplicate
UUIDs are accepted, while conflicting content, malformed records, ambiguous
paths, and failed publication abort without changing the target.

Use --dry-run to validate and preview the planned append without writing.
Relative source paths resolve from the current directory. The target is taken
from the project's events: configuration (or the default .specscore/events.jsonl).

Docs: docs/events.md#merging-branch-ledgers`,
		Args:          cobra.MinimumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runEventMerge,
	}
	cmd.Flags().String("project", "", "project root (autodetected from current directory if omitted)")
	cmd.Flags().Bool("dry-run", false, "validate and report changes without writing")
	return cmd
}

func runEventMerge(cmd *cobra.Command, sources []string) error {
	projectFlag, _ := cmd.Flags().GetString("project")
	projectRoot, err := resolveEventProjectRoot(projectFlag)
	if err != nil {
		return err
	}
	target, err := event.ConfiguredLedgerPath(projectRoot)
	if err != nil {
		return exitcode.InvalidArgsErrorf("event ledger configuration: %v", err)
	}
	resolvedSources := make([]string, 0, len(sources))
	for _, source := range sources {
		if filepath.IsAbs(source) {
			resolvedSources = append(resolvedSources, source)
			continue
		}
		resolved, absErr := filepathAbsFn(source)
		if absErr != nil {
			return exitcode.InvalidArgsErrorf("resolving source ledger %q: %v", source, absErr)
		}
		resolvedSources = append(resolvedSources, resolved)
	}
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	result, err := event.MergeLedgersWithOptions(target, resolvedSources, event.MergeOptions{DryRun: dryRun})
	if err != nil {
		if event.IsMergeInputError(err) {
			return exitcode.InvalidArgsErrorf("merging event ledgers: %v", err)
		}
		return exitcode.UnexpectedErrorf("publishing merged event ledger: %v", err)
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "target=%s existing=%d added=%d skipped=%d dry_run=%t\n", target, result.Existing, result.Added, result.Skipped, dryRun)
	return nil
}

func resolveEventProjectRoot(projectFlag string) (string, error) {
	var start string
	if projectFlag != "" {
		abs, err := filepathAbsFn(projectFlag)
		if err != nil {
			return "", exitcode.InvalidArgsErrorf("resolving --project path: %v", err)
		}
		start = abs
	} else {
		var err error
		start, err = osGetwdFn()
		if err != nil {
			return "", exitcode.UnexpectedErrorf("cannot determine working directory: %v", err)
		}
	}
	return findRepoConfigRoot(start)
}

// eventCheckCommand returns `event check` — a ledger-monotonicity gate.
// See spec/features/cli/event/check/README.md and the lesson
// an-append-only-ledger-merge-must-prove-the-result-is-not-shorter-than-either-parent
// (recorded 2026-09-09 after a bad merge silently emptied a repo's
// .specscore/events.jsonl and CI stayed green).
func eventCheckCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check --base <git-ref>",
		Short: "Fail if the working-tree event ledger is missing any event present at --base",
		Long: `Compares the set of event UUIDs in the project's configured JSONL event
ledger AS IT EXISTS IN THE WORKING TREE against the set present in that
same file at <base> (read via "git show <base>:<repo-relative-ledger-path>").

The event ledger is an immutable, append-only, UUID-keyed log — see
'specscore event merge' and 'specscore event merge-driver'. This command
proves that invariant held across whatever produced the current working
tree (a merge, a rebase, a hand edit): every event UUID present at <base>
must still be present now. When one or more are missing, this command
exits non-zero and prints each missing UUID, one per line, to stderr —
easy to grep or feed to further tooling.

A <base> that does not resolve to a commit is an invalid-argument error
(exit 2). A ledger that does not exist yet at <base> (e.g. the file was
created after that revision) is treated as zero base UUIDs, not an error
— there is nothing at <base> to have lost.

This command only checks; it does not merge, repair, or modify anything.

Docs: spec/features/cli/event/check/README.md`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runEventCheck,
	}
	cmd.Flags().String("project", "", "project root (autodetected from current directory if omitted)")
	cmd.Flags().String("base", "", "git ref to compare the working-tree ledger against (required)")
	return cmd
}

// gitVerifyCommitFn resolves ref to a commit inside the git repository
// rooted at repoRoot, returning a non-nil error when ref does not name a
// valid commit-ish. It is the sole source of "--base does not resolve"
// errors: everything downstream (gitShowAtRefFn) assumes ref is already
// known-good, so a failure there is attributed to the ledger path instead,
// never to the ref. A package-level var so tests can stub it.
var gitVerifyCommitFn = func(repoRoot, ref string) error {
	cmd := exec.Command("git", "-C", repoRoot, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("not a valid commit-ish")
	}
	return nil
}

// gitShowAtRefFn returns the bytes of the file at relPath as it existed at
// ref (already verified by gitVerifyCommitFn), in the git repository rooted
// at repoRoot. A missing path at that ref — the ordinary "the ledger did not
// exist yet at base" case — is reported as (nil, nil), never an error;
// `git show`'s own "does not exist in" / "exists on disk, but not in"
// messages are how git spells that case, and are the only stderr text this
// treats as non-fatal. Any other failure (a corrupt object, an unreadable
// repository, etc.) is returned as an error. A package-level var so tests
// can stub it.
var gitShowAtRefFn = func(repoRoot, ref, relPath string) ([]byte, error) {
	cmd := exec.Command("git", "-C", repoRoot, "show", ref+":"+relPath)
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			stderr = string(exitErr.Stderr)
		}
		if strings.Contains(stderr, "does not exist in") || strings.Contains(stderr, "exists on disk, but not in") {
			return nil, nil
		}
		return nil, fmt.Errorf("git show %s:%s: %w: %s", ref, relPath, err, strings.TrimSpace(stderr))
	}
	return out, nil
}

func runEventCheck(cmd *cobra.Command, _ []string) error {
	base, _ := cmd.Flags().GetString("base")
	if strings.TrimSpace(base) == "" {
		return exitcode.InvalidArgsError("--base is required")
	}
	projectFlag, _ := cmd.Flags().GetString("project")
	projectRoot, err := resolveEventProjectRoot(projectFlag)
	if err != nil {
		return err
	}
	// Canonicalize projectRoot BEFORE deriving the ledger path from it.
	// `git rev-parse --show-toplevel` (gitremote.TopLevel, below) always
	// resolves symlinks; on macOS /tmp is itself a symlink to /private/tmp,
	// so an un-resolved projectRoot (e.g. from a test using t.TempDir())
	// makes the later filepath.Rel(repoRoot, ledgerPath) walk "outside" the
	// repo (a run of ".." segments) even though both paths name the same
	// file. See pkg/lint/decision_immutability.go's identical gotcha.
	if resolved, evalErr := filepath.EvalSymlinks(projectRoot); evalErr == nil {
		projectRoot = resolved
	}
	ledgerPath, err := event.ConfiguredLedgerPath(projectRoot)
	if err != nil {
		return exitcode.InvalidArgsErrorf("event ledger configuration: %v", err)
	}
	// gitTopLevelFn (defined in mergedriver.go, shared across this package's
	// event/merge-driver commands) rather than calling gitremote.TopLevel
	// directly, so tests can stub it the same way TestMergeDriverInstall_*
	// does instead of requiring a real git repository for every case.
	repoRoot, err := gitTopLevelFn(projectRoot)
	if err != nil {
		return exitcode.UnexpectedErrorf("resolving git repository root from %s: %v", projectRoot, err)
	}
	// filepath.Rel on two already-absolute, already-Clean paths practically
	// never errors on its own (see the many `rel, _ := filepath.Rel(...)`
	// call sites elsewhere in this package) — what actually needs guarding
	// against is the configured ledger living outside repoRoot entirely
	// (e.g. an events.jsonl path configured as an absolute path in a
	// different tree), which `git show <ref>:<relLedgerPath>` cannot express
	// at all. Mirrors mergedriver.go's identical guard for the same
	// misconfiguration.
	relLedgerPath, relErr := filepath.Rel(repoRoot, ledgerPath)
	if relErr != nil || relLedgerPath == ".." || strings.HasPrefix(relLedgerPath, ".."+string(filepath.Separator)) {
		return exitcode.InvalidStateErrorf("configured event ledger %s is outside the git repository at %s", ledgerPath, repoRoot)
	}

	if err := gitVerifyCommitFn(repoRoot, base); err != nil {
		return exitcode.InvalidArgsErrorf("--base %q does not resolve to a commit in %s: %v", base, repoRoot, err)
	}
	baseData, err := gitShowAtRefFn(repoRoot, base, relLedgerPath)
	if err != nil {
		return exitcode.UnexpectedErrorf("reading event ledger %s at %s: %v", relLedgerPath, base, err)
	}
	baseUUIDs, err := event.LedgerUUIDs(baseData, base+":"+relLedgerPath)
	if err != nil {
		return exitcode.UnexpectedErrorf("parsing event ledger %s at %s: %v", relLedgerPath, base, err)
	}

	workingData, err := os.ReadFile(ledgerPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return exitcode.UnexpectedErrorf("reading working-tree event ledger %s: %v", ledgerPath, err)
	}
	workingUUIDs, err := event.LedgerUUIDs(workingData, ledgerPath)
	if err != nil {
		return exitcode.UnexpectedErrorf("parsing working-tree event ledger %s: %v", ledgerPath, err)
	}

	missing := event.MissingUUIDs(baseUUIDs, workingUUIDs)
	if len(missing) == 0 {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "ok: working-tree event ledger %s retains all %d event(s) present at %s\n", ledgerPath, len(baseUUIDs), base)
		return nil
	}
	for _, id := range missing {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), id)
	}
	return exitcode.InvalidStateErrorf("event ledger %s is missing %d of %d event(s) present at %s (UUIDs listed above); the ledger must be append-only", ledgerPath, len(missing), len(baseUUIDs), base)
}

func eventReplayCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "replay", Short: "Replay pending durable subscriber deliveries", Long: "Reconstructs pending delivery from the immutable committed ledger, then replays only the named subscriber's unacknowledged entries in ledger timestamp/UUID order. --from starts inclusively at a committed event and remains valid after that event is acknowledged. Success for one sink never acknowledges another. Delivery is at-least-once, so subscribers must deduplicate the event UUID. Interrupted prepared records remain visible for explicit reconciliation. Docs: docs/agent-lessons.md#durable-event-delivery", Args: cobra.NoArgs, SilenceUsage: true, SilenceErrors: true, RunE: runEventReplay}
	cmd.Flags().String("subscriber", "", "stable subscriber name (required)")
	cmd.Flags().String("from", "", "inclusive committed event UUID cursor")
	cmd.Flags().Int("limit", 0, "maximum pending entries to attempt (0 is all)")
	return cmd
}
func runEventReplay(cmd *cobra.Command, _ []string) error {
	return runEventReplayWithDeps(cmd, defaultEventCLIDeps())
}

type eventCLIOutbox interface {
	Replay(context.Context, []event.Subscriber, string, int) (event.ReplayResult, error)
	ReplayFrom(context.Context, []event.Subscriber, string, string, int) (event.ReplayResult, error)
	Prepared() ([]event.PreparedRecord, error)
	Commit(string) error
	Abort(string) error
	Enqueue(event.Event, []event.Subscriber) error
}

type eventCLIDeps struct {
	getwd     func() (string, error)
	findRoot  func(string) (string, error)
	load      func(string) ([]event.Subscriber, error)
	outboxFor func(string) eventCLIOutbox
}

func defaultEventCLIDeps() eventCLIDeps {
	return eventCLIDeps{osGetwdFn, findRepoConfigRoot, event.LoadSubscribers, func(root string) eventCLIOutbox { return event.NewOutbox(root) }}
}

func runEventReplayWithDeps(cmd *cobra.Command, deps eventCLIDeps) error {
	name, _ := cmd.Flags().GetString("subscriber")
	if name == "" {
		return exitcode.InvalidArgsError("--subscriber is required")
	}
	limit, _ := cmd.Flags().GetInt("limit")
	if limit < 0 {
		return exitcode.InvalidArgsError("--limit must be >= 0")
	}
	from, _ := cmd.Flags().GetString("from")
	if from != "" {
		if _, err := uuid.Parse(from); err != nil {
			return exitcode.InvalidArgsErrorf("--from must be a valid event UUID: %v", err)
		}
	}
	start, err := deps.getwd()
	if err != nil {
		return exitcode.UnexpectedErrorf("getwd: %v", err)
	}
	root, err := deps.findRoot(start)
	if err != nil {
		return err
	}
	subs, err := deps.load(root)
	if err != nil {
		return exitcode.InvalidArgsErrorf("%v", err)
	}
	r, err := deps.outboxFor(root).ReplayFrom(cmd.Context(), subs, name, from, limit)
	if err != nil {
		return exitcode.UnexpectedErrorf("replaying outbox: %v", err)
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "delivered=%d failed=%d pending=%d prepared=%d\n", r.Delivered, len(r.Failed), r.Pending, len(r.Prepared))
	for _, prepared := range r.Prepared {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "prepared event requires reconciliation: id=%s name=%s artifact=%s artifact_exists=%t; inspect it, then run `specscore event reconcile %s --decision commit|abort` for a confirmation token\n", prepared.EventUUID, prepared.EventName, prepared.ArtifactPath, prepared.ArtifactExists, prepared.EventUUID)
	}
	if len(r.Failed) > 0 {
		return exitcode.UnexpectedErrorf("%d delivery attempt(s) remain pending", len(r.Failed))
	}
	return nil
}

func eventReconcileCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "reconcile <event-uuid>",
		Short:         "Resolve an interrupted prepared event after inspecting artifact evidence",
		Long:          "Previews the immutable event and whether its repository-relative artifact path exists. Commit makes every recorded subscriber delivery pending; abort retains an auditable non-deliverable record. The exact preview token is required, so reconciliation is never inferred from path existence alone. Docs: docs/agent-lessons.md#durable-event-delivery",
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runEventReconcile,
	}
	cmd.Flags().String("decision", "", "reconciliation decision: commit or abort (required)")
	cmd.Flags().String("confirm", "", "exact confirmation token from the preview")
	return cmd
}

func runEventReconcile(cmd *cobra.Command, args []string) error {
	return runEventReconcileWithDeps(cmd, args, defaultEventCLIDeps())
}

func runEventReconcileWithDeps(cmd *cobra.Command, args []string, deps eventCLIDeps) error {
	decision, _ := cmd.Flags().GetString("decision")
	if decision != "commit" && decision != "abort" {
		return exitcode.InvalidArgsError("--decision must be commit or abort")
	}
	start, err := deps.getwd()
	if err != nil {
		return exitcode.UnexpectedErrorf("getwd: %v", err)
	}
	root, err := deps.findRoot(start)
	if err != nil {
		return err
	}
	outbox := deps.outboxFor(root)
	prepared, err := outbox.Prepared()
	if err != nil {
		return exitcode.UnexpectedErrorf("inspecting prepared events: %v", err)
	}
	var target *event.PreparedRecord
	for i := range prepared {
		if prepared[i].EventUUID == args[0] {
			target = &prepared[i]
			break
		}
	}
	if target == nil {
		return exitcode.NotFoundErrorf("prepared event not found: %s", args[0])
	}
	token := event.ReconciliationToken(*target, decision)
	confirm, _ := cmd.Flags().GetString("confirm")
	if confirm != token {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "preview: event=%s name=%s artifact=%s artifact_exists=%t decision=%s\nconfirmation-token: %s\n", target.EventUUID, target.EventName, target.ArtifactPath, target.ArtifactExists, decision, token)
		return exitcode.InvalidArgsError("reconciliation requires the exact --confirm token from this preview")
	}
	if decision == "commit" {
		err = outbox.Commit(target.EventUUID)
	} else {
		err = outbox.Abort(target.EventUUID)
	}
	if err != nil {
		return exitcode.UnexpectedErrorf("reconciling prepared event: %v", err)
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", target.EventUUID, decision)
	return nil
}

// eventEmitCommand returns `specscore event emit` — the user-facing emission
// verb. See spec/features/cli/event/emit/README.md.
//
// This task wires only the seven REQ:envelope-flags and cobra plumbing
// (help text, required-flag enforcement, no-positional-args). Payload
// reading (REQ:payload-input-modes), envelope auto-fill, and dispatch
// land in subsequent tasks.
func eventEmitCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "emit",
		Short: "Emit a SpecsCore event",
		Long: `Emits a SpecsCore event by constructing an envelope from the supplied
flags and dispatching it to configured subscribers (per spec/features/
cli/event/README.md).

The envelope's stable fields come from the seven flags below. Bookkeeping
fields (version, uuid, timestamp, artifact.revision) are auto-filled when
not supplied. The payload bytes are read via one of three input modes
(--payload-json, --payload-file, or stdin).

Every valid event is first committed to the durable generic outbox with the
complete subscriber set, then replayed independently per subscriber. Delivery
is at-least-once and event UUID is the subscriber idempotency key.

The verb accepts flag-form input only; positional arguments are rejected
to keep the call shape stable across shells.

Docs: https://specscore.org/event-emit
`,
		Args: cobra.NoArgs,
		RunE: runEventEmit,
	}

	// REQ:envelope-flags — the seven envelope flags.
	// Required-flag enforcement is handled manually in RunE so that the
	// error path maps to exitcode.InvalidArgs (exit 2) per the AC, rather
	// than cobra's default exit-1 "required flag(s) not set" path. The
	// stderr message names both the flag and the envelope field it
	// supplies (per REQ:envelope-flags last paragraph).
	cmd.Flags().String("name", "", "event name (e.g. idea.drafted); supplies envelope field `name` (required)")
	cmd.Flags().String("actor-kind", "", "one of skill|user|external; supplies envelope field `actor.kind` (required)")
	cmd.Flags().String("actor-id", "", "actor identifier; supplies envelope field `actor.id` (required)")
	cmd.Flags().String("artifact-type", "", "one of idea|feature|plan|task|lesson|idea-seed|consilium-review; supplies envelope field `artifact.type` (required)")
	cmd.Flags().String("artifact-id", "", "artifact slug or id; supplies envelope field `artifact.id` (required)")
	cmd.Flags().String("artifact-path", "", "repo-relative path to the artifact; supplies envelope field `artifact.path` (required)")
	cmd.Flags().String("artifact-revision", "", "git SHA or the literal `uncommitted`; supplies envelope field `artifact.revision` (optional; overrides auto-fill)")

	// REQ:payload-input-modes — the two payload-source flags. Both are
	// optional in the cobra wiring; mode arbitration (at most one of the
	// two; stdin only when neither is set) lands in Task 5.
	cmd.Flags().String("payload-json", "", "inline JSON payload; the flag value IS the envelope `payload` bytes")
	cmd.Flags().String("payload-file", "", "path to a file containing the JSON payload (relative paths resolve against the project root)")

	return cmd
}

// resolvePayload returns the payload bytes for the envelope, using the
// first non-empty source in priority order: --payload-json flag value,
// --payload-file contents, then stdin to EOF.
//
// This task (4) covers the three happy-path ACs only. Mode conflicts
// (--payload-json AND --payload-file both set), TTY-stdin rejection,
// and JSON-parse validation land in Task 5 — so this function does
// NOT inspect the bytes nor detect mutually-exclusive flag usage.
//
// File-path resolution: relative --payload-file paths join against
// projectRoot; absolute paths are used verbatim.
func resolvePayload(payloadJSON, payloadFile string, stdin io.Reader, projectRoot string) (jsonv1.RawMessage, error) {
	if payloadJSON != "" {
		return jsonv1.RawMessage(payloadJSON), nil
	}
	if payloadFile != "" {
		path := payloadFile
		if !filepath.IsAbs(path) {
			path = filepath.Join(projectRoot, path)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return jsonv1.RawMessage(b), nil
	}
	b, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}
	return jsonv1.RawMessage(b), nil
}

// payloadModesHint is the canonical human-readable enumeration of the
// three accepted payload input modes; every exit-2 error in the payload
// arbitration path references it so callers see a consistent menu.
const payloadModesHint = "accepted payload input modes: --payload-json <bytes>, --payload-file <path>, or piped stdin"

// arbitratePayloadMode rejects ambiguous or unsupplied payload sources
// per cli/event/emit#ac:payload-mode-conflict-fails-2 and #ac:payload-
// tty-stdin-fails-2. Caller passes the two flag values plus two stdin
// state bits (TTY? has-data?) probed BEFORE any stdin read so that the
// verb never blocks on an unintended keyboard read.
//
// Returns nil when exactly one of {--payload-json, --payload-file, piped
// stdin} is the intended source.
func arbitratePayloadMode(payloadJSON, payloadFile string, stdinIsTTY bool, stdinHasData bool) error {
	_ = stdinHasData // reserved for future "flag-set-and-stdin-also-piped" rejection
	if payloadJSON != "" && payloadFile != "" {
		return exitcode.InvalidArgsErrorf(
			"cannot use --payload-json and --payload-file together; %s",
			payloadModesHint)
	}
	if payloadJSON == "" && payloadFile == "" && stdinIsTTY {
		return exitcode.InvalidArgsErrorf(
			"no payload supplied and stdin is a TTY (refusing to block on keyboard input); %s",
			payloadModesHint)
	}
	return nil
}

// validatePayloadJSON parses the resolved payload bytes and returns an
// exit-2 error when the bytes are not a JSON object (per the parent
// Feature's REQ:envelope-validation). The inputMode string (e.g.
// `--payload-json`, `--payload-file /tmp/p.json`, or `stdin`) is woven
// into the error so the user knows which source produced the bad bytes.
// Covers cli/event/emit#ac:payload-bad-json-fails-2.
func validatePayloadJSON(payload jsonv1.RawMessage, inputMode string) error {
	// Decode as the most permissive type (interface{}) first so the error
	// message carries Go's standard json parse description; then assert
	// the top-level value is a JSON object (map).
	var v any
	if err := jsonv2.Unmarshal(payload, &v, jsonv1.DefaultOptionsV1()); err != nil {
		return exitcode.InvalidArgsErrorf(
			"payload from %s is not valid JSON: %v",
			inputMode, err)
	}
	if _, ok := v.(map[string]any); !ok {
		return exitcode.InvalidArgsErrorf(
			"payload from %s is not a JSON object (got %T)",
			inputMode, v)
	}
	return nil
}

// stdinIsTTY reports whether os.Stdin is connected to a terminal (i.e.
// a character device). The check uses os.Stat rather than peeking bytes
// because a peek would consume input destined for the stdin reader path.
//
// Per the os package docs: a TTY has ModeCharDevice set; a pipe has
// ModeNamedPipe set (or neither flag, but never ModeCharDevice).
// stdinStatFn is a testable indirection for os.Stdin.Stat.
var stdinStatFn = func() (os.FileInfo, error) { return os.Stdin.Stat() }

func stdinIsTTY() bool {
	stat, err := stdinStatFn()
	if err != nil {
		return false
	}
	return (stat.Mode() & os.ModeCharDevice) != 0
}

// envelopeRequiredFlag pairs a CLI flag with the envelope field it supplies,
// so the missing-required error message names both per REQ:envelope-flags.
type envelopeRequiredFlag struct {
	flag  string // e.g. "name"
	field string // e.g. "name" or "actor.kind"
}

var envelopeRequiredFlags = []envelopeRequiredFlag{
	{"name", "name"},
	{"actor-kind", "actor.kind"},
	{"actor-id", "actor.id"},
	{"artifact-type", "artifact.type"},
	{"artifact-id", "artifact.id"},
	{"artifact-path", "artifact.path"},
}

// autofillEnvelope populates the four bookkeeping fields of e that the
// caller is not required to supply: version, uuid, timestamp, and
// artifact.revision. Per cli/event/emit#ac:envelope-auto-fill-*:
//
//   - version is always 1.
//   - uuid is a fresh lowercase-hyphenated v4 (matches the AC regex).
//   - timestamp is time.Now().UTC() formatted RFC 3339 with the `Z`
//     suffix (Go's time.RFC3339 format yields `Z` for UTC times).
//   - artifact.revision is, in priority order: (1) the override
//     argument when non-empty, else (2) the output of `git rev-parse
//     HEAD` run from projectRoot, else (3) the literal string
//     "uncommitted" when git fails (no .git/, no commits, etc.).
//
// The function is intentionally pure-ish — it mutates only e and reads
// the filesystem only through gitremote.HeadSHA. End-to-end wiring
// (RunE → dispatch) lands in Task 6; this function is exercised
// directly by unit tests in this batch.
func autofillEnvelope(e *event.Event, projectRoot string, revisionOverride string) {
	e.Version = 1
	e.UUID = uuid.NewString()
	e.Timestamp = time.Now().UTC()

	switch {
	case revisionOverride != "":
		e.Artifact.Revision = revisionOverride
	default:
		sha, err := gitremote.HeadSHA(projectRoot)
		if err != nil {
			e.Artifact.Revision = "uncommitted"
		} else {
			e.Artifact.Revision = sha
		}
	}
}

// determineInputMode names the payload source for stderr/error messages so the
// user can tell which input produced bad bytes. Mirrors the priority order
// implemented in resolvePayload (flag > file > stdin).
func determineInputMode(payloadJSON, payloadFile string) string {
	switch {
	case payloadJSON != "":
		return "--payload-json"
	case payloadFile != "":
		return "--payload-file " + payloadFile
	default:
		return "stdin"
	}
}

func runEventEmit(cmd *cobra.Command, _ []string) error {
	return runEventEmitWithDeps(cmd, defaultEventCLIDeps())
}

func runEventEmitWithDeps(cmd *cobra.Command, deps eventCLIDeps) error {
	for _, rf := range envelopeRequiredFlags {
		v, _ := cmd.Flags().GetString(rf.flag)
		if v == "" {
			return exitcode.InvalidArgsErrorf(
				"missing required flag --%s (supplies envelope field `%s`)",
				rf.flag, rf.field)
		}
	}

	// Read flag values up front so the rest of the function reads as
	// straight-line composition of the helpers introduced in Tasks 3-5.
	flagName, _ := cmd.Flags().GetString("name")
	flagActorKind, _ := cmd.Flags().GetString("actor-kind")
	flagActorID, _ := cmd.Flags().GetString("actor-id")
	flagArtifactType, _ := cmd.Flags().GetString("artifact-type")
	flagArtifactID, _ := cmd.Flags().GetString("artifact-id")
	flagArtifactPath, _ := cmd.Flags().GetString("artifact-path")
	flagArtifactRevision, _ := cmd.Flags().GetString("artifact-revision")
	flagPayloadJSON, _ := cmd.Flags().GetString("payload-json")
	flagPayloadFile, _ := cmd.Flags().GetString("payload-file")

	// Discover the project root. Same heuristic the rest of the CLI uses
	// (`findRepoConfigRoot` in spec.go); missing root → exit 3 (NotFound).
	startDir, err := deps.getwd()
	if err != nil {
		return exitcode.UnexpectedErrorf("getwd: %v", err)
	}
	projectRoot, err := deps.findRoot(startDir)
	if err != nil {
		return err
	}

	// Arbitrate payload mode BEFORE reading any input — see Task 5.
	if err := arbitratePayloadMode(flagPayloadJSON, flagPayloadFile, stdinIsTTY(), false); err != nil {
		return err
	}

	// Resolve payload bytes (flag → file → stdin).
	payloadBytes, err := resolvePayload(flagPayloadJSON, flagPayloadFile, os.Stdin, projectRoot)
	if err != nil {
		return exitcode.InvalidArgsErrorf("reading payload: %v", err)
	}

	inputMode := determineInputMode(flagPayloadJSON, flagPayloadFile)
	if err := validatePayloadJSON(payloadBytes, inputMode); err != nil {
		return err
	}

	e := event.Event{
		Name:  flagName,
		Actor: event.Actor{Kind: flagActorKind, ID: flagActorID},
		Artifact: event.Artifact{
			Type: flagArtifactType,
			ID:   flagArtifactID,
			Path: flagArtifactPath,
		},
		Payload: payloadBytes,
	}
	autofillEnvelope(&e, projectRoot, flagArtifactRevision)

	// An explicit empty subscriber set opts out of persistence and delivery,
	// not out of the public envelope contract. Validate after auto-fill and
	// before configuration loading or any no-op branch so invalid caller input
	// remains deterministically exit 2 and write-free.
	if err := event.Validate(e); err != nil {
		return exitcode.InvalidArgsErrorf("%v", err)
	}
	subscribers, err := deps.load(projectRoot)
	if err != nil {
		return exitcode.InvalidArgsErrorf("%v", err)
	}
	// The explicit empty list disables event persistence and delivery. Durable
	// ledger records otherwise always carry a nonempty canonical recipient set.
	if len(subscribers) == 0 {
		return nil
	}

	outbox := deps.outboxFor(projectRoot)
	if err := outbox.Enqueue(e, subscribers); err != nil {
		return exitcode.UnexpectedErrorf("durably queueing event: %v", err)
	}
	result, err := outbox.Replay(cmd.Context(), subscribers, "", 0)
	if err != nil {
		return exitcode.UnexpectedErrorf("delivering event: %v", err)
	}
	for _, failure := range result.Failed {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "event-delivery pending: subscriber=%s event=%s error=%q\n", failure.Name, e.Name, failure.Err.Error())
	}
	if len(result.Failed) > 0 {
		return exitcode.UnexpectedErrorf("%d subscriber delivery attempt(s) remain pending", len(result.Failed))
	}
	return nil
}
