---
format: https://specscore.md/feature-specification
status: Implementing
---

# Feature: rehearse formal evidence — model and conformance records, staleness and exclusion

> [SpecsCore.**Studio**](https://specscore.studio): | [Explore](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/rehearse/formal-evidence?op=explore) | [Edit](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/rehearse/formal-evidence?op=edit) | [Ask question](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/rehearse/formal-evidence?op=ask) | [Request change](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/rehearse/formal-evidence?op=request-change) |
**Status:** Implementing
**Source Ideas:** —
**Supersedes:** —

## Summary

How `specscore rehearse run` implements the formal-evidence requirements of the
SpecScore specification: the `rehearse-differential` REQs `evidence-class-taxonomy`,
`model-evidence-record`, `conformance-evidence-record`, `evidence-invalidation` and
`formal-scenario-exclusion`, the `cci-action-envelope` REQ `derived-evidence-class`,
and the record format of `formal-specifications` (plan task 6 of
`formal-specifications-mvp`). A formal model scenario hands a provider's check output
to Rehearse, which derives `model_proved` itself; a conformance scenario is recorded
as testing; recorded formal evidence is judged stale input by input; and formal
scenarios can be excluded explicitly and reported as not run.

## Problem

A formal provider (task 7's Lean checker) reports facts about linked declarations:
results, fingerprints, model digests, approvals. Something has to turn those facts
into an evidence class without letting the provider, or a scenario author, claim a
class; keep model evidence from ever counting as verification of the code; record
conformance tests as testing rather than proof; show evidence whose inputs changed as
stale; and let contributors without a formal toolchain run everything else. A project
that uses none of this must run exactly as before.

## Behavior

### Formal scenarios

#### REQ: formal-scenario-metadata

A scenario declares `**Formal:** model` or `**Formal:** conformance` and
`**Evidence-Output:** <path>`, a path relative to the scenario's working directory
(never absolute, never escaping it). Its steps run as usual and write that file;
Rehearse reads it after the steps, even when a step failed (a provider exits non-zero
on fail and inconclusive), before the working directory is removed. A formal scenario
is tagged `formal`; any scenario may add tags with `**Tags:** a, b`. A model
scenario may name its formal project with `**Formal-Project:** <path>`, a path relative
to the repository root (never absolute, never escaping it). Malformed formal metadata
is a parse error. Without `**Formal:**`, `**Evidence-Output:**` and
`**Formal-Project:**` are prose: they are not read and never rejected, so the scenario
runs as it did before this feature. A formal scenario may not declare
`**Evidence-Class:**` or `**Authority:**`, and no scenario may declare `model_proved`.

#### REQ: provider-output-validated

The provider check output must be a JSON object with `provider`, `toolchain`,
`project`, `policy`, `declarations` and `result`, and each declaration must carry the
keys of the `formal-specifications` model evidence record. Output that is malformed or
not strict JSON (a duplicate key included), names an unsupported provider, has an
empty `project`, a declaration without a fingerprint or model digest or with a blank
`formalizes` link, or supplies an `evidence_class` or `evidence_authority` key
anywhere (any depth, any letter case) is rejected: the scenario is inconclusive and
nothing is recorded. The same holds for conformance output, where `cases` and
`mismatches` must be numbers, never `null`. Extra keys and `null` values the record allows are tolerated,
and the output is kept unchanged in the record.

#### REQ: provider-output-bound-to-project

A provider output's `project` (repository-relative) is a claim, and Rehearse counts the
output only for the formal project configured for its scenario. The configuration is
the `formal:` block of the nearest SpecScore project enclosing the claimed project, the
`specscore.yaml` `code deps` reads for that project's sources. The scenario's formal
project is the one its `**Formal-Project:**` names, which must be listed for the
provider; otherwise it is the one listed project whose sources carry a
`specscore:formalizes` line for every link the output's declarations claim. Sources are
the files `code deps` scans: inside a Git work tree only those Git does not ignore,
otherwise every file. The claimed and the bound project are compared as directories
after resolving symbolic links. No `formal:` block, a malformed one, no project or
more than one project holding the links (with none named), a named path that is not
listed, or a claimed project that is another directory makes the check inconclusive,
so it can never be `model_proved`. The record keeps everything else as for any
inconclusive check. A model record carried forward by an excluded run is bound again
the same way, from the scenario's current `**Formal-Project:**`, the current `formal:`
blocks and sources, and the links of the record's requirement digests. When that binding
fails, or binds a directory other than the recorded `project`, the record is
`stale` (`formal_project_not_bound`). A record without links binds only through a named
project.

#### REQ: model-proved-derived

Rehearse derives the class through `cci.DeriveEvidenceClassFromInputs` with artifact kind
`formal_model_check`. A model scenario is `model_proved` only when its steps pass
before any `**Expect:**` inversion, the provider check passes, its kernel check is
present with result pass, exit code 0 and no reason (absent, null, failed or
inconclusive is never `model_proved`), every linked
declaration carries an approval matching its current fingerprint and model digest,
and the run's commit is known and its tree clean. Rehearse reads each declaration's
result from its facts, not only the provider's verdict: a declaration with a
violation, a missing or stale approval, placeholders, an axiom outside the policy's
allowed set, a kind other than `theorem` (when the policy requires theorems), a
vacuous statement (when the policy requires a witness), or a null `placeholders` or
`axioms` fact fails, and so does the check and the scenario. A null `nonvacuous`
means a proposition without hypotheses, which needs no witness. The policy applied is
the stricter of the reported one and the provider's minimum (for `lean4`,
`lean4-default`: only `propext`, `Classical.choice` and `Quot.sound`, theorems only,
a witness required); a reported policy that omits or nulls a field, or reports a
requirement weaker than the minimum (`require_theorem` or
`require_nonvacuity_witness` false), fails the check and can never loosen it. Anything else is `proposed_unapproved`, and no declaration of a
failing check is `model_proved`. The record holds the commit, dirty
flag, dependency manifest digest, toolchain pin, a digest of the formal project's
sources (proofs included), each declaration's derived class and the provider output.

#### REQ: model-evidence-not-implementation

A model scenario's `evidence_class` and `evidence_authority` both carry the derived
class, never an implementation class: a reader that checks classes against the
closed set it knows (the Studio adapter's validation before this feature) rejects a
`model_proved` record, and `proposed_unapproved` is refused by the Studio adapter's
authority guard. A reader that only deny-lists unapproved classes does not reject
it (see Open Questions). Model scenarios never contribute to the run-level class, and
the Studio adapter emits no verified-behavior facts for them, whether a scenario is
marked by its `formal` field, a model record, a `model_proved` or
`proposed_unapproved` class, or a `model_proved` authority.
No formal scenario reads or writes the CCI cache: its evidence depends on inputs the
action digest does not cover.

#### REQ: conformance-as-testing

A conformance scenario's output must name the method (`differential`,
`property-based` or `model-based`), the implementation, the reference model
(provider, project, declarations, toolchain), generator, seed, case count, input
domain, exclusions (possibly empty), mismatches and result. A pass with mismatches,
or with no cases, or with an implementation path outside the repository, is rejected,
as is a supplied `evidence_class` or `evidence_authority`. The scenario keeps
the class its run earns; the record is presented as testing, never proof, and gets the
commit, the implementation's digest and the reference model's recorded inputs.

### Staleness

#### REQ: formal-staleness-by-input

A formal record is judged by its recorded inputs, never by the report's commit: the
`formal-specifications` invalidation table maps each changed input (proof body,
proposition statement, model definitions, requirement text, implementation code,
toolchain or formal dependency) to the evidence dimensions it makes stale. A model
record carries the `model_proof` dimension, a conformance record `conformance`. When
fingerprints may have changed and current ones are unknown, the evaluation fails
closed and treats the change as a statement and model change. An input unknown on
either side (an empty toolchain pin, manifest digest or source digest; an
implementation recorded on a dirty tree or without a commit and without declared
paths) counts as changed, and a record made from a dirty tree or without a commit is
never current. Fingerprints known on both sides are compared even when the sources
match. An implementation-only change never makes a model record stale.

A model record also holds, per declaration, a digest of the text of each REQ or AC
the declaration formalizes, read from the provider output's `formalizes` links and
resolved offline from the declaration's side, exactly as `specscore code deps` resolves
it: from each source file in the formal project the output names (selected as for
binding) that carries a `specscore:formalizes` line for the link, in the SpecScore project
nearest that file, never from the scenario file. A link no file carries, or whose
carrying files resolve to different sections, has an unknown digest (`""`). Put a doc
comment's closing `-/` on its own line, never after the link on the `formalizes` line:
Lean and Go read such a compact close differently. The text is the anchor's heading line and every line after it up to
the next Markdown heading, outside fenced code and comments, of the anchor's level or
higher (level 4 or less for a REQ, level 3 or less for an AC); deeper sub-headings
belong to the section. Each line loses a trailing carriage return, spaces and tabs,
the trailing blank lines are dropped, and the digest is `sha256:` plus the hex SHA-256
of the lines joined with `\n`. When a recorded digest differs from the current one,
the REQ or AC is gone or does not resolve, or the record has no digests for a
declaration (or none at all, written before this rule), the model
record's `statement_approval` is `reconfirm`; its proof status and conformance
records stay as the other inputs and the project binding leave them (a record with no
digests at all has no links, so its scenario must name the project, or the carried
record is `stale`; see provider-output-bound-to-project). Any other row that the table marks for
statement approval sets `reconfirm` too.

The baseline is the previous report's record, so a requirement text change is flagged
only against previously recorded evidence. A fresh model run records the current text
as its baseline and does not carry an earlier pending re-approval forward: after a
successful rerun the statement approval is `current` again, with no human
re-confirmation. This is a known limit of the MVP (see Open Questions).

### Exclusion

#### REQ: explicit-exclusion

`--exclude <path|dir|glob>` and `--exclude-tag <tag>` (repeatable) leave scenarios out.
Each is reported `not-run` with the rule that excluded it, counted separately in the
totals (`, N not run`, shown only when N > 0), and never counts as passed or failed.
Exclusion combines with `--filter` and `--affected` and is refused with `--compare`.
With `--report-out`, the formal evidence the previous report at that path recorded for
an excluded scenario is shown as current or stale, with its class and dirty flag, and
carried forward (with its recorded inputs) into the new report, so consecutive excluded
runs keep showing it. The scenario is matched to the earlier entry by the file both
name, whether given relative to the working directory, relative to the repository root
or absolute. Fingerprints from a model check of the same run are used only when that
check came out `model_proved` (its steps passed) and saw the same sources, toolchain
pin and dependency manifest; checks of one project merge. A project with an empty
toolchain pin is inconclusive. Without an exclusion, a formal
scenario whose toolchain is missing is inconclusive.

#### REQ: no-formal-unchanged

A project with no formal scenarios, run without exclusions, produces the same human
output, JSON report and exit code as before this feature, with or without a formal
toolchain installed.

## Architecture & Components

- `pkg/cci/envelope.go` — `DeriveEvidenceClassFromInputs(EvidenceInputs)` gains the
  `formal_model_check` kind and `model_proved` (`DeriveEvidenceClass` keeps its
  signature and delegates); `CanRead` knows the new class.
- `internal/rehearse/scenario/scenario.go` — `**Formal:**`, `**Evidence-Output:**`,
  `**Formal-Project:**`, `**Tags:**`.
- `internal/rehearse/runner/formal.go` — provider and conformance output validation,
  records, digests.
- `internal/rehearse/runner/formal_project.go` — binding a provider output to the
  scenario's configured formal project.
- `internal/rehearse/runner/formal_stale.go` — invalidation table, change detection,
  prior evidence.
- `internal/rehearse/runner/exclude.go` — `--exclude` / `--exclude-tag` partitioning.
- `internal/cli/rehearse.go` — flags, not-run rendering, prior evidence.
- `internal/studio/adapters/rehearse/rehearse.go` — model scenarios yield no
  verification facts.

## Testing Strategy

Unit tests for derivation, validation, records, every cell of the invalidation table,
exclusion and rendering, using provider outputs recorded from task 7's Lean checker; a
compatibility test reading new reports with the pre-change Studio validator; and a
golden test comparing a no-formal project's output byte for byte with the binary built
before this feature.

## Not Doing / Out of Scope

- Defining the `formal:` configuration block and the `code deps` formalizes relation
  (task 5): Rehearse only reads them, to bind a provider output to its project.
- Running a formal provider: Rehearse only reads what a scenario's steps produce.
- A fidelity-review record: the MVP keeps none, so a requirement text change has
  no fidelity review to mark invalid.
- Caching model evidence.

## Acceptance Criteria

### AC: model-proved-derived-not-supplied

**Requirements:** cli/rehearse/formal-evidence#req:model-proved-derived, cli/rehearse/formal-evidence#req:provider-output-validated

**Given** a passing check with every declaration approved on a clean tree; the same check with one declaration unapproved; the same check on a dirty tree or without a commit; and provider output that supplies `evidence_class`
**When** Rehearse records them
**Then** only the first is `model_proved`, the others are `proposed_unapproved`, and the output that supplies a class is rejected as inconclusive

### AC: output-bound-to-configured-project

**Requirements:** cli/rehearse/formal-evidence#req:provider-output-bound-to-project

**Given** a repository whose `formal:` block lists `models/reference` and `models/current`, and a passing, approved check output that names `models/current`
**When** both projects hold the linked propositions and the scenario names none, or the scenario names `models/reference`, or only `models/reference` holds them, or no `formal:` block lists the project
**Then** the check is inconclusive and never `model_proved`; when only `models/current` holds them, or the scenario names it, the output counts; a Git-ignored copy of a carrying file, under its own `specscore.yaml`, carries no link; and a carried-forward record of `models/current` is stale once the scenario names `models/next` or the `formal:` block binds another project

### AC: model-evidence-sets-no-implementation-status

**Requirements:** cli/rehearse/formal-evidence#req:model-evidence-not-implementation

**Given** a run with a `model_proved` model scenario
**When** the run-level class is derived, the CCI cache is written and the Studio adapter ingests the report
**Then** the model scenario contributes nothing to the run-level class, writes no cache entry and yields no verified-behavior facts

### AC: older-reader-rejects-model-proved

**Requirements:** cli/rehearse/formal-evidence#req:model-evidence-not-implementation

**Given** a report with a model record and the Studio adapter's validation as it was before this feature
**When** that validation reads the report
**Then** it rejects the report, while a report without formal scenarios still reads

### AC: conformance-recorded-as-testing

**Requirements:** cli/rehearse/formal-evidence#req:conformance-as-testing

**Given** a conformance output with method, seed, case count, domain, exclusions and mismatches
**When** Rehearse records it
**Then** the scenario keeps its ordinary class, the record is presented as testing with every field recorded, and outputs that are incomplete, inconsistent or supply a class are rejected

### AC: stale-evidence-shown-stale

**Requirements:** cli/rehearse/formal-evidence#req:formal-staleness-by-input

**Given** model and conformance records and a later change to a proof, a statement, the model definitions, the implementation or the toolchain
**When** the records are judged against the current inputs
**Then** each dimension the invalidation table marks for the change is stale and every other dimension stays current

### AC: excluded-reported-not-run

**Requirements:** cli/rehearse/formal-evidence#req:explicit-exclusion

**Given** a run with `--exclude-tag formal` or `--exclude <path>`
**When** the run completes
**Then** excluded scenarios are reported `not-run` with their rule and earlier evidence status, counted separately, never as passed, and the exit code ignores them

### AC: no-formal-runs-as-before

**Requirements:** cli/rehearse/formal-evidence#req:no-formal-unchanged

**Given** a project with no formal scenarios on a machine without `lake`
**When** it is run in human, JSON and filtered form
**Then** output and exit codes are byte-identical to the binary built before this feature

## Open Questions

- The upstream `evidence-invalidation` REQ names `EvaluateStaleness`; formal records
  use `EvaluateFormalStaleness`, because `EvaluateStaleness` judges a whole report by
  its commit and has no production caller yet.
- codegrapher's review packet (`codegrapher/intelligence/review_packet.go`) reads
  `.specscore/rehearse/latest.json` and deny-lists only `ai_inferred`,
  `discovered_candidate` and `proposed_unapproved`, so it would count a passing
  `model_proved` scenario as a passing rehearsal. It should skip `formal: model`
  scenarios or check classes against a closed set.
- A specscore binary that predates this feature ignores `**Formal:**` and runs a
  formal scenario as an ordinary one, recording an implementation class for a model
  check. Projects with formal scenarios need a specscore version that has this
  feature.
- The provider reports `project` as given on its command line (default `.`), which
  Rehearse resolves from the repository root. A formal project below the root needs
  the scenario to pass a repository-relative project path, or the record is
  inconclusive.
- The requirement-text baseline lives in the previous report, so a successful rerun
  replaces it and clears a pending statement re-approval. Whether the baseline should
  instead be a record a proof rerun cannot replace is a design question, not settled
  here.

## Autonomous Decisions

- Model scenarios put the derived class into both `evidence_class` and
  `evidence_authority`, so readers that predate `model_proved` reject the record
  rather than reading it as verification.
- Status combination: an inconclusive step or output is inconclusive; otherwise any
  failure fails; a missing output after passing steps is inconclusive.

---
*This document follows the https://specscore.md/feature-specification*
