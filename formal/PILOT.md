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
| `lcmodel_fixture_test.go` | Staged spec trees, one per (kind, status, state shape): 91 templates, each lint-clean unless it exists to test a lint-dirty source. Runs the real cobra root command in-process and observes the exit code, stdout, stderr and a byte-level diff of the tree. |
| `lcmodel_differential_test.go` | The three comparisons, the classification of every mismatch, and the conformance record. |
| `lcmodel_property_test.go` | Properties of production alone, with no model. |

**What is compared.** For each case the harness asks the model the same
question it puts to `specscore <kind> change-status`, and compares:

- allowed or refused, and the exit code;
- on success: the `<id>: <from> → <to>` line, the status read back from disk
  (body `**Status:**` or frontmatter), and the effects derived from the tree
  diff (status rewrite, relocation, frontmatter keys, `**Superseded By:**`,
  task fields, `## Resolution` note, the named index README);
- on refusal: that nothing was written;
- any other changed file under `spec/` or `tasks/`.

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
   severity, reason, unsupported flags): 4,652 cases.
3. **Seeded random sequences.** Multi-step walks from each kind's `new` status
   over live trees, re-reading the status and state from disk before each
   step (`LIFECYCLE_SEED`, `LIFECYCLE_CASES`). CI pins seed 20261211 and 400
   steps; the log prints both.

