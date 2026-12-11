# SpecsCore lifecycle: an executable Lean model

An executable reference model of the SpecsCore artifact status lifecycle: which
`change-status` transitions each artifact kind allows, what each refusal is
called and which exit code it carries, and what each allowed transition does.
It is part 1 of the SpecsCore "Lean as specification" pilot (plan
`specscore/specscore` `spec/plans/formal-specifications-mvp`, task 8). Part 1 has
concrete, executable checks only, no propositions or proofs.

The model was written **from the specifications alone**: the `specscore/specscore`
meta-spec and this repository's own `spec/` tree, never specscore-cli's Go
source. The sources, the choices made where they disagree, and the cost are in
[PILOT.md](PILOT.md). A separate differential test, written by someone else,
compares specscore-cli's `change-status` code against this model through the
oracle described below.

| Path | Contents |
|---|---|
| `SpecscoreLifecycle/Types.lean` | Kinds, requests, effects, refusal reasons and their exit codes |
| `SpecscoreLifecycle/Tables.lean` | One table per kind: statuses, `--to` values, legal transitions, note and successor rules, relocations |
| `SpecscoreLifecycle/Transition.lean` | `transition`: decides one `change-status` request |
| `SpecscoreLifecycle/Derive.lean` | The derived statuses: Idea forward band from Feature statuses, Plan execution band from task statuses |
| `SpecscoreLifecycle/Examples.lean` | 207 `#guard` checks, one or more per covered AC, plus one for each Finding the model takes a side on |
| `Oracle.lean` | `lifecycle-oracle`: the model as a JSON-lines executable |
| `PILOT.md` | Scope, cost log, findings, estimate |

## Build and run

