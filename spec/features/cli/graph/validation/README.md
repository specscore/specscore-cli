---
format: https://specscore.org/feature-specification
status: Draft
---

# Feature: Graph Validation

> [SpecsCore.**Studio**](https://specscore.studio): | [Explore](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/graph/validation?op=explore) | [Edit](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/graph/validation?op=edit) | [Ask question](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/graph/validation?op=ask) | [Request change](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/graph/validation?op=request-change) |

**Status:** Draft
**Source Ideas:** graphspec-cli-support

## Summary

Graph validation commands check GraphSpec structure, YAML, references, IDs, names, ownership, dependencies, lifecycle, and graph consistency.

`graph lint` is the v0.2 command and the only one implemented first. `graph validate` and `graph check-refs` are rule-subset conveniences of `lint` (`--rules graph-schema-*` and `--rules graph-ref-*` respectively) and MAY ship as aliases later; `graph doctor` is staged as Later.

The v0.2 core rule set follows GraphSpec decisions 0004 and 0005: id-equals-filename-stem, id-kebab-case, no-module-prefix-in-id, reference-resolves (including `modelspec://` references once ModelSpec validation is available), ownership-derivable (artifact under a module root, no `owner:` field), dependency-direction (qualified references covered by the owning module's `dependsOn`), and relationship-owner-depends-on-endpoints.

## Synopsis

```text
specscore graph lint [--fix] [--severity <error|warning|info>] [--rules <list>] [--ignore <list>] [--format <text|yaml|json>] [--project <path>]
specscore graph validate [--schema-version <version>] [--format <text|yaml|json>] [--project <path>]
specscore graph doctor [--module <id>] [--format <text|yaml|json|md>] [--project <path>]
specscore graph check-refs [--local-only] [--include-external] [--format <text|yaml|json>] [--project <path>]
```

## Problem

GraphSpec will become useful only if authors can trust graph references and ownership boundaries. Generic Markdown lint is not enough: GraphSpec needs semantic checks for IDs, references, modules, lifecycle, dependency direction, and graph consistency.

## Behavior

### Command roles

| Command | Role |
|---|---|
| `graph lint` | CI-oriented validation of GraphSpec rules. |
| `graph validate` | Schema-oriented validation of GraphSpec artifact shape. |
| `graph doctor` | Human diagnostic report with suggested fixes and improvement opportunities. |
| `graph check-refs` | Focused reference validation, including cross-module and cross-repo links. |

#### REQ: lint-is-ci-entrypoint

`graph lint` MUST be the command intended for CI. It exits `1` when violations at or above `--severity` are found, matching `specscore spec lint`; findings of advisory rules are shown but do not count (see [advisory-findings-do-not-fail](#req-advisory-findings-do-not-fail)).

#### REQ: validate-is-schema-focused

`graph validate` MUST focus on GraphSpec artifact schema and YAML shape. It MUST NOT perform speculative architectural critique beyond the GraphSpec-defined validation rules.

#### REQ: doctor-is-diagnostic

`graph doctor` MAY include warnings, suggestions, unresolved modelling pressure points, and remediation hints. It MUST clearly distinguish normative validation errors from advisory recommendations.

#### REQ: check-refs-is-reference-focused

`graph check-refs` MUST validate reference resolution without requiring all other graph validation rules to pass. It is the fast path for authors asking "what links are broken?".

### Validation categories

Graph validation should eventually include these categories:

| Category | Examples |
|---|---|
| Structure | expected directories, file naming, required sections |
| YAML | parse errors, required frontmatter fields, unknown kind tokens |
| Identity | duplicate IDs, duplicate names within scope, id/file mismatch |
| References | broken local refs, broken cross-repo refs, unresolved module refs |
| Ownership | artifact placed under a module root, stray `owner:` field present, relationship ownership |
| Dependencies | qualified reference to a module missing from `dependsOn`, cycles |
| Lifecycle | empty or duplicate `lifecycle.states`, unknown state refs, illegal transitions if declared |
| Graph consistency | dangling relationships, inconsistent cardinality, command/event subject mismatch |
| Module consistency | missing module indexes, artifacts outside owning module, distributed-root conflicts |

#### REQ: graph-rule-prefix

GraphSpec lint rules MUST use a `graph-` prefix or a more specific `graph-<kind>-` prefix. They MUST be selectable through `--rules` and suppressible through `--ignore` using the same semantics as `spec lint`.

#### REQ: duplicate-id-detection

Graph validation MUST detect duplicate GraphSpec IDs across discovered graph roots. When duplicates occur across repositories, diagnostics MUST include both project identity and path.

#### REQ: duplicate-name-detection

Graph validation SHOULD detect duplicate display names within the same module and kind. Duplicate names across modules are allowed unless GraphSpec later forbids them.

#### REQ: ownership-validation

Ownership is derived from placement (GraphSpec decision 0005). Graph validation MUST verify that every artifact resides under a resolvable module root; artifacts outside any module root are errors. An `owner:` frontmatter field on any artifact is itself a lint violation, since it duplicates derived ownership. A module that owns zero graph artifacts (a pure structural provider whose surface is only `models/`) is legal and MUST NOT be a violation.

#### REQ: model-ref-resolution

`modelspec://` references in graph artifacts and module-qualified names inside ModelSpec sources MUST resolve per SpecsCore decision 0007, using the URL grammar of SpecsCore decision 0010 and the addressable-concept rules of SpecsCore decision 0011. The reference forms are `modelspec:///<module>[.<kind>].<Name>` (local, empty authority) and `modelspec://{host}/{org}/{repo}/<module>[.<kind>].<Name>` (cross-repo, where the last path segment is the concept and everything before it is the repository path). Resolution proceeds through the same three steps: local graph root (placement per decision 0006), then configured `specscore.yaml` `projects:` local paths, then the explicit cross-repo authority — with no implicit network fetch. Diagnostics MUST distinguish unknown module, unknown concept within a resolved module, kind-segment mismatch, and unavailable cross-repo repository. Model-level cross-module references MUST be covered by the owning module's `dependsOn`, under the same dependency-direction rule as graph-level references.

#### REQ: kind-segments-and-reserved-names

The optional kind segment `<kind>` MUST be one of `records`, `entities`, `components`, or `enums`; `records` and the earlier `entities` address the same kind, a record type. The two-segment form `<module>.<Name>` resolves against the flat record/component/enum namespace, and duplicate-concept detection runs within that one namespace. The tokens `records`, `entities`, `components`, `enums`, `collections`, and `recordsets` MUST be forbidden as ModelSpec concept names (reported as `graph-model-reserved-name`). This follows ModelSpec decisions 0018 (entity becomes record) and 0019 (collection and recordset removed, three words reserved). SpecsCore decision 0011 predates them: it lists `entities`, `components`, `enums`, `collections`, and `recordsets` and does not mention `records`, and the decision that succeeds it is not yet recorded; where they differ, this requirement states what the CLI accepts. A model that declares a `collection`, `recordset`, `column`, `projection`, `index`, or `migration` block, in a record type, component, member, enum, or at the top level, is refused (reported under `graph-model-ref-resolves`), and so is a member that carries both `record =` and `entity =`. An unknown kind token and a kind-segment mismatch (e.g. `...entities.Foo` where `Foo` is an enum) MUST be distinct, clear diagnostics. A `?ref=<git-ref>` pin MAY appear on any reference; it is advisory in v0.2 and does not change resolution. A fragment (`#<value>`) on a `modelspec://` reference addresses a named enum value (SpecsCore decision 0013): it resolves only when the referenced concept is an enum and `<value>` is one of its declared values. A fragment on a non-enum concept and an unknown enum value MUST be distinct diagnostics under `graph-model-ref-resolves`; a malformed fragment (empty, or `#` appearing twice) remains a reference-grammar error.

#### REQ: model-spelling-notice

`graph lint` MUST read ModelSpec HCL written in the current spelling (`record`, `field` in a record type, `record =` on a member) as the same model it reads when it is written in the earlier spelling (`entity`, `property`, `entity =`); a file may mix the two. It MUST report under `graph-model-deprecated-spelling` (info severity, advisory) each HCL file that uses the earlier spelling, once per file, at the line of the first earlier word, with a message that names `modelspec rewrite --write`. The notice MUST NOT change any other finding.

#### REQ: advisory-findings-do-not-fail

A finding of an advisory rule (currently only `graph-model-deprecated-spelling`) MUST be shown at its severity when `--severity` includes it, MUST appear in structured output marked `advisory: true`, and MUST NOT count toward the violations that decide the exit status: `graph lint` exits `1` only when a finding that is not advisory is at or above `--severity`. The text summary counts only non-advisory findings and reports advisory notices on their own line. Every other info finding keeps failing a `--severity info` run.

#### REQ: legacy-form-autofix

The legacy `modelspec://x.Y` form (authority present, empty path) MUST be a lint error (`graph-model-legacy-form`) carrying the exact rewrite `modelspec:///x.Y` (decision 0010). `specscore graph lint --fix` MUST apply that rewrite in artifact frontmatter/metadata/inputs, rewriting each fixed file while preserving all other bytes and reporting the fixed files the way `specscore spec lint --fix` does. `--fix` fixes only violations with a specified fixer; every other violation still reports.

#### REQ: role-labels

Relationship endpoints and event participants MAY use the decision-0012 map form `{ ref: <qualified-id>, role: <kebab-token> }` alongside the scalar form. `graph lint` MUST validate the map shape under `graph-role-labels` (error): `ref` and `role` are both required and non-empty, no other keys are allowed, and the role must be a bare lowercase kebab-case token. Labeled endpoints resolve, count against `dependsOn`, and participate in every other rule exactly as their scalar forms do.

#### REQ: ambiguous-endpoints

`graph lint` MUST warn under `graph-ambiguous-endpoints` when (a) a relationship's two endpoints carry the same reference and at least one endpoint has no role label, or (b) two event participants carry the same reference without distinguishing role labels (decision 0012). Participants distinguished by different roles MUST NOT warn.

#### REQ: rules-blocks

Entity, relationship, and command artifacts MAY carry a Tier-1 `rules:` list (SpecsCore decision 0013). `graph lint` MUST validate the block under `graph-rules-shape` (error): `rules` is a list of maps; each rule carries a bare kebab-case `id` unique within the artifact and a non-empty `text`; `refs` is an optional list of qualified graph and/or `modelspec://` references; unknown keys are rejected. Every `refs` entry MUST resolve and respect dependency direction under the existing resolution rules (`graph-reference-resolves`, `graph-model-ref-resolves`, `graph-dependency-direction`), including enum-value fragments.

#### REQ: policy-clauses

Policy artifacts (the sixth GraphSpec kind, SpecsCore decision 0013) MUST be validated under `graph-policy-shape` (error): `applies:` is required and carries exactly one of `command`, `entity`, or `relationship` — a qualified reference that resolves to an artifact of that kind. `when:` clauses each carry exactly one of `input` (only valid when `applies` names a command, and the value must name one of that command's inputs) or `is-role: {relationship, role}` (the relationship resolves to a RelationshipSpec; the role is a bare kebab-case token). `requires:` clauses are exactly one of `{entity, in-state}` (the entity resolves and `in-state` is a member of its `lifecycle.states`; an entity without a lifecycle is an error) or `actor-is: {entity, model-role}` (the entity resolves and `model-role` names a property of its ModelSpec model concept). `invariant:` clauses are only valid when `applies` names an entity; each carries `when-referenced: {entity, in-state}` (validated like `requires`) plus `then: {self-state}` where the state belongs to the applies entity's `lifecycle.states`. Every module a clause references counts against the owning module's `dependsOn` (`graph-dependency-direction`), following the same downstream-ownership rule as relationships.

#### REQ: unknown-keys

`graph lint` MUST warn under `graph-unknown-key` on any top-level frontmatter key that the artifact's placement-derived kind does not define (e.g. `lifecycle:` on a relationship), since such keys are silently ignored by tooling. Keys rejected by dedicated rules (`owner`, `fields`, `properties`) are excluded to avoid double-reporting.

#### REQ: event-reachability

`graph lint` MUST report under `graph-event-reachability` (info severity) any non-draft event that appears in no command's `possibleEvents` and declares no `sources:` key — a fact nothing can produce. Draft events are exempt: a freshly scaffolded event is always initially unreachable.

#### REQ: dependency-validation

Graph validation MUST verify that every qualified reference from an artifact targets a module listed in the owning module's `dependsOn`, and that a relationship's owning module covers both endpoint modules in its `dependsOn` closure. The CLI MUST NOT invent project-specific architecture rules beyond what GraphSpec defines unless they are configured outside the core GraphSpec validator.

#### REQ: lifecycle-validation

When an entity declares `lifecycle.states`, validation MUST check the list is non-empty and free of duplicates, and that any state reference elsewhere in the artifact resolves to a declared state. Deeper transition validation is deferred until GraphSpec defines lifecycle transition semantics.

### Integration with `specscore spec lint`

Graph validation may be called directly through `specscore graph lint` and may later be included in `specscore spec lint`.

#### REQ: graph-lint-standalone-first

The first GraphSpec validation implementation SHOULD ship as `specscore graph lint` before enabling GraphSpec rules by default in `specscore spec lint`. This avoids breaking existing repos that experiment with `spec/graph/` before GraphSpec is stable.

#### REQ: spec-lint-integration-gated

When GraphSpec rules become part of `specscore spec lint`, that integration MUST be gated by GraphSpec maturity or configuration and MUST be documented in [spec lint](../../spec/lint/README.md).

### Output

Validation output should reuse the existing lint violation shape where possible.

#### REQ: violation-shape-compatible

`graph lint` structured output SHOULD use the same violation fields as `spec lint`: path, line when available, severity, rule, message, and optional fix target. Graph-specific diagnostics MAY add stable keys such as `id`, `kind`, `module`, and `ref`.

## Dependencies

- cli/graph
- cli/spec/lint

## Acceptance Criteria

### AC: broken-reference-reported

**Requirements:** graph/validation#req:check-refs-is-reference-focused

Given a Booking relationship whose `to` reference does not resolve, `specscore graph check-refs` exits `1` and reports the artifact path, reference field, and unresolved target.

### AC: duplicate-id-reported

**Requirements:** graph/validation#req:duplicate-id-detection

Given two GraphSpec artifacts with the same `id`, `specscore graph lint` exits `1` and reports both paths.

### AC: doctor-separates-errors-from-advice

**Requirements:** graph/validation#req:doctor-is-diagnostic

Given a graph with one broken reference and one advisory modelling concern, `specscore graph doctor --format yaml` returns separate `errors` and `recommendations` sections.

## Open Questions

- Should GraphSpec expose machine-readable JSON Schemas for CLI validation?
- Should GraphSpec support semantic validation beyond structural validation in v0.1?
- Should the CLI detect architectural cycles by default or only behind `graph doctor`?
- Should command-event flow validation be structural, semantic, or advisory?
- How should GraphSpec version migrations be supported?
- Should repository-wide architectural health reports be part of `graph doctor` or a separate `graph report` command?

---
*This document follows the https://specscore.org/feature-specification*
