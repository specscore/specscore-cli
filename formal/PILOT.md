# Pilot record: SpecsCore lifecycle model

The SpecsCore "Lean as specification" pilot runs three lanes: the Paymentus
wallet, the SpecsCore lifecycle and the Paymentus refund allocation. This file
records the lifecycle lane. Plan: `specscore/specscore`
`spec/plans/formal-specifications-mvp`, task 8 (part 1: executable model and
differential test). Umbrella issue: sneat-co/backstage#890.

## Scope

**Sources read (specifications only, no Go source of specscore-cli):**

- `specscore/specscore` at `origin/main` `642bd197116f4e1a3bd332849ace6d45be832457`:
  - the features `status-vocabulary`, `idea` (with `_tests/`), `feature`, `plan`
    (with `_tests/status-rollup.md`, `_tests/status-transition-rules.md`), `task`
    (with `_tests/task-status-transitions.md`), `unify-task-status-vocabulary`,
    `decision`, `ideas-index`, `lesson` and `rule`;
  - plan `formal-specifications-mvp`.
- `specscore/specscore-cli` `spec/` at `b43d4dbabe5d6a9b7f689e5124be42e5b4acf0c6`
  (`origin/main` = this branch's base):
  - `spec/features/cli/lifecycle-transitions`;
  - `cli/{idea,feature,plan,sidekick,task,issue,lesson}/change-status`;
  - `cli/{sidekick,feature,plan,issue}/new`, `cli/rule` and `cli/parked`;
  - the `decision change-status` entry in `spec/capabilities/specscore.json`.
    This entry lists the verb's flags, `--dry-run`, `--note`, `--successor` and
    `--to`, and nothing else. It is the only Decision verb text that exists; see
    F-20.
- I did not run `specscore <kind> transitions`, `change-status --dry-run` or
  `--help`, because they print the implementation's matrix.

**Source precedence.** A kind's own `change-status` verb spec is the most explicit
source for the verb, and the meta-spec is the cross-check. Decision has no verb
spec, so it is modelled from the meta-spec and the shared lifecycle-transitions
contract. Every disagreement is a Finding below, and `Examples.lean` pins the side
the model takes.

**Covered.** Each AC below has at least one `#guard` in
`SpecscoreLifecycle/Examples.lean`, tagged `-- <source>#ac:<id>`.

- status-vocabulary (all 11 ACs):
  - review-role-is-in-review
  - plan-keeps-executing
  - feature-stable-and-amending
  - rejected-is-universal
  - parked-split-by-kind
  - archived-is-not-a-status
  - governed-values-title-case
  - seed-has-no-prep-band
  - decision-uses-shared-band
  - superseded-requires-successor
  - artifact-specs-conform
- idea (meta):
  - promotion-lifecycle (derivation rules)
  - change-request-lifecycle
  - sync-strictness (symmetric recomputation part)
  - archival (archival-is-not-a-status part)
  - idea-header (status-values part)
- plan (meta):
  - status-lifecycle
  - plan-structure-constraints (status-rollup part)
  - scenarios status-rollup and status-transition-rules (the latter contradicted: F-04)
- task (meta): status-lifecycle and scenario task-status-transitions (the retry step contradicted: F-01).
- unify-task-status-vocabulary: enum-is-sole-vocabulary (as `--to` refusal) and rollup-reaches-implemented.
- decision (meta): lifecycle (archived-location, superseded-requires-successor).
- cli/feature/change-status:
  - draft-to-under-review-happy-path
  - draft-direct-to-approved-happy-path
  - under-review-to-approved-happy-path
  - implementing-to-stable-happy-path
  - stable-to-deprecated-happy-path
  - draft-to-deprecated-happy-path
  - implementing-to-deprecated-happy-path
  - approved-to-amending-happy-path
  - amending-to-approved-happy-path
  - approved-to-rejected-happy-path
  - approved-to-deprecated-happy-path
  - planned-legacy-status-can-advance
  - case-insensitive-to-flag
  - illegal-transition-rejected
  - reverse-transition-rejected
  - already-at-target-rejected
  - unrecognized-to-value-rejected
- cli/idea/change-status:
  - draft-to-approved-happy-path
  - draft-to-rejected-happy-path
  - terminal-status-written-in-place
  - approved-to-rejected-happy-path
  - specifying-to-rejected-happy-path
  - specified-to-rejected-happy-path
  - implementing-to-rejected-happy-path
  - implementing-to-stale-happy-path
  - case-insensitive-to-flag
  - illegal-target-rejected
  - already-approved-rejected
  - unrecognized-to-value-rejected
  - proposal-happy-path
  - derived-band-without-promotion-refused
  - index-sync-revert-fails-loudly
- cli/sidekick/change-status:
  - implemented-relocates-and-tags
  - unrecognized-target-rejected
  - rejected-requires-note
  - rejected-with-note-writes-resolution
  - note-optional-on-implemented
  - non-queued-source-rejected
- cli/plan/change-status:
  - draft-to-in-review-happy-path
  - in-review-back-to-draft
  - in-review-to-approved-happy-path
  - draft-to-approved-direct-happy-path
  - execution-band-rejected
  - withdrawn-requires-reason
  - withdrawn-with-reason-writes-resolution
  - superseded-requires-reason-and-successor
  - superseded-writes-successor-reference
  - successor-rejected-on-non-superseded
  - disposition-reachable-from-execution-band
  - case-insensitive-to-flag
  - illegal-transition-rejected
  - already-at-target-rejected
  - unrecognized-to-value-rejected
- cli/task/change-status:
  - complete-with-provenance
  - complete-without-provenance-is-valid
  - provenance-flag-without-complete-rejected
  - provenance-flag-without-commit-rejected
  - provenance-not-derived-from-head
  - to-flag-validation (unrecognized value)
  - bare-sha-same-repo-assembly
  - illegal-transition-rejected
  - note-and-evidence-any-transition (as board mode)
  - note-and-evidence-with-provenance-ordering
  - note-evidence-blank-writes-nothing
  - note-evidence-not-written-on-rejected-transition
- cli/issue/change-status:
  - open-to-investigating-happy-path
  - severity-already-set-no-flag-needed
  - missing-severity-rejected
  - rejected-requires-reason
  - rejected-happy-path-with-notes
  - reason-flag-rejected-when-not-rejecting
  - illegal-transition-rejected
  - unrecognized-to-value-rejected
- cli/lesson/change-status:
  - recorded-to-stated-happy-path
  - recorded-to-enforced-skip-ahead
  - withdrawn-requires-reason
  - withdrawn-with-reason-writes-resolution
  - superseded-writes-successor-reference
  - stated-to-recorded-requires-reason
  - stated-to-recorded-with-reason-demotes
  - enforced-to-recorded-requires-reason
  - enforced-to-recorded-with-reason-demotes (status and index; not `lesson list`)
  - re-enforce-unchanged-receipt-refused (receipt outcome as input)
  - re-enforce-with-fresh-receipt-allowed
  - stated-correction-also-requires-fresh-receipt
  - illegal-transition-rejected
  - enforced-to-recorded-requires-mechanism-control (control outcome as input)
- lifecycle-transitions REQs, as table-wide checks:
  - not-idempotent (no self-loops)
  - transitions-query-verb (initial-only, terminal)
  - state-machine-strictness
  - reason-required-transitions
  - optional-transition-note
  - success-output-format (canonical from/to)

**Not covered, and why:**

- **Environment and file system, outside a status model:**
  - feature: missing-feature-id-rejected, missing-to-flag-rejected,
    feature-not-found, nested-feature-id-resolves, lint-failure-rolls-back;
  - idea: missing-slug-rejected, missing-to-flag-rejected, slug-not-found,
    lint-failure-rolls-back, every-lifecycle-step-reaches-disk (its derivation
    half is covered by promotion-lifecycle);
  - sidekick: archive-path-collision, slug-not-found;
  - plan: invalid-plan-preflight-is-write-free, missing-slug-rejected,
    missing-to-flag-rejected, plan-not-found,
    lint-failure-retains-committed-transaction, the three coordination ACs;
  - task: single-actor-no-coordination, plan-inline-target-resolves, the three
    coordination ACs, the missing-`--to` half of to-flag-validation;
  - issue: slug-not-found, lint-failure-rolls-back;
  - lesson: not-found-exits-3, lint-failure-rolls-back,
    conflicted-lessons-index-fails-closed, unrelated-files-remain-byte-identical.
- **Correction paths that are not status transitions:** task corrective-restamp
  and note-evidence-with-amend-provenance-rejected (`--amend-provenance`),
  and `task amend`.
- **Lesson receipt hashing and note content:**
  - re-enforce-whitespace-only-edit-refused
  - re-enforce-non-enforcement-edit-refused
  - re-enforce-any-disproved-receipt-refused
  - re-enforce-refused-under-lock
  - prose-only-enforcement-has-no-receipt
  - pre-receipt-correction-not-refused
  - note-cannot-forge-receipt-state

  These concern how the receipt is computed. The model takes the receipt's
  outcome (`receiptDisproved`) as an input.
- **Lint-only ACs:** idea idea-structure, idea-types, related-ideas,
  scaffold-behavior and authoring-independence; unify-task-status-vocabulary
  scaffold-emits-planning, lint-fix-migrates-legacy and lint-flags-legacy. They
  are about document shape or lint, not transitions.
- **Rule statuses (`Draft`, `Active`, `Superseded`):** there is no transition
  matrix to model (cli/rule Open Questions).

## Differential and property tests

The harness lives in `internal/cli/` (test files only; no production code
changed):

| file | what it holds |
|---|---|
| `lcmodel_oracle_test.go` | The oracle client: one `lifecycle-oracle` process per batch, JSON lines in and out, every answer checked for `ok`. |
| `lcmodel_fixture_test.go` | Staged spec trees, one per (kind, status, state shape): 93 templates, one of them committed to a git repository, each lint-clean unless it exists to test a lint-dirty source. Runs the real cobra root command in-process and observes the exit code, stdout, stderr and a byte-level diff of the tree. |
| `lcmodel_differential_test.go` | The three comparisons, the classification of every mismatch, and the conformance record. |
| `lcmodel_property_test.go` | Properties of production alone, with no model. |

**What is compared.** For each case the harness asks the model the same
question it puts to `specscore <kind> change-status`, and compares:

- allowed or refused, and the exit code;
- whenever production accepts, whatever the model says, production's own
  success invariants: the `<id>: <from> → <to>` line names the source and the
  requested target; the status on disk equals that target; body `**Status:**`
  and frontmatter `status:` agree where both exist, and neither field the
  artifact had before is lost; the artifact is still found; no other file
  under `spec/` or `tasks/` changed; a new Resolution note is separated from
  the footer (F-31); and for Idea, Feature, Plan, Decision and Lesson the index
  that owns the artifact where it now lives (the README beside it, or its
  parent's for a directory README) has an entry whose link targets exactly the
  artifact and whose status field (the `Status` column, or the field after the
  link in an archive list) is the new status;
- when production accepts and the model refuses: the effects the model gives
  any arc into the same target (relocation, frontmatter keys), plus the note
  and successor link the request carried, so an allowance exception (F-26,
  F-07) cannot hide a missing effect;
- when both accept: the success line, status and effects against the model's
  (status rewrite, relocation, frontmatter keys, `**Superseded By:**`, task
  fields, `## Resolution` note, the named index README);
- on refusal: that nothing was written. On exit 10, a compensating verb must
  leave the artifact byte-identical and anything else it leaves is reported
  as `rollback-residue`.

**Three comparisons.**

1. **Whole table.** The model's `list` answer against production's matrices
   (`lifecycle.BidirectionalMatrix`, `sidekick.BidirectionalMatrix`,
   `issue.BidirectionalMatrix`): statuses, arcs, terminal and initial-only
   statuses, settable `--to` values, flags, and, per arc, whether a note or
   successor is required. The last two are observed through the command, not
   read from code.
2. **Exhaustive sweep.** Every fixture × every `--to` value in either
   vocabulary (plus `bogus` and an upper-case spelling) × every flag variant of
   that kind (note, blank note, successor, missing successor, provenance,
   severity, reason, unsupported flags): 4,802 cases.
3. **Seeded random sequences.** Multi-step walks from each kind's `new` status
   over live trees, re-reading the status and state from disk before each
   step (`LIFECYCLE_SEED`, `LIFECYCLE_CASES`). CI pins seed 20261211 and 400
   steps; the log prints both.

**Properties (production only):** no self-loops; every status is reachable
from the status `new` writes, except the statuses listed by name in
`lcUnreachable` (Feature `Planned`, the four Plan execution-band statuses),
and a listed status that becomes reachable fails too; a terminal status
refuses every `--to`; any refusal writes nothing; a target the `--note` flag's
help names as requiring a note is refused (2, no write) without one and
accepted with one; every legal arc from a staged status has an accepted
variant (unless listed in `lcArcPrerequisites`, which names one arc: Idea
`Approved → Specifying`, which needs a promoting Feature the fixture lacks),
and
repeating it is refused (4, or 3 or 4 after a relocation) with no write. The
on-disk status is resolved to its matrix key once (`queued` → `Queued` for
seeds) and used by every check. The
table check likewise fails when an arc both matrices have has no successful
case. The behavioural half
stages about 60 projects (19 s in CI, 2.5 minutes on the founder's Mac), so
the module-wide `go test ./...` skips it unless `LIFECYCLE_PROPERTIES=1`; the
lifecycle workflow sets it.

**Gate.** `SPECSCORE_LIFECYCLE_ORACLE` unset: the differential test skips. Set
to a missing path: it fails. With `LIFECYCLE_EVIDENCE=<path>` it writes the
differential record (method, tested commit from `git rev-parse HEAD`, PR head
when `LIFECYCLE_PR_HEAD` is set, reference model, generator, seed, case
counts, mismatches, exclusions, result).

**Classification.** Every facet of every mismatch must be claimed by an entry
in `lcKnownMismatches`. An entry names a finding id, the facets it explains
(all of which must be present) and the condition that explains them: kind,
source, target, flags, production's matrix, and where it matters the exact
stderr diagnostic, an unchanged tree or the exact edit. Several entries may
share one case (a Decision `Draft → Rejected` with a note is F-26 for the
allowance and F-31 for the footer). A facet nobody claims fails the test, and
so does an entry that claims nothing (stale exclusion).

**Run it:**

```bash
cd formal && lake build lifecycle-oracle && cd ..
SPECSCORE_LIFECYCLE_ORACLE=$PWD/formal/.lake/build/bin/lifecycle-oracle \
LIFECYCLE_SEED=20261211 LIFECYCLE_CASES=400 LIFECYCLE_PROPERTIES=1 \
LIFECYCLE_EVIDENCE=$PWD/conformance.json \
  go test ./internal/cli/ -run TestLifecycleModel -count=1 -v
```

CI: `.github/workflows/lifecycle-differential.yml`, on ubuntu-latest with no
secrets and actions pinned by commit SHA. It is a separate check, not one of
the repository's required checks. It caches only the Lean toolchain (keyed on
OS, architecture, elan release and digest, and `lean-toolchain`), rebuilds the
model from source, and runs four steps: build (with every `#guard`),
differential, matrix properties, behavioural properties, each test run alone
with `go test -json`. After all four, it writes `conformance.json` (tested
commit, PR head, each step's outcome, each test's own result event, the
differential record) and uploads it as the `lifecycle-conformance` artifact.
The record says `pass` only when the build succeeded, each named test emitted
its own `pass` event (a renamed test that matches nothing, or a `t.Skip`,
fails), and the differential record exists and says pass; otherwise the step
fails the job.

`TestLifecycleModelHarnessSelfCheck` is a negative control for the comparator
that needs no oracle: on a correct Decision `Draft → Rejected` write that the
model refuses, only the allowance facets fire; dropping the Resolution note,
losing a status field or losing the owning index row each fires its facet; and
the index matcher rejects another artifact's link, a link to another path, and
the status in the wrong column. At the observer level, a seed write that drops
its frontmatter `status:` (or its body line) while the other surface carries
the new status sets the lost-field flag. The status-field rule is
preservation: a surface the artifact had before the transition must still be
there, and both must agree.

### Expected mismatches

Each is a Findings row below (X-1 is a scope exclusion). Counts are for seed
20261211 and 400 steps, identical on macOS and in CI on Linux; the test keys
on predicates, never on counts.

| finding | class | cases claimed |
|---|---|---|
| F-25 | spec ambiguity | 11 cases, 3 table rows |
| F-26 | production bug | 17 cases, 4 table rows |
| F-27 | model bug | 48 cases |
| F-28 | production bug | 40 cases, 4 table rows |
| F-29 | spec ambiguity | 60 cases, 2 table rows |
| F-30 | production bug (spec contradiction) | 16 cases |
| F-31 | production bug | 50 cases |
| F-32 | model bug | 23 cases |
| F-33 | model bug | 1 case |
| F-35 | production bug | 1 case |
| F-36 | production bug | 45 cases |
| F-37 | model bug | 9 cases |
| F-07 | spec ambiguity | 2 cases |
| X-1 | out of scope | 23 cases |

Total: 5,202 cases (4,802 sweep, 400 sequence steps) on 93 fixtures, 341
mismatches, every facet claimed; 13 table differences, all claimed. A case can
be claimed by two findings (for example F-26 and F-31), so the column does not
sum to 341. F-34 is a recorded observation that no fixture triggers. The
property tests found nothing: production satisfies every property.

### Exclusions

What the comparison does not see, or normalizes, and why:

- **Reasons:** compared by exit class only. Production's stderr wording and
  the model's reason name are not matched.
- **Model-only inputs:** `amendedFrom` (F-07). Production cannot be told a
  Feature's entry band.
- **Derivation outputs:** `derive-idea` and `derive-plan` are exercised only
  through `transition` (the post-sync re-derivation of an Idea). The plan
  rollup and the `derivedStatus` field are not compared.
- **Index READMEs:** the index the model names must change, and some changed
  index must carry an entry for the artifact with its new status. Other README
  changes (the features index after an Idea move) are not compared. Seeds have
  no index; the Issue index in the fixtures lists no rows, and the model's Issue
  `index-sync` names no file, so no index entry is checked for Issues.
- **Files outside `spec/` and `tasks/`:** the lesson verb's event outbox and
  `.specscore/events.jsonl` are not compared.
- **Lock identity files:** `.specscore-lifecycle.lock` (kept by design after
  a clean release) and `.*.lifecycle-transaction.lock` are git-ignored and
  empty, so they are not counted as writes.
- **Resolution note:** the text is read up to the next `## `, `---` or the
  footer line; the missing blank line before the footer is checked separately
  (F-31). Lesson `Enforcement receipt at correction:` lines are dropped. A note
  added to an existing section is compared as the new paragraph only.
- **No-op severity:** re-setting an Issue's existing severity leaves no diff,
  so the model's `set-frontmatter` for it is dropped.
- **Exit 10:** a compensating verb must leave the artifact byte-identical, and
  other leftovers are a `rollback-residue` facet (F-34; none in the current
  fixtures). Task and Plan transaction-profile verbs retain the commit by
  design.
- **Exit codes the model lacks** (1, 3) always count as mismatches; the
  claimed ones are F-32 (preflight lint) and X-1 (coordination branch).
- **Coordination branch (X-1, out of scope):** a Plan that declares a
  `**Coordination:**` branch is refused with 1 on its legal arcs when the
  invocation is not on that branch. One fixture pins this refusal. The
  matching-branch path needs a GitHub remote and is not exercised, and
  `--force-coordination` is not swept.
- **Sequences** stop at a relocation, because the archived artifact is no
  longer what the fixture describes.
- **Lint-dirty sources** (miscased statuses, an Issue past `open` without a
  severity) are compared only on the refusal path.
- **Git history:** one fixture (`decision-Approved-committed`) is a committed
  repository, which pins F-35. All others have no git history, so
  `D-immutability-once-accepted` and the lifecycle-lock litter check (which
  asks git whether a lock file is tracked) are exercised only there. No other
  `HEAD`-based check runs during `change-status`; the lesson legacy importer's
  git reads belong to a different verb.
- **Issue index:** the model's Issue `index-sync` names no file, so no index
  is checked for Issue transitions.
- **Command wiring:** the harness runs the cobra root in-process with the
  root `PersistentPreRun` (telemetry) removed, and maps errors to exit codes
  with production's own `mapExecuteError`. A fault in process start-up or the
  telemetry hook would not show.

## Cost log

| date | part | activity | agent (runtime/model) | wall-clock minutes | review rounds | tokens |
|---|---|---|---|---|---|---|
| 2026-12-11 | 1 | Spec reading: meta-spec features and `_tests`, seven CLI `change-status` specs, lifecycle-transitions, `new` verbs (18:47–18:54 UTC) | local Claude Code subagent / claude-opus-5-5 | 7 | 0 | |
| 2026-12-11 | 1 | Model, tables, derivations, oracle; first green build (18:54–18:58) | local Claude Code subagent / claude-opus-5-5 | 4 | 0 | |
| 2026-12-11 | 1 | Examples.lean, 201 AC and Finding checks, fixes to green (18:58–19:01) | local Claude Code subagent / claude-opus-5-5 | 3 | 0 | |
| 2026-12-11 | 1 | README protocol, this record, oracle smoke test and Finding repros through the binary, commit (19:01–19:04) | local Claude Code subagent / claude-opus-5-5 | 3 | 1 (advisor, before writing) | |
| 2026-12-11 | 1 | Review round 2 (advisor): AC ids reconciled against `### AC` headings, F-03 evidence re-read, 6 more checks (207), clean rebuild and oracle re-run (19:04–19:07) | local Claude Code subagent / claude-opus-5-5 | 3 | 1 | |
| 2026-12-11 | 1 | Total, part 1 model (18:47–19:07 UTC) | local Claude Code subagent / claude-opus-5-5 | 20 | 2 | |
| 2026-12-11 | 1 | Differential harness: oracle client, 91 fixtures, sweep, sequences, table comparison, property tests, triage of every mismatch into F-25 to F-35, CI workflow, this record (19:07–20:08 UTC) | local Claude Code subagent / claude-opus-5-5 | 61 | 2 (advisor: before classification, before done) | |
| 2026-12-11 | 1 | Review round 1 (Codex Sol on #271 at `ea34932b`, 3 blockers, 5 majors, 1 minor): production success invariants on every accepted case, per-facet claims, committed-history Decision fixture (F-35 pinned), coordinated Plan fixture (X-1), F-30/F-31/F-33 exact predicates, exit-code findings split by contract (F-36, F-37 new), explicit property exemptions, conformance record after all suites, SHA-pinned actions and toolchain-only cache, README quickstart (21:12–21:32 UTC) | local Claude Code subagent / claude-opus-5-5 | 20 | 1 | |
| 2026-12-11 | 1 | Review round 2 (Codex Sol on #271 at `0d237fc7`, 0 blockers, 3 majors, 2 minors): target effects (relocation, Resolution note, successor) checked when production accepts an arc the model refuses (F-26, F-07), a lost body or frontmatter status field fails, index rows matched by exact link and status column in the owning index, seed source key resolved once in the behavioural property, per-test `go test -json` pass events and a non-null differential record required for a passing conformance record, comparator self-check test (21:40–22:00 UTC) | local Claude Code subagent / claude-opus-5-5 | 20 | 2 | |

## Findings

Severity reflects the likely effect on users or on the differential test.

| id | found by | REQ/AC | description | repro | severity | issue |
|---|---|---|---|---|---|---|
| F-01 | spec-reading | task#req:status-transitions, task#req:terminal-states, task scenario task-status-transitions; cli/task/change-status#req:task-legal-transition-matrix | The meta-spec allows a `failed → queued` retry, and its scenario expects it to be accepted. The verb matrix makes `failed` terminal. The model follows the verb. | `{"op":"transition","kind":"task","from":"failed","to":"queued"}` → `invalid-transition` | high | |
| F-02 | spec-reading | task#req:dependency-blocks-execution; cli/task/change-status Open Questions | The meta-spec says a task with unmet dependencies MUST NOT go `queued → in_progress`. The verb spec leaves this gate open ("Still open"). The model does not gate, and dependencies are not an input. | `queued → in_progress` is allowed in the model whatever the dependencies | medium | |
| F-03 | spec-reading | idea#req:terminal-disposition-transitions, idea scenario rejected-without-reason-rejected; cli/idea/change-status flags; lifecycle-transitions#req:optional-transition-note | The meta-spec says `→ Rejected` is a negative transition that MUST carry a reason, recorded "e.g. via `specscore` change-status". The idea verb's Synopsis has no `--note`, it designates no reason-required arc, and its Open Questions say surfacing a `--note` flag "is deferred". So the verb cannot record the reason that lint then demands. The model follows the verb: `--note` is unsupported. | `{"op":"transition","kind":"idea","from":"Draft","to":"rejected","note":"x"}` → `flag-not-supported` | high | |
| F-04 | spec-reading | plan scenario status-transition-rules; plan#req:status-transitions; cli/plan/change-status AC draft-to-approved-direct-happy-path | The meta-spec's own scenario expects `Draft → Approved` to be rejected. The REQ it verifies and the verb both allow it. The model allows it. | `{"op":"transition","kind":"plan","from":"Draft","to":"approved"}` → allowed | medium | |
| F-05 | spec-reading | status-vocabulary#req:per-artifact-status-sets ("No artifact may carry a status outside its row"); cli/feature/change-status matrix | The Feature verb recognizes a legacy `Planned` status, with three outgoing arcs and as a `--to` value. It is outside the Feature row. The model follows the verb. | `{"op":"transition","kind":"feature","from":"Planned","to":"approved"}` → allowed | low | |
| F-06 | spec-reading | cli/feature/change-status AC illegal-transition-rejected | The AC names `In Review` and `Approved` as the legal targets from `Draft`. The verb's own matrix also has `Draft → Deprecated`. The model uses the matrix. | `Draft → implementing` → `legalTargets` `["In Review","Approved","Deprecated"]` | low | |
| F-07 | spec-reading | status-vocabulary#req:feature-amending; feature#feature-statuses; cli/feature/change-status matrix and AC amending-to-approved-happy-path | `Amending` "always exits back to the band it was entered from". The verb matrix allows both `Amending → Approved` and `Amending → Stable`, and nothing on disk records the entry band. So the verb cannot enforce the rule, and a Feature amended from `Approved` can land on `Stable`. The model enforces the rule only when `amendedFrom` is given. | `{"op":"transition","kind":"feature","from":"Amending","to":"stable","amendedFrom":"Approved"}` → `amending-band-mismatch`; without `amendedFrom`, allowed | medium | |
| F-08 | spec-reading | feature#feature-statuses | The Feature status table allows `Deprecated` from `Draft` and `Implementing`. The mermaid diagram beside it lacks both arcs. | Compare the table row `Deprecated` with the diagram | low | |
| F-09 | spec-reading | cli/lifecycle-transitions, Interaction with Other Features | The summary of the Idea and Feature matrices is stale. It lists `Under Review` and a `→ Archived` arc, and it omits arcs both verb specs have (Idea `Draft → In Review`, `In Review → Approved`; Feature `Planned` arcs). | Read the two table rows | low | |
| F-10 | spec-reading | idea#req:specifying-derivation, specified-derivation, implementing-derivation, implemented-derivation; idea#the-promotion-transitions | The four derivation rules are not total. Mixed Feature sets such as {`Draft`, `Approved`} or {`Approved`, `Stable`}, and any Feature at `Amending`, `Rejected` or `Deprecated`, match no rule. The promotion prose also says `Specifying` when "any" referenced Feature is at Draft or In Review, where the REQ says "every". The model follows the REQ and returns `undetermined`. | `{"op":"derive-idea","featureStatuses":["Draft","Approved"]}` → `undetermined` | medium | |
| F-11 | spec-reading | plan#req:status-transitions; plan status diagram; cli/plan/change-status matrix | The meta-spec allows the dispositions from "`Approved` (or a later state)", which is ambiguous about `Rejected`. Its diagram shows them from `Approved` only. The verb enumerates five sources (`Approved` and the execution band). The model follows the verb. | `Executing → withdrawn` with a note → allowed | low | |
| F-12 | spec-reading | plan#plan-statuses and #status-rollup prose; plan#req:status-rollup | The prose says the rollup "never runs while the plan is in a prep state (Draft/In Review/Approved are human-owned)". The REQ says it MUST run "when a plan is `Approved` or in an execution-band status". The REQ's do-not-overwrite list also names only `Withdrawn` and `Superseded`, not `Rejected` or `Deprecated`. The model treats `Approved` as eligible and every disposition as protected. | `{"op":"derive-plan","current":"Approved","taskStatuses":["in_progress"]}` → `Executing`; `current: Rejected` → `not-applicable` | medium | |
| F-13 | spec-reading | plan#req:status-rollup; unify-task-status-vocabulary#req:rollup-unaffected-and-canonical | The rollup is undefined for a plan with no tasks, for tasks only `planning` or `queued`, and for `complete` mixed with `queued`. "Tasks are blocked" does not say whether one blocked task is enough or all must be blocked. The "cannot complete" qualifier on `Failed` is not observable from statuses. The model returns `undetermined` for the first three, needs one blocked task, and treats any `failed` or `aborted` task as `Failed`. | `{"op":"derive-plan","current":"Approved","taskStatuses":["complete","queued"]}` → `undetermined` | medium | |
| F-14 | spec-reading | status-vocabulary#req:title-case-convention, #req:per-artifact-status-sets; cli/sidekick/new; cli/sidekick/change-status; cli/idea/promote (as cited) | `sidekick new` writes `status: queued` in lowercase, but the governed value is `Queued`. Seeds also carry `status: promoted` (`idea promote`) and `deprecated` (consilium), which are outside the seed set {Queued, Implemented, Rejected, Stale}. The model reads seed sources case-insensitively, and refuses others as `invalid-transition`. | `{"op":"transition","kind":"seed","from":"promoted","to":"stale"}` → `invalid-transition` | low | |
| F-15 | spec-reading | cli/issue/change-status#req:severity-required-on-transition vs its Flags table | The REQ requires `--severity` on every transition (to investigating, resolved or rejected) when severity is unset. The Flags table says "when transitioning away from `open`". The two differ for `investigating → resolved/rejected`. An invalid `--severity` value has no listed exit code; the model assumes 2. The model follows the REQ. | `{"op":"transition","kind":"issue","from":"investigating","to":"resolved"}` → `severity-required` | medium | |
| F-16 | spec-reading | cli/lesson/change-status#req:target-status-flag vs its Flags table; lesson#req:lesson-statuses | The REQ accepts `--to=recorded` (the audited correction). The Flags table lists only `stated`, `enforced`, `withdrawn` and `superseded`. The model follows the REQ. Separately, the meta-spec says the ladder "is progressive: later status adds evidence and never erases", while the verb has two demotion arcs to `Recorded`. | `{"op":"transition","kind":"lesson","from":"Stated","to":"recorded","note":"x"}` → allowed | low | |
| F-17 | spec-reading | lifecycle-transitions#req:reason-required-transitions, #req:state-machine-strictness; every verb's exit-code table | The specs fix two things: an unrecognized or derived `--to` is refused (2) before the state machine, and a missing reason is refused (2) "before any mutation". They do not say whether a missing reason, a successor error, provenance errors, issue flag errors or an unsupported flag on an illegal pair yields 2 or 4. For example, plan `Draft → withdrawn` with no note could be either. The model checks arguments first (2). This is the most likely source of exit-code mismatches in the differential test. The issue AC illegal-transition-rejected (`resolved → investigating`) does not state the severity; with severity unset, the model answers `severity-required` (2), not 4. | `{"op":"transition","kind":"plan","from":"Draft","to":"withdrawn"}` → `note-required` (2) | medium | |
| F-18 | spec-reading | lifecycle-transitions#req:state-machine-strictness | Only the seed verb says how the on-disk status is matched (case-insensitively, by its ACs). For the other kinds, the case of the source status and the handling of an unrecognized on-disk value are unspecified. The model matches exactly and answers `invalid-transition` (4) for an unrecognized source. | `{"op":"transition","kind":"plan","from":"draft","to":"In Review"}` → `invalid-transition` | low | |
| F-19 | spec-reading | decision#status-lifecycle; status-vocabulary#req:shared-prep-band | Idea, Feature and Plan all allow a `Draft → Approved` fast path. The Decision lifecycle has none, and Decision has no `In Review → Draft` either. Nothing records whether this is a deliberate divergence. The model follows the Decision diagram. | `{"op":"transition","kind":"decision","from":"Draft","to":"Approved"}` → `invalid-transition` | low | |
| F-20 | spec-reading | spec/capabilities/specscore.json; lifecycle-transitions#req:dry-run-mode | `specscore decision change-status` exists. Capabilities lists `--dry-run`, `--note`, `--successor` and `--to`, and dry-run names Decision as implemented. There is no `cli/decision/change-status` spec, so its matrix, its exit codes and whether notes are reason-required are unspecified. The model uses the meta-spec diagram, relocation to `archived/`, a required successor for `Superseded` and the shared exit codes. | Decision rows in `list` | medium | |
| F-21 | spec-reading | cli/idea/change-status#req:target-status-flag vs its Flags table | The REQ accepts any "recognized Idea status", including `Draft`. The Flags table omits `Draft`. Under the REQ, `--to=draft` is an illegal pair (4); under the table it is unrecognized (2). The model follows the REQ. | `{"op":"transition","kind":"idea","from":"In Review","to":"draft"}` → `invalid-transition` | low | |
| F-22 | spec-reading | idea#req:derived-status-not-author-set; cli/idea/change-status#req:derived-band-precondition | The verb exempts Ideas whose `**Promotes To:**` names a cross-repo Feature from the derived-band rule, so the author may set those statuses. The meta-spec REQ has no such exemption, and lint would reject them. | `{"op":"transition","kind":"idea","from":"Approved","to":"Specifying","promotesTo":"cross-repo"}` → allowed | low | |
| F-23 | spec-reading | cli/feature/new#req (status flag); cli/feature/change-status | `feature new --status` accepts every Feature status, including `Stable`, `Amending` and `Rejected`. A Feature can therefore be born past the state machine that `change-status` enforces. `Draft` is only the default. | `specscore feature new --status Stable` (spec text) | low | |
| F-24 | spec-reading | ideas-index#req:index-columns; idea#idea-index | The Idea feature requires a `Type` column in the active index (Idea, Type, Status, Date, Owner, Promotes To). The ideas-index REQ lists five columns without `Type`. This is outside the lifecycle and recorded only. | Compare the two column lists | low | |
| F-25 | differential | cli `decision change-status` (no spec, F-20); lifecycle-transitions#req:reason-required-transitions | Spec ambiguity. On its legal arcs into `Rejected`, `Superseded` and `Deprecated`, production requires a non-blank `--note` and exits 2 without one. No spec says which Decision arcs are reason-required; the model designates none. Its illegal-pair cases are F-36. | `specscore decision change-status 0001-lc-dec --to=Rejected` from `In Review` → exit 2 "requires a reason"; model: allowed | medium | |
| F-26 | differential | decision#status-lifecycle (F-19) | Production bug: matrix drift. Production's Decision matrix has `Draft → Approved`, `Draft → Rejected` and `In Review → Draft`, none of which the Decision lifecycle has. `Draft → Rejected` lets a Decision be disposed of without the review the lifecycle describes. So `Draft` is not initial-only in production. | `specscore decision change-status 0001-lc-dec --to=Rejected --note x` from `Draft` → exit 0; model: `invalid-transition` (4) | medium | |
| F-27 | differential | cli/issue/change-status ("any other pair exits 4"); cli/sidekick/change-status (legal source set `{Queued}`, else 4); lifecycle-transitions#req:state-machine-strictness | Model bug. On a pair the Issue or seed matrix lacks, the model checks the arguments first and answers 2 (`severity-required`, `rejection-reason-required`, `note-required`). Both verb specs say any pair outside the matrix exits 4, which production gives. | issue `resolved → rejected --severity high` → production 4, model 2; seed `Implemented → Rejected` → production 4, model 2 | medium | |
| F-28 | differential | cli/feature/change-status#req:target-status-flag; its matrix text ("`Approved → Draft` … exit `4`"); its Flags table | Production bug. The REQ lists `Draft` and `Planned` as recognized `--to` values (only unrecognized values exit 2), and the matrix text gives `Approved → Draft` as exit 4. Production exits 2 ("no transition INTO Draft") for both. The Flags table says they "are not legal targets" but names no exit code, so it does not license 2. | `specscore feature change-status auth --to=draft` from `Approved` → 2; spec and model: 4 | low | |
| F-29 | differential | cli/idea/change-status#req:target-status-flag vs its Flags table (F-21) | Spec ambiguity, confirming F-21. Production follows the Flags table: `--to=draft` is "not a user-settable Idea target" (2). The model follows the REQ (4). | `specscore idea change-status lc-idea --to=draft` → 2; model 4 | low | |
| F-30 | differential | idea#req:specifying-derivation (and the specified and implementing derivations, "if and only if"); idea#req:terminal-disposition-transitions; cli/idea/change-status ACs specifying-to-rejected-happy-path, specified-to-rejected-happy-path, implementing-to-rejected-happy-path, implementing-to-stale-happy-path | Production failure against the verb's ACs, caused by a spec contradiction. A feature-request Idea whose local Feature lists it in `**Source Ideas:**` cannot reach `Rejected` or `Stale` while a derivation rule matches its Features' statuses (shown for Features at `Draft`, `In Review`, `Approved` and `Implementing`; F-10 leaves other sets undetermined). The ACs promise exit 0. Production rewrites the status, `spec lint --fix` restores the band status because the derivation REQs say "if and only if" and exempt no terminal status (contrast plan's do-not-overwrite list, F-12), and the verb rolls back and exits 10. The model lets the disposition stand. The expected-mismatch entry requires the exact "did not persist … still reads `<from>`" diagnostic and an unchanged tree. Fixing it needs a spec decision first (exempt terminal statuses from derivation). | With `spec/features/lc-feature/README.md` listing `**Source Ideas:** lc-idea` at `Draft`: `specscore idea change-status lc-idea --to=rejected` → exit 10, the Idea still `Specifying`; hand-setting `Rejected` and running `specscore spec lint --fix` restores `Specifying` | high | |
| F-31 | differential | lifecycle-transitions#req:optional-transition-note | Production bug. When a note creates the `## Resolution` section before the footer line, no blank line separates the note from the footer (`pkg/lifecycle/note.go`, `createResolutionSectionAfterLine` adds a blank line before the section only). In Markdown the footer renders as part of the note's paragraph. Seen on Decision, Plan and Lesson; the comparison checks for it on every success. | `specscore decision change-status 0001-lc --to="In Review" --note "lc reason"` → `lc reason` then `*This document follows the …*` on the next line | low | |
| F-32 | differential | cli/plan/change-status AC invalid-plan-preflight-is-write-free; lifecycle-transitions#req:state-machine-strictness (F-18) | Model bug (gap). A Plan whose on-disk status is miscased (`draft`) fails the plan verb's specified preflight lint (exit 1, `P-006`) before any transition logic, writing nothing. The model has no lint-dirty input and answers per F-18. | plan with `**Status:** draft`: `specscore plan change-status lc-plan --to="In Review"` → 1 "preflight lint failed … P-006" | low | |
| F-33 | differential | decision#req:supersedes-bidirectional | Model bug. `→ Superseded` also replaces `**Supersedes:** —` with `**Supersedes:** <predecessor>` on the successor, which the bidirectional-consistency REQ requires: a one-sided write fails lint with `D-supersedes-bidirectional` (checked by hand). The model's effects stop at `superseded-by` on the predecessor. The expected-mismatch entry accepts only that exact one-line edit. | `specscore decision change-status 0001-lc-dec --to=Superseded --successor 0002-lc-next --note x` from `Approved` (no git history) → `spec/decisions/0002-lc-next.md` changes by that one line | low | |
| F-34 | differential (triage) | cli/issue/change-status#req:lint-fix-after-transition | Spec ambiguity. When `lint --fix` fails after the status rewrite, the issue verb restores the Issue file and exits 10 ("rollback applied"), but derived files that `--fix` created or resynced on the way stay. They do not record the refused status, so no drift is created; the user just sees a failed command that changed the tree. The REQ says to roll back "the file", so this conforms to the letter. The current fixtures are lint-clean, so this is a recorded observation, not a counted mismatch. | Issue without `## Description` (I-008) and no `spec/issues/README.md`: `specscore issue change-status lc-issue --to=investigating --severity high` → exit 10, the Issue still `open`, and a new `spec/issues/README.md` left behind | low | |
| F-35 | differential | decision#req:immutability-once-approved, #req:supersedes-bidirectional, #req:superseded-by-managed | Production bug. `decision change-status <A> --to=Superseded --successor <B>` fails whenever B is `Approved` both at `HEAD` and in the working tree and its `**Supersedes:**` does not already name A. The verb writes `**Supersedes:** A` on B, its own post-mutation lint refuses the edit to an Approved Decision (`D-immutability-once-accepted`, which compares against `HEAD`), and the verb rolls back and exits 10 with a clean tree. The verb should refuse before mutating, or the spec should exempt `**Supersedes:**` the way it exempts `**Superseded By:**`. Pinned by the committed fixture `decision-Approved-committed`. | Both Decisions `Approved` and committed: `specscore decision change-status 0001-lc --to=Superseded --successor 0002-next --note replaced` → exit 10, "Approved Decision field **Supersedes:** changed", tree clean | medium | |
| F-36 | differential | lifecycle-transitions#req:state-machine-strictness, #req:reason-required-transitions | Production bug. The decision verb checks the note before the matrix, so an illegal pair into `Rejected`, `Superseded` or `Deprecated` with no note exits 2 ("requires a reason") instead of 4. The shared contract requires 4 for a source outside the legal set; the issue and seed verbs follow it. | `specscore decision change-status 0001-lc-dec --to=Deprecated` from `Draft` → 2; model 4 | low | |
| F-37 | differential | lifecycle-transitions#req:state-machine-strictness (F-17) | Model bug, on the strictness reading. On an illegal Decision pair with an unresolvable `--successor`, the model answers `successor-unresolved` (2); production checks the matrix first (4). The plan and lesson verbs check the successor before the matrix and agree with the model, so production is inconsistent between verbs and the spec does not settle the order (F-17). | `specscore decision change-status 0001-lc-dec --to=Superseded --note x --successor 9999-lc-missing` from `Draft` → 4; model 2 | low | |

## Estimate

**What part 1 cost.** The model took 20 agent minutes (the Cost log): about
700 lines of Lean (`Types`, `Tables`, `Transition`, `Derive`), the 192-line
`Oracle.lean` protocol, and 491 lines of `Examples.lean` checks. The harness
took about an hour: about 2,450 lines of Go test code and a 139-line workflow. Most
of that hour went into fixtures (91 lint-clean templates across eight kinds),
observing effects from tree diffs, and triage. None of it depends on the model
being Lean. A CI run costs 25 s for the differential test and 19 s for the properties
(3 and 2.5 minutes on the founder's Mac); the whole job took 2.5 minutes with
a cold toolchain install.

**A Go-native reference model** (a second, independent implementation of the
same tables in a test-only package) would save:

- the JSON-lines protocol on both sides: `Oracle.lean` (192 lines) and most of
  `lcmodel_oracle_test.go` (219 lines);
- the elan install, toolchain allow-list and Lake cache in CI (about half the
  workflow), and the toolchain on disk (3 GB here, plus 107 MB of build);
- one context switch for reviewers, who already read Go.

It would not save the transcription of the tables, which is most of the model,
or any of the harness. My estimate: a Go-native model costs about 15 to 17 agent
minutes against Lean's 20, and the whole lane about 10% less (roughly 72
against 81 minutes for the first round). The gap is small because this lifecycle is finite tables:
nothing in it needs a proof that `decide` cannot do by enumeration, and the
`Examples.lean` checks would be ordinary Go table tests.

**What Lean bought here.**

- **Independence that is easy to see.** A Lean model cannot import production
  packages. A Go model in the same module can, and a reviewer would have to
  check that it does not; an import ban (a `go list` check in CI) would be
  needed to get the same guarantee.
- **A forced reading of the specs.** Writing total functions in Lean surfaced
  F-10 and F-13 (derivations with no answer). A careful Go author would likely
  hit the same gaps, but the `undetermined` result was forced by Lean's
  totality, not chosen.

**What found the bugs.** Of the 37 findings, 24 came from reading the specs
while writing the model and 13 from the differential test and its triage
(F-25 to F-37). The property tests found none. All 13 would have been found
with a Go-native model, because they come from comparing outcomes, not from
proofs. Six are production bugs (F-26, F-28, F-30, F-31, F-35, F-36), four are
model bugs (F-27, F-32, F-33, F-37) and three are spec ambiguities (F-25, F-29,
F-34). A reviewer's first pass on the harness found that it was too lenient in
three places (it accepted any exit 10 for F-30, its fixtures had no git
history, and an allowance mismatch hid the success-side checks); fixing those
turned F-31 and F-35 into counted cases and reclassified five findings.

**Recommendation.** For finite-state lifecycles like this one, use a Go-native
reference model in an isolated test package with an import ban, and keep the
differential harness as it is. Keep Lean for models whose value is proof over
unbounded state, such as wallet arithmetic and refund allocation, where
enumeration cannot stand in for a theorem.
