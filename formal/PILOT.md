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

## Cost log

| date | part | activity | agent (runtime/model) | wall-clock minutes | review rounds | tokens |
|---|---|---|---|---|---|---|
| 2026-12-11 | 1 | Spec reading: meta-spec features and `_tests`, seven CLI `change-status` specs, lifecycle-transitions, `new` verbs (18:47–18:54 UTC) | local Claude Code subagent / claude-opus-5-5 | 7 | 0 | |
| 2026-12-11 | 1 | Model, tables, derivations, oracle; first green build (18:54–18:58) | local Claude Code subagent / claude-opus-5-5 | 4 | 0 | |
| 2026-12-11 | 1 | Examples.lean, 201 AC and Finding checks, fixes to green (18:58–19:01) | local Claude Code subagent / claude-opus-5-5 | 3 | 0 | |
| 2026-12-11 | 1 | README protocol, this record, oracle smoke test and Finding repros through the binary, commit (19:01–19:04) | local Claude Code subagent / claude-opus-5-5 | 3 | 1 (advisor, before writing) | |
| 2026-12-11 | 1 | Review round 2 (advisor): AC ids reconciled against `### AC` headings, F-03 evidence re-read, 6 more checks (207), clean rebuild and oracle re-run (19:04–19:07) | local Claude Code subagent / claude-opus-5-5 | 3 | 1 | |
| 2026-12-11 | 1 | Total, part 1 model (18:47–19:07 UTC) | local Claude Code subagent / claude-opus-5-5 | 20 | 2 | |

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

## Estimate

_Placeholder: the harness author fills this in with the cost of the differential
test and an estimate for the same model written in Go, the product's language._