You need [elan](https://github.com/leanprover/elan), which installs the pinned
toolchain (`leanprover/lean4:v4.36.0`) on first use. The model uses core Lean
only, with no Mathlib and no other dependency.

```bash
cd formal
lake build                     # the model; every #guard in Examples.lean runs here
lake build lifecycle-oracle    # the oracle executable
.lake/build/bin/lifecycle-oracle < requests.jsonl > results.jsonl
```

A failing `#guard` fails `lake build`. The library is the only default target.
Build the oracle by name.

## Quickstart: model, oracle and differential test

From a clean checkout, with elan and Go 1.27.0 (the `go` line of the
repository's `go.mod`):

```bash
cd formal
lake build                     # 1. the model, with every #guard check
lake build lifecycle-oracle    # 2. the oracle executable
printf '%s\n' \
  '{"op":"transition","kind":"plan","from":"Approved","to":"withdrawn","note":"abandoned"}' \
  '{"op":"transition","kind":"task","from":"failed","to":"queued"}' \
  | .lake/build/bin/lifecycle-oracle
cd ..
# 3. the differential and property tests against the real commands
SPECSCORE_LIFECYCLE_ORACLE=$PWD/formal/.lake/build/bin/lifecycle-oracle \
LIFECYCLE_SEED=20261211 LIFECYCLE_CASES=400 LIFECYCLE_PROPERTIES=1 \
LIFECYCLE_EVIDENCE=$PWD/conformance.json \
  go test ./internal/cli/ -run TestLifecycleModel -count=1 -v
```

Step 2's two lines answer (keys sorted):

```json
{"allowed":true,"effects":[{"effect":"status-rewrite","from":"Approved","surface":"body","to":"Withdrawn"},{"effect":"resolution-note","text":"abandoned"},{"effect":"index-sync","index":"spec/plans/README.md"}],"exit":0,"from":"Approved","kind":"plan","ok":true,"status":"Withdrawn","to":"Withdrawn"}
{"allowed":false,"derivedStatus":null,"detail":"","exit":4,"kind":"task","legalTargets":[],"ok":true,"reason":"invalid-transition","status":"failed"}
```

`lake build` alone does not build the oracle, and the oracle alone does not
run the `#guard` checks, so run both. Step 3 is described in
[PILOT.md](PILOT.md#differential-and-property-tests); CI runs the same steps in
`.github/workflows/lifecycle-differential.yml`.

## Oracle protocol

The oracle reads one JSON object per line on stdin and writes one JSON object
per line on stdout, in order. Blank lines are skipped. The process exits `0` when
every line was well-formed. It exits `2` if any line was malformed; that line's
answer is `{"ok":false,"error":"bad-request: ..."}`. This way a broken harness
cannot pass. Keys in the output are sorted; compare parsed JSON, not text.

`"ok": true` means only that the request was well-formed. Whether the transition
is allowed is in `"allowed"`.

### `transition`: one `specscore <kind> change-status` invocation

```json
{"op":"transition","kind":"plan","from":"Approved","to":"withdrawn","note":"abandoned after the v2 pivot"}
```

| Field | Type | Default | Meaning |
|---|---|---|---|
| `kind` | string | required | `idea`, `feature`, `plan`, `decision`, `seed` (alias `sidekick`), `task`, `issue`, `lesson` |
| `from` | string | required | The status on disk before the call, verbatim (e.g. a seed's `queued`) |
| `to` | string | required | The `--to` value, verbatim. It is matched case-insensitively. |
| `note` | string | absent | `--note`. Present means the flag was given, even with a blank value. |
| `successor` | string | absent | `--successor` |
| `successorExists` | bool | `true` | Whether `--successor` resolves to an existing artifact of the same kind |
| `evidence`, `repo`, `commit`, `branch` | string | absent | task `--evidence`, `--repo`, `--commit`, `--branch` |
| `currentSeverity` | string | absent | Issue: the frontmatter `severity` before the call. Absent or `unset` means unset. |
| `severity`, `reason`, `notes` | string | absent | Issue `--severity`, `--reason`, `--notes` |
| `ideaType` | string | `feature-request` | Idea: `feature-request` or `change-request` |
| `promotesTo` | string | `none` | Idea: what `**Promotes To:**` names: `none` (empty), `local` (Features in this tree), `cross-repo` |
| `featureStatuses` | string[] | `[]` | Idea with `promotesTo: local`: statuses of the Features listing it in `**Source Ideas:**` |
| `amendedFrom` | string | absent | Feature at `Amending`: the band it was entered from (`Approved`/`Stable`), when known |
| `receiptDisproved` | bool | `false` | Lesson: the current Enforcement receipt equals one an audited correction recorded |
| `controlNamesMechanism` | bool | `true` | Lesson: `**Control:**` names a mechanism or `none-yet: <why>` (L-010) |

A flag that the kind's verb does not define is refused as `flag-not-supported`.
Examples are `note` for `feature`, `idea` and `issue`, `successor` for kinds without
`--successor`, task-only fields on other kinds, and issue-only flags on other
kinds. A state field that does not apply to the kind (`ideaType`, `amendedFrom`,
...) is ignored.

**Allowed:**

```json
{"ok":true,"allowed":true,"kind":"plan","from":"Approved","to":"Withdrawn","status":"Withdrawn","exit":0,
 "effects":[{"effect":"status-rewrite","surface":"body","from":"Approved","to":"Withdrawn"},
            {"effect":"resolution-note","text":"abandoned after the v2 pivot"},
            {"effect":"index-sync","index":"spec/plans/README.md"}]}
```

`from` and `to` are canonical spellings, as the CLI prints them in its success
line `<id>: <from> → <to>` and writes them to the file. For example, a seed read as
`queued` is reported as `Queued`, and a task's `--to=IN_PROGRESS` as `in_progress`.

**Refused:**

```json
{"ok":true,"allowed":false,"kind":"feature","reason":"invalid-transition","exit":4,"detail":"",
 "status":"Draft","legalTargets":["In Review","Approved","Deprecated"],"derivedStatus":null}
```

`status` is the status left on disk: the unchanged source, in canonical spelling
when it is recognized (a seed's `queued` is reported as `Queued`), and verbatim
otherwise.
`legalTargets` is filled for `invalid-transition`, `derivedStatus` for
`status-not-persisted`, and `detail` names the offending value or flag where there
is one.

| `reason` | `exit` | When |
|---|---|---|
| `flag-not-supported` | 2 | The kind's verb has no such flag |
| `unknown-status` | 2 | `--to` is not a value the verb recognizes |
| `not-settable` | 2 | `--to` is a lint-derived Plan execution-band status (`Executing`, `Blocked`, `Implemented`, `Failed`) |
| `note-required` | 2 | Reason-required target with no note, or a blank one: plan `Withdrawn`/`Superseded`, seed `Rejected`, lesson `Withdrawn`/`Superseded`/`Recorded` |
| `successor-required` | 2 | `Superseded` (plan, decision, lesson) without `--successor` |
| `successor-unresolved` | 2 | `--successor` given with `successorExists: false` |
| `successor-not-allowed` | 2 | `--successor` on any other target |
| `provenance-requires-complete` | 2 | Task `--repo`/`--commit`/`--branch` with `--to` other than `complete` |
| `provenance-commit-required` | 2 | Task provenance flags without `--commit` |
| `severity-invalid` | 2 | Issue `--severity` not in `low`, `medium`, `high`, `critical` |
| `severity-required` | 2 | Issue severity unset and no `--severity` |
| `rejection-reason-required` | 2 | Issue `--to=rejected` without `--reason` |
| `rejection-reason-invalid` | 2 | Issue `--reason` outside the six-value enum |
| `rejection-flag-not-allowed` | 2 | Issue `--reason` or `--notes` with `--to` other than `rejected` |
| `invalid-transition` | 4 | `(from, to)` is not in the kind's matrix. This includes re-running on the current status and an unrecognized `from`. |
| `amending-band-mismatch` | 4 | Feature `Amending` leaving to a band other than `amendedFrom` |
| `derived-band-unpromoted` | 4 | Feature-request Idea into `Specifying`..`Implemented` with an empty `**Promotes To:**` |
| `receipt-disproved` | 4 | Lesson `--to=enforced` on a disproved receipt |
| `control-not-mechanism` | 4 | Lesson demotion to `Recorded` whose `**Control:**` fails L-010 |
| `status-not-persisted` | 10 | Feature-request Idea with local promoting Features, where the post-mutation sync derives another status. The CLI rolls back. |

Checks run in this order, and the first failure wins:

1. Unsupported flags.
2. `--to` recognition, then the derived Plan targets.
3. Requirements keyed on `--to`, in this order: note, successor, task provenance,
   issue severity, issue rejection flags.
4. The matrix.
5. State preconditions: Feature `Amending` band, Idea derived band, Lesson receipt
   and control.
6. The Idea post-sync re-derivation.

The specs fix only the first two steps relative to the matrix. The rest is a
model choice; see PILOT.md, Finding F-17.

**Effects.** The kinds are:

- `status-rewrite`, with `surface` `body` or `frontmatter`;
- `relocate`, with `dir`: seeds go to `spec/ideas/archived/`, and Rejected,
  Superseded and Deprecated Decisions go to `spec/decisions/archived/`;
- `set-frontmatter`, with `key` and `value`: the seed's `type: sidekick-seed`, and
  the issue's `severity`, `rejection_reason` and `rejection_notes`;
- `superseded-by`, with `successor`: the `**Superseded By:**` line;
- `resolution-note`, with `text`: a `## Resolution` section. The text is the note
  as supplied. It is written only when the note is not blank.
- `task-field`, with `field` and `value`: `Implemented-by`, `Note` (trimmed) and
  `Evidence` (comma-split, trimmed, empties dropped, joined with `", "`);
- `index-sync`, with `index`: the index path, or `null` where the spec names none.
  A board-mode task has no index sync.

Only the order of the `task-field` effects is specified
(`Implemented-by` → `Note` → `Evidence`). Compare the other effects as a set.

### `list`: the whole table

```json
{"op":"list"}            {"op":"list","kind":"plan"}
```

The answer is `{"ok":true,"kinds":[...]}`. Each entry has:

- `kind`;
- `statuses`: every recognized status;
- `targets`: settable `--to` values;
- `derivedTargets`: recognized but refused as `not-settable`;
- `derived`: statuses set by derivation;
- `initial`: what the kind's `new` verb writes;
- `initialOnly`: statuses with no predecessor;
- `terminal`: statuses with no successor;
- `noteFlag`: `none`, `resolution` or `task-field`;
- `successorFlag`;
- `statusSurface`;
- `fromCaseInsensitive`;
- `transitions`: every legal arc, as
  `{from, to, noteRequired, successorRequired, effects}`. Here `effects` holds the
  arc's fixed effects only, without notes, successors or fields.

This corresponds to the CLI's `<kind> transitions` query, so a harness can compare
whole tables.

### `derive-idea` and `derive-plan`: the derived statuses

```json
{"op":"derive-idea","ideaType":"feature-request","featureStatuses":["Draft","In Review"]}
{"op":"derive-plan","current":"Approved","taskStatuses":["complete","in_progress"]}
```

The answer is `{"ok":true,"derived":<value>}`, where `<value>` is one of:

- a status;
- `"undetermined"`: the spec defines no rule for these inputs;
- `"not-applicable"`: a change-request Idea, or a Plan in a human-owned status.

The rules and their gaps are documented in `Derive.lean` and in Findings F-10,
F-12 and F-13.

## What the model does not cover

The model does not cover:

- file resolution and not-found (exit 3);
- lock contention, expected-byte fences, Plan coordination-branch checks,
  read-only preflight lint and archive-path collisions (exit 1);
- I/O and lint failures with rollback or retained commits (exit 10, apart from
  the Idea re-derivation);
- `--dry-run` and `--project`;
- argument-shape errors before `--to` is parsed (missing slug, missing `--to`);
- `task change-status --amend-provenance` and `task amend`;
- plan-inline task mode;
- provenance reference format validation;
- Lesson note hygiene and receipt hashing. The receipt outcome is an input.
- Rule statuses, which have no transition matrix (`rule update --status` writes
  the field directly).

## Open Questions

- Should the oracle also model the exit-3 and exit-1 environmental refusals, given
  a description of the file tree, or should the harness keep owning them?