**Properties (production only):** no self-loops; every status is reachable
from the status `new` writes, except declared execution-band statuses and
statuses with no predecessor; a terminal status refuses every `--to`; any
refusal writes nothing; a target the `--note` flag's help names as requiring
a note is refused (2, no write) without one and accepted with one; repeating
an accepted transition is refused (4) with no write. The behavioural half
stages about 60 projects (19 s in CI, 2.5 minutes on the founder's Mac), so
the module-wide `go test ./...` skips it unless `LIFECYCLE_PROPERTIES=1`; the
lifecycle workflow sets it.

**Gate.** `SPECSCORE_LIFECYCLE_ORACLE` unset: the differential test skips. Set
to a missing path: it fails. With `LIFECYCLE_EVIDENCE=<path>` it writes the
conformance record (method, implementation commit, reference model, generator,
seed, case counts, mismatches, exclusions, result).

**Classification.** Every mismatch must be claimed by a narrow entry in
`lcKnownMismatches`. An entry names a finding id and requires the exact set of
facets it explains and the condition that explains it (kind, target, flags,
production's matrix). An unclaimed mismatch fails the test, and so does an
entry that claims nothing (stale exclusion).

**Run it:**

```bash
cd formal && lake build lifecycle-oracle && cd ..
SPECSCORE_LIFECYCLE_ORACLE=$PWD/formal/.lake/build/bin/lifecycle-oracle \
LIFECYCLE_SEED=20261211 LIFECYCLE_CASES=400 LIFECYCLE_PROPERTIES=1 \
LIFECYCLE_EVIDENCE=$PWD/conformance.json \
  go test ./internal/cli/ -run TestLifecycleModel -count=1 -v
```

CI: `.github/workflows/lifecycle-differential.yml` (ubuntu-latest, no secrets,
blocking), which uploads `conformance.json` as the `lifecycle-conformance`
artifact.

### Expected mismatches

Each is a Findings row below. Counts are for seed 20261211 and 400 steps, and
were identical on macOS and in CI on Linux; the test keys on predicates, never
on counts.

| finding | class | cases claimed |
|---|---|---|
| F-25 | spec-ambiguity | 54 cases, 3 table rows |
| F-26 | spec-ambiguity | 12 cases, 4 table rows |
| F-27 | spec-ambiguity | 57 cases |
| F-28 | spec-ambiguity | 40 cases, 4 table rows |
| F-29 | spec-ambiguity | 60 cases, 2 table rows |
| F-30 | spec-ambiguity | 16 cases |
| F-32 | spec-ambiguity | 23 cases |
| F-07 | spec-ambiguity | 2 cases |
| F-33 | model bug | 1 case |

Total: 5,052 cases (4,652 sweep, 400 sequence steps), 265 mismatches, all
claimed; 13 table differences, all claimed. F-31, F-34 and F-35 were found
while triaging and are not counted by the comparison (see Exclusions). The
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
- **Index READMEs:** the index the model names must change; other README
  changes (`archived/README.md`, the features index after an Idea move) are not
  compared.
- **Files outside `spec/` and `tasks/`:** the lesson verb's event outbox and
  `.specscore/events.jsonl` are not compared.
- **Lock identity files:** `.specscore-lifecycle.lock` (kept by design after
  a clean release) and `.*.lifecycle-transaction.lock` are git-ignored and
  empty, so they are not counted as writes.
- **Resolution note:** the section is read up to the next `## `, `---` or the
  footer line, so F-31's missing blank line does not reach the comparison.
  Lesson `Enforcement receipt at correction:` lines are dropped. A note added
  to an existing section is compared as the new paragraph only.
- **No-op severity:** re-setting an Issue's existing severity leaves no diff,
  so the model's `set-frontmatter` for it is dropped.
- **Exit 10:** a compensating verb must leave the artifact byte-identical;
  Task and Plan transaction-profile verbs retain the commit by design. Other
  files touched by the post-mutation sync are not checked (F-34).
- **Exit codes the model lacks** (1, 3) always count as mismatches; the only
  claimed one is F-32.
- **Sequences** stop at a relocation, because the archived artifact is no
  longer what the fixture describes.
- **Lint-dirty sources** (miscased statuses, an Issue past `open` without a
  severity) are compared only on the refusal path.
- **No git history in fixtures:** lint rules that compare against `HEAD`
  (Decision `D-immutability-once-accepted`) never fire, which hid F-35.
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
| F-25 | differential | cli `decision change-status` (no spec, F-20); lifecycle-transitions#req:reason-required-transitions | Spec ambiguity. Production designates `→ Rejected`, `→ Superseded` and `→ Deprecated` as reason-required: without a non-blank `--note` it exits 2. It checks this before the matrix, so an illegal pair such as `Draft → Deprecated` also gets 2. No spec says which Decision arcs are reason-required; the model designates none. So legal dispositions without a note are refused where the model allows them, illegal ones differ 4 vs 2, and three arcs differ on `noteRequired` in the table. | `specscore decision change-status 0001-lc-dec --to=Rejected` from `In Review` → exit 2 "requires a reason"; model: allowed | medium | |
| F-26 | differential | decision#status-lifecycle; status-vocabulary#req:shared-prep-band (F-19) | Spec ambiguity, confirming F-19. Production's Decision matrix has `Draft → Approved`, `Draft → Rejected` and `In Review → Draft`; the Decision diagram has none of them. So `Draft` is not initial-only in production. | `specscore decision change-status 0001-lc-dec --to=Approved` from `Draft` → exit 0; model: `invalid-transition` (4) | low | |
| F-27 | differential | lifecycle-transitions#req:reason-required-transitions, #req:state-machine-strictness (F-17) | Spec ambiguity, confirming F-17. Production orders argument checks against the matrix differently per verb: the decision verb checks the note before the matrix but the successor's existence after it; the plan and lesson verbs check the successor before it; the issue verb checks severity-required and rejection-reason-required after it; the seed verb checks the source before the reason. No single ordering in a model can match all of them. The cases claimed are those where production's matrix lacks the pair and the model answers 2. | issue `resolved → rejected --severity high` → production 4, model `rejection-reason-required` (2); seed `Implemented → Rejected` → 4 vs `note-required` (2); decision `Draft → Superseded --note x --successor 9999-lc-missing` → 4 vs `successor-unresolved` (2) | medium | |
| F-28 | differential | cli/feature/change-status#req:target-status-flag vs its Flags table (F-05) | Spec ambiguity. The REQ lists `Draft` and `Planned` among the recognized `--to` values; the Flags table says they "are not legal targets". Production follows the table and exits 2 ("no transition INTO Draft"); the model follows the REQ and exits 4. | `specscore feature change-status auth --to=draft` → 2; model `invalid-transition` (4) | low | |
| F-29 | differential | cli/idea/change-status#req:target-status-flag vs its Flags table (F-21) | Spec ambiguity, confirming F-21. Production follows the Flags table: `--to=draft` is "not a user-settable Idea target" (2). The model follows the REQ (4). | `specscore idea change-status lc-idea --to=draft` → 2; model 4 | low | |
| F-30 | differential | idea#req:specifying-derivation (and the specified and implementing derivations, "if and only if"); idea#req:terminal-disposition-transitions; cli/idea/change-status ACs specifying-to-rejected-happy-path, specified-to-rejected-happy-path, implementing-to-rejected-happy-path, implementing-to-stale-happy-path | Spec contradiction with a user-visible effect. A feature-request Idea whose local Feature lists it in `**Source Ideas:**` cannot reach `Rejected` or `Stale` while a derivation rule matches its Features' statuses (shown here for Features at `Draft`, `In Review`, `Approved` and `Implementing`; F-10 leaves other sets undetermined). The derivation REQs say the band status MUST be set "if and only if" the Feature statuses match, and nothing exempts terminal statuses (contrast plan's do-not-overwrite list, F-12). So `spec lint --fix` rewrites `Rejected` back to `Specifying`, and the verb rolls back and exits 10. The ACs and the disposition REQ say those transitions succeed. The model lets the disposition stand. All 16 such sweep cases (from `Specifying`, `Specified`, `Implementing`) fail. | With `spec/features/lc-feature/README.md` listing `**Source Ideas:** lc-idea` at `Draft`: `specscore idea change-status lc-idea --to=rejected` → exit 10, "requested `Rejected` but the file still reads `Specifying`"; hand-setting `Rejected` and running `specscore spec lint --fix` restores `Specifying` | high | |
| F-31 | differential (triage) | lifecycle-transitions#req:optional-transition-note | Production bug. When a note creates the `## Resolution` section before the footer line, no blank line separates the note from the footer (`pkg/lifecycle/note.go`, `createResolutionSectionAfterLine` adds a blank line before the section only). In Markdown the footer then renders as part of the note's paragraph. The comparison strips the footer line, so this is not a counted mismatch (see Exclusions). | `specscore decision change-status 0001-lc --to="In Review" --note "lc reason"` → file ends `lc reason` then `*This document follows the …*` on the next line, no blank line | low | |
| F-32 | differential | lifecycle-transitions#req:state-machine-strictness (F-18); cli/plan/change-status AC invalid-plan-preflight-is-write-free | Spec ambiguity. A Plan whose on-disk status is miscased (`draft`) fails the plan verb's preflight lint (exit 1, P-006) before any transition logic. The model has no lint-dirty input and answers per F-18 (`invalid-transition`, 4, or an argument refusal). Exit 1 is outside the model's exit set. | plan with `**Status:** draft`: `specscore plan change-status lc-plan --to="In Review"` → 1 "preflight lint failed" | low | |
| F-33 | differential | decision#req:supersedes-bidirectional | Model bug. `→ Superseded` also writes `**Supersedes:** <predecessor>` on the successor, which the bidirectional-consistency REQ requires: a one-sided write fails lint with `D-supersedes-bidirectional` (checked by hand). The model's effects stop at `superseded-by` on the predecessor. | `specscore decision change-status 0001-lc-dec --to=Superseded --successor 0002-lc-next --note x` from `Approved` → `spec/decisions/0002-lc-next.md` also changes | low | |
| F-34 | differential (triage) | cli/issue/change-status#req:lint-fix-after-transition | Spec ambiguity. When `lint --fix` fails after the status rewrite, the issue verb restores the Issue file and exits 10 ("rollback applied"), but derived files that `--fix` created or resynced on the way stay. They do not record the refused status, so no drift is created; the user just sees a failed command that changed the tree. The REQ says to roll back "the file", so this conforms to the letter. The current fixtures are lint-clean, so this is a recorded observation, not a counted mismatch. | Issue without `## Description` (I-008) and no `spec/issues/README.md`: `specscore issue change-status lc-issue --to=investigating --severity high` → exit 10, the Issue still `open`, and a new `spec/issues/README.md` left behind | low | |
| F-35 | differential (triage) | decision#req:immutability-once-approved, #req:supersedes-bidirectional, #req:superseded-by-managed | Production bug. `decision change-status <A> --to=Superseded --successor <B>`, where B is `Approved` and its `**Supersedes:**` does not yet name A, always fails in a git repository. The verb writes `**Supersedes:** A` on B, then its own post-mutation lint refuses the edit to an Approved Decision (`D-immutability-once-accepted`, which compares against `HEAD`), and the verb rolls back and exits 10. The verb should refuse before mutating, or the spec should exempt `**Supersedes:**` the way it exempts `**Superseded By:**`. The differential test passed this case only because its fixtures have no git history (see Exclusions). | In a git repo with `0001-lc` and `0002-next` both `Approved` and committed: `specscore decision change-status 0001-lc --to=Superseded --successor 0002-next --note replaced` → exit 10, "Approved Decision field **Supersedes:** changed", tree clean | medium | |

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
against 81 minutes). The gap is small because this lifecycle is finite tables:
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

**What found the bugs.** Of the 35 findings, 24 came from reading the specs
while writing the model and 11 from the differential test and its triage. The
property tests found none. All 11 would have been found with a Go-native
model, because they come from comparing outcomes, not from proofs. Most are
spec ambiguities that production resolved one way and the model the other
(F-25 to F-30, F-32); one is a model bug (F-33) and two are production bugs
(F-31, minor; F-35, which the triage found by hand, outside the fixtures).

**Recommendation.** For finite-state lifecycles like this one, use a Go-native
reference model in an isolated test package with an import ban, and keep the
differential harness as it is. Keep Lean for models whose value is proof over
unbounded state, such as wallet arithmetic and refund allocation, where
enumeration cannot stand in for a theorem.
