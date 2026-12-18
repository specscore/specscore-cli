---
format: https://specscore.org/feature-specification
status: Implementing
---

# Feature: Plan New

> [SpecsCore.**Studio**](https://specscore.studio): | [Explore](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/plan/new?op=explore) | [Edit](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/plan/new?op=edit) | [Ask question](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/plan/new?op=ask) | [Request change](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/plan/new?op=request-change) |

**Status:** Implementing
**Source Ideas:** —

## Summary

`specscore plan new <slug>` scaffolds a lint-clean Plan artifact at `spec/plans/<slug>.md`. The scaffold emits the plan's body-metadata header block, the required sections (`## Summary`, `## Approach`, `## Tasks`, `## Open Questions`) with HTML-comment prompts, the adherence footer, AND the frontmatter `format:` / `status:` fields mandated by the [artifact-frontmatter-convention](../../../../../../specscore/spec/features/artifact-frontmatter-convention/README.md) feature — so a freshly scaffolded plan carries its machine-readable surfaces from creation rather than acquiring them on a later `lint --fix`. A plan is created against a Source Feature (`--feature`) or a Source Idea (`--idea`). An optional `--parent <plan-ref>` records that the new plan is a **sub-plan** of a master plan, the primitive behind cross-repo plan composition; the reference may be a same-repo plan slug or a `<repo-slug>:<slug>` cross-repo soft reference.

## Synopsis

```
specscore plan new <slug> (--feature <feature-slug> | --idea <idea-slug>) [--parent <plan-ref>] [--title <text>] [--owner <id>] [--force] [--project <path>]
```

## Problem

Plans are the only status-bearing spec artifact with no creation verb: the `plan` group is read-only (`list`/`info`), so plans are hand-authored by `specstudio:plan` from a Markdown template the skill carries. That template predates the artifact-frontmatter-convention, so newly created plans lack the `format:`/`status:` frontmatter every other artifact will carry, and the plan body's required-section contract is re-implemented in skill prose rather than enforced at the source. A `plan new` verb that scaffolds a lint-clean plan — frontmatter included — makes the CLI the single source of canonical plan structure, the same way `idea new` and `feature new` already are for their types.

## Behavior

### Slug argument

The `<slug>` positional argument becomes the file name (`spec/plans/<slug>.md`). Plan **slugs** are flat — the file namespace has no nesting (a slug never contains `/`). This is orthogonal to plan **composition**: a plan MAY still declare a `--parent` (see [Parent](#parent-sub-plan-composition)) to become a sub-plan of a master plan. Composition is a metadata relationship between flat-slugged plan files, not a directory hierarchy.

#### REQ: slug-required

`<slug>` MUST be supplied. Absence MUST exit `2` (InvalidArgs).

#### REQ: slug-format

The slug MUST be lowercase, hyphen-separated, URL-safe, and MUST NOT contain `/`. An invalid slug MUST exit `2` with a message naming the offending slug.

### Source binding

A plan decomposes exactly one source: a Feature or an Idea. Exactly one of `--feature` / `--idea` MUST be supplied.

#### REQ: source-required

`specscore plan new` MUST require exactly one of `--feature <feature-slug>` or `--idea <idea-slug>`. Supplying neither, or both, MUST exit `2` (InvalidArgs) with a message naming the conflict. `--feature` scaffolds a `**Source Feature:**` header line; `--idea` scaffolds a `**Source:** idea:<slug>` header line, per the [plan](../../../../../../specscore/spec/features/plan/README.md) feature's two source modes.

### Parent (sub-plan composition)

A plan MAY be a sub-plan of one master plan. `--parent` records that relationship at scaffold time; the value is stored verbatim and resolution is deferred to lint.

#### REQ: parent-ref-optional

`specscore plan new` MUST accept an optional `--parent <plan-ref>` flag. When supplied, the scaffold MUST emit a `**Parent:** <plan-ref>` body-metadata line (in the header block, after `**Supersedes:**`) recording the master plan this sub-plan belongs to. When omitted, the plan is a root plan and the scaffold MUST NOT emit a `**Parent:**` line. `<plan-ref>` MAY be a same-repo plan slug (e.g., `master-rollout`) or a cross-repo soft reference of the form `<repo-slug>:<plan-slug>` (e.g., `specscore:cross-repo-master`). `plan new` records `<plan-ref>` **verbatim** and MUST NOT resolve it, scan sibling repos, or fail on an unresolvable reference — all `**Parent:**` validation (same-repo resolution and acyclicity; cross-repo syntactic-only checks) is owned by [cli/spec/lint/plan-rules](../../spec/lint/plan-rules/README.md). A malformed flag value (empty string) MUST exit `2` (InvalidArgs).

### Scaffold content

The generated file is lint-clean on creation. Authored content is left as HTML-comment prompts the author fills in.

#### REQ: scaffolds-lint-clean

The scaffold MUST emit the flat-file plan model that `specscore spec lint` actually enforces today — the same shape every plan in `spec/plans/*.md` uses and that `specstudio:plan` produces: a single file `spec/plans/<slug>.md` (not a directory), the body-metadata header block (`**Status:** Draft`, the resolved source line, `**Date:**`, `**Owner:**`, `**Supersedes:** —`, and a `**Parent:** <plan-ref>` line only when `--parent` was supplied), the `## Summary`, `## Approach`, `## Tasks`, and `## Open Questions` sections (with `<!-- TODO: ... -->` prompts where content is absent), and the adherence footer line `*This document follows the https://specscore.md/plan-specification*`. `specscore spec lint` immediately afterwards MUST report no new error-severity violations outside the scaffolded file itself. (The canonical `plan` Feature's prose currently describes an older directory-based model with lowercase statuses; lint does not enforce it and no plan follows it — see Open Questions.)

#### REQ: emits-frontmatter

The scaffold MUST emit, per the [artifact-frontmatter-convention](../../../../../../specscore/spec/features/artifact-frontmatter-convention/README.md) feature, a `format:` frontmatter field carrying the plan spec URL (`https://specscore.md/plan-specification`) and a `status:` frontmatter field mirroring the initial body `**Status:** Draft`. The footer URL and `format:` MUST agree on creation.

#### REQ: placeholder-ac-not-live

When the published Plan template contains task guidance such as
`<feature-slug>#ac:<ac-slug>`, `plan new` MUST preserve that guidance only in
an HTML comment (or omit it) after substituting the requested source Feature.
It MUST NOT emit a live `**Verifies:**` field containing the placeholder. A
Feature with no acceptance criteria MUST therefore remain a valid source for a
newly scaffolded Plan until the author adds real task coverage.

### Overwrite behavior

#### REQ: no-clobber-default

If `spec/plans/<slug>.md` already exists, the command MUST exit `1` (Conflict) with a message naming the path, unless `--force` is supplied. No partial write may occur before the collision check.

### Ancestor index materialization

#### REQ: ancestor-indexes-materialized

When `plan new` writes `spec/plans/<slug>.md`, the command MUST also materialize `spec/README.md` and `spec/plans/README.md` when they do not already exist, using the same templates as `specscore init`. Existing index prose MUST be left untouched, while the canonical Plan table is synchronized to include the new Plan's derived row. The plan file MUST NOT be written until both ancestor indexes are in place.

## Parameters

| Name | Required | Description |
|---|---|---|
| `slug` | Yes | Plan slug — becomes the file name. |
| `--feature` | One of | Source Feature slug (mutually exclusive with `--idea`). |
| `--idea` | One of | Source Idea slug (mutually exclusive with `--feature`). |
| `--parent` | No | Parent (master) plan reference — a same-repo slug or a `<repo-slug>:<slug>` cross-repo soft ref. Recorded verbatim; validated by lint, not by this verb. |
| `--title` | No | Plan title (defaults to title-cased slug). |
| `--owner` | No | Owner/author (defaults to `$USER`). |
| `--force` | No | Overwrite an existing plan file. |

## Exit codes

| Code | Condition |
|---|---|
| `0` | Plan file created |
| `1` | File already exists and `--force` not supplied |
| `2` | Missing/invalid `slug`, `--feature`/`--idea` not exactly one, or empty `--parent` value |
| `10` | Unexpected I/O failure while writing |

## Interaction with Other Features

| Feature | Interaction |
|---|---|
| [plan (CLI group)](../README.md) | Parent group. `new` is the first mutating verb in the group; `list`/`info` stay read-only. |
| [plan](../../../../../../specscore/spec/features/plan/README.md) | Conceptual source for the two source modes (Feature-sourced vs Idea-sourced). The scaffold's concrete structure follows the lint-enforced flat-file model used in practice, which currently diverges from this Feature's directory-based prose (see Open Questions), not the spec's literal section/header/status list. |
| [artifact-frontmatter-convention](../../../../../../specscore/spec/features/artifact-frontmatter-convention/README.md) | Owns the `format:`/`status:` scaffold-emission contract this verb implements for plans. |
| [cli/idea/new](../../idea/new/README.md) | Sibling create verb whose slug/no-clobber/ancestor-index/lint-clean contract this verb mirrors. |

## Acceptance Criteria

### AC: scaffolded-plan-is-lint-clean

**Requirements:** cli/plan/new#req:scaffolds-lint-clean

`specscore plan new my-plan --feature some-feature` creates `spec/plans/my-plan.md`. `specscore spec lint` immediately afterwards reports no new error-severity violations outside the scaffolded file, even though several fields contain `<!-- TODO: ... -->` prompts.

### AC: scaffold-emits-frontmatter

**Requirements:** cli/plan/new#req:emits-frontmatter

A plan scaffolded by `plan new` carries a frontmatter `format: https://specscore.md/plan-specification` and a `status: Draft` mirroring its body `**Status:** Draft`, and its adherence-footer URL matches `format:`.

### AC: source-required

**Requirements:** cli/plan/new#req:source-required

`specscore plan new my-plan` with neither `--feature` nor `--idea`, and the same command with both, each exit `2` naming the conflict; supplying exactly one succeeds.

### AC: source-without-acceptance-criteria-is-lint-clean

**Requirements:** cli/plan/new#req:scaffolds-lint-clean, cli/plan/new#req:placeholder-ac-not-live

**Given** a Feature created by `specscore feature new` with no acceptance
criteria
**When** the user runs `specscore plan new mechanical-worktree-merge --feature mechanical-worktree-merge`
**Then** the generated Plan contains no live placeholder AC reference and a
subsequent production `specscore spec lint` exits `0` before customization.

### AC: parent-recorded-verbatim

**Requirements:** cli/plan/new#req:parent-ref-optional

**Given** a project ready to scaffold a plan
**When** the user runs `specscore plan new sub-a --feature some-feature --parent specscore:master-rollout`
**Then** `spec/plans/sub-a.md` is created with a `**Parent:** specscore:master-rollout` body-metadata line recorded verbatim, the command exits `0` without resolving or scanning for that reference, and a plan scaffolded without `--parent` contains no `**Parent:**` line.

### AC: existing-file-conflict

**Requirements:** cli/plan/new#req:no-clobber-default

Running the command twice for the same slug without `--force` exits `1` on the second run and leaves the existing file untouched. With `--force`, the second run overwrites and exits `0`.

### AC: invalid-slug-rejected

**Requirements:** cli/plan/new#req:slug-format

`specscore plan new My_Plan --feature some-feature` exits `2` with a message that the slug contains invalid characters. No file is created.

### AC: ancestor-indexes-materialized

**Requirements:** cli/plan/new#req:ancestor-indexes-materialized

**Given** a project with `specscore.yaml` but no `spec/plans/` tree
**When** the user runs `specscore plan new my-plan --feature some-feature`
**Then** `spec/README.md`, `spec/plans/README.md`, and `spec/plans/my-plan.md` are created; a subsequent `specscore spec lint` reports no error-severity violations outside the new plan file; and re-running the command preserves pre-existing index prose while synchronizing canonical Plan rows.

## Open Questions

- **Canonical Plan-spec drift (cross-repo, blocks nothing here but flagged):** `specscore/spec/features/plan/README.md` still specifies a directory-based plan (`spec/plans/<slug>/README.md`), sections `Context`/`Acceptance criteria`/`Tasks`, header `Features`/`Source type`/`Source`/`Author`/`Created`, and lowercase statuses `draft`/`in_review`/`approved`. None of that matches the flat-file model lint actually enforces or that any plan uses. This verb deliberately scaffolds the real lint-clean model; reconciling the canonical Plan Feature with reality is separate work owned by the `specscore` repo.
- Should `plan new` accept a `--task "<name>"` repeatable flag to pre-seed `### Task N:` blocks, or is an empty `## Tasks` with a prompt sufficient for the scaffold?
- Should `--feature`/`--idea` validate that the named source exists and is in an Approved-family status at scaffold time, or stay purely structural (defer resolution to lint)?

---
*This document follows the https://specscore.org/feature-specification*
