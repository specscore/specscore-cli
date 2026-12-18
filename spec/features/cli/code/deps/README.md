---
format: https://specscore.org/feature-specification
status: Stable
---

# Feature: Code Deps

> [SpecsCore.**Studio**](https://specscore.studio): | [Explore](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/code/deps?op=explore) | [Edit](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/code/deps?op=edit) | [Ask question](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/code/deps?op=ask) | [Request change](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/code/deps?op=request-change) |
>
> **AI skill:** [GitHub](https://github.com/specscore/ai-plugin-specscore/blob/main/skills/code/references/deps.md) · [local](../../../../../../ai-plugin-specscore/skills/code/references/deps.md) — if this command's CLI signature or behavior changes, update the linked skill to keep agents in sync.

**Status:** Stable
**Source Ideas:** —

## Summary

`specscore code deps` scans source files for typed `specscore:implements`, `specscore:verifies`, `specscore:formalizes`, and `specscore:references` directives, legacy untyped annotations, and bare SpecsCore URLs in comments. It lists the SpecsCore resources (features, plans, docs) those files depend on and can validate typed links offline.

## Synopsis

```
specscore code deps [--path <glob>] [--type <feature|plan|doc>] [--check]
```

## Problem

Authors and CI need to answer "what specs does this code claim to implement?" without reading every comment. Without a dedicated query command, the only options are grep (fragile, misses URL-only references) or opening files one by one.

## Behavior

### Inputs

The command operates on the working tree below the working directory. It reads files matching `--path` and extracts resource references from comments.

#### REQ: path-glob

`--path` MUST accept a double-star glob (e.g., `pkg/**/*.go`, `internal/cli/*.go`). The default value `**/*` matches every file in the tree.

#### REQ: ignored-files-excluded

Inside a git work tree, the files considered MUST be those git does not ignore: tracked files that exist in the working tree, plus untracked files that no `.gitignore`, `.git/info/exclude` or global excludes rule matches. Ignored files, such as build output, MUST NOT be opened. Outside a git work tree, every file below the working directory is considered. `--path` then filters this set.

#### REQ: oversized-line-skipped

A file containing a line longer than the scanner's 64 KiB line limit MUST be skipped as a whole: it contributes no references, and the command prints one warning to stderr naming the file. A skipped file MUST NOT abort the scan, change stdout, or change the exit code.

#### REQ: type-filter

`--type` MAY be one of `feature`, `plan`, or `doc`. When set, results MUST be filtered to the given resource type. When omitted, results include all types. Any other value is a `2` (InvalidArgs) error.

#### REQ: offline-requirement-citation-check

`--check` validates Feature citations only from the current project or explicit local `projects:` mirrors. A `#REQ:<id>` fragment resolves to exactly one non-fenced `#### REQ: <id>` heading; authority identity must match the mirror's `project.host`, `project.org`, and `project.repo`. Missing, renamed, duplicate, malformed, unavailable, or mismatched targets fail. No network fetch occurs. A `?ref=` pin is accepted only when the local checkout HEAD is that revision, and is read from that commit. Feature citations without fragments check resource existence; Plan and doc citations remain listed but have no REQ-anchor check.

#### REQ: offline-typed-source-link-check

`--check` MUST parse typed `implements`, `verifies`, `formalizes`, and `references` directives before validating their targets. `implements` MUST target a Feature REQ. `verifies` MUST target a Feature AC or REQ. `formalizes` MUST target a Feature REQ or AC; it is recorded with its file and line without parsing the formal language, and it never counts as implementation or verification. Feature `#req:<id>` fragments MUST resolve to exactly one non-fenced `#### REQ: <id>` heading, and `#ac:<id>` fragments to exactly one non-fenced Acceptance Criteria heading for `<id>` in any form `spec lint` accepts ([cli/spec/lint/ac-heading-format#req:canonical-form](../../spec/lint/ac-heading-format/README.md#req-canonical-form): `### AC: <id>`, or `### AC: <id> (verifies ...)`; a line indented as a Markdown code block is not a heading, per [cli/spec/lint/ac-heading-format#req:trigger-scope](../../spec/lint/ac-heading-format/README.md#req-trigger-scope)), in the current project or an explicit local mirror. The checker MUST use the same heading definition as that lint rule, not a second copy, so a heading lint accepts is never an unresolvable citation target and a heading lint rejects never resolves. Fragment kind matching is case-insensitive so canonical lowercase typed links and legacy uppercase links resolve identically. Invalid relation/target pairs and missing, renamed, duplicate, malformed, unavailable, or identity-mismatched anchors fail deterministically without a network request. Plan and doc citations remain listing-only.

#### REQ: nested-project-resolution

`--check` MUST resolve each file's citations against the nearest project enclosing that file: the closest directory between the file and the working directory that holds a `specscore.yaml`, else the working directory's project. A short form (`specscore:feature/<slug>`) is relative to that project. A same-repository URL is relative to the repository root, so a Feature of a project nested at `<dir>` is addressed as `<dir>/spec/features/<slug>`; that path shape is a Feature wherever it appears, with no file context needed (the leftmost `spec/features/` segment starts the Feature tree, and `docs/` and `spec/plans/` paths keep their own types). A nested path resolves only when `<dir>` holds a `specscore.yaml`; otherwise the citation fails as naming no project. A project's identity is the `project.host`, `project.org` and `project.repo` it declares, each one it leaves out taken from its git origin (the source-references format's `git-remote-default` rule). A project whose identity is not its git origin's, such as a vendored copy or a fixture, is a repository of its own, and so is a project outside git. A project found by its `spec/features/` tree, with no `specscore.yaml`, is the directory that holds its `spec/`. A `?ref=` pin reads the Feature's repository-relative path from that commit.

#### REQ: formalizes-reverse-index

The listing MUST end with a `formalizes:` section when at least one valid `formalizes` directive was found: for each REQ or AC that a directive formalizes, the target followed by every directive location as `<file>:<line>`, sorted by target, then file, then line. Links that name the same REQ or AC share one row however they are spelled (a short form and a same-repository URL), and the same short form in two nested projects is two rows. The section is derived from the source on every run; a requirement file carries no hand-maintained copy ([source-references#req:formalizes-reverse-index](https://github.com/specscore/specscore/blob/main/spec/features/source-references/README.md)). It lists no declaration names, because the formal provider's check attaches them. A tree with no `formalizes` directive MUST print exactly what it printed before, and `--type plan` or `--type doc` leaves the section out.

#### REQ: formal-config-checked

`--check` MUST fail with exit `4` when the project's `specscore.yaml` carries a `formal:` block that breaks [repo-config#req:formal-block-shape](https://github.com/specscore/specscore/blob/main/spec/features/repo-config/README.md), naming the offending entry. The check covers the working directory's project and every project that holds a scanned file, nested ones included, whichever directory the command runs from. A nested project that shares its checkout's origin identity resolves `formal.projects` paths from the checkout root; a standalone or independently identified project, from its own directory. The `formal.projects` boundary is stricter than the one source links use: a project with no repository identity (no origin and none declared) is bounded by its own directory there, while link resolution treats it as part of its checkout. A project with no `formal:` block MUST behave exactly as it did before, and no formal toolchain is needed.

### Sources matched

The scanner recognizes two forms of reference in comments:

1. `specscore:` annotations as defined by the [source-references](../../../source-references/README.md) feature.
2. Bare `https://specscore.org/...` URLs.

#### REQ: both-forms

The scanner MUST detect both forms. A reference that appears in either form MUST be reported exactly once per source file.

#### REQ: prefix-body-whitespace

The scanner MUST accept optional whitespace between the annotation prefix colon and the reference body: `// specscore: feature/x` MUST resolve identically to `// specscore:feature/x`. An annotation whose reference body cannot resolve locally MUST still be listed as a dependency (resolution is by convention, not filtered against the local spec tree).

### Output

Output lists, per source file, the resources it depends on.

#### REQ: stable-output

Output MUST be stable for the same working tree across runs — files sorted, references within a file sorted. This makes the output safe to diff in CI.

## Parameters

None. All inputs are flags.

## Exit codes

Standard CLI exit codes (see [parent](../../README.md#shared-exit-code-contract)). The ones this command can return:

| Code | Condition |
|---|---|
| `0` | Scan completed (zero or more references reported) |
| `2` | `--type` or `--path` is invalid, or a positional argument is given (the command takes none) |
| `4` | `--check` found one or more invalid Feature citations; diagnostics are sorted by source file and canonical reference. |
| `10` | Unexpected I/O failure while scanning |

## Interaction with Other Features

| Feature | Interaction |
|---|---|
| [source-references](../../../source-references/README.md) | Defines the annotation syntax this command parses. |
| [CodeGrapher](https://github.com/code-grapher/codegrapher) | Attaches accepted typed directives to parsed source symbols; `code deps --check` validates the same directive targets before CodeGrapher projects them. |

## Acceptance Criteria

### AC: path-filter-works

**Requirements:** cli/code/deps#req:path-glob

Supplying `--path pkg/**/*.go` restricts the scan to Go files under `pkg/`. Files outside the glob are not opened.

### AC: ignored-build-output-not-scanned

**Requirements:** cli/code/deps#req:ignored-files-excluded

**Given** a git work tree whose `.gitignore` excludes `/.lake/`, with compiled output under `.lake/build/bin/`, plus a tracked file, an untracked file that is not ignored, and a tracked file deleted from the working tree

**When** `specscore code deps` runs from the repository root or from a subdirectory

**Then** it reads the tracked and the untracked files, and never the ignored output or the deleted file. Outside a git work tree the same command reads every file.

### AC: oversized-file-skipped-with-warning

**Requirements:** cli/code/deps#req:oversized-line-skipped

**Given** a file that is not ignored and has a line longer than 64 KiB

**When** `specscore code deps --check` runs

**Then** stderr carries `warning: <file>: skipped: a line is longer than the 64 KiB scan limit`, the file contributes no references, the other files are still listed and checked, and the exit code is unchanged.

### AC: type-filter-works

**Requirements:** cli/code/deps#req:type-filter

Supplying `--type feature` causes the output to contain only feature references; `plan` and `doc` references are suppressed. An invalid `--type` value exits `2`.

### AC: both-annotation-and-url-detected

**Requirements:** cli/code/deps#req:both-forms

A file containing both a `specscore:` annotation and a bare `https://specscore.org/...` URL in comments reports the referenced resources without duplication.

### AC: whitespace-after-prefix-tolerated

**Requirements:** cli/code/deps#req:prefix-body-whitespace

A comment `// specscore: feature/column-validation` (a space between the colon and the body) reports `spec/features/column-validation`, identical to the no-space `// specscore:feature/column-validation` form. The dependency is listed even when the feature resolves to another repo's spec tree.

### AC: offline-requirement-citations-checked

**Requirements:** cli/code/deps#req:offline-requirement-citation-check

**Given** source code cites same-repo or configured local cross-repo Features with `#REQ:<id>`

**When** `specscore code deps --check` runs

**Then** exact headings pass; renamed/deleted, duplicate, malformed, missing-mirror, and identity-mismatched citations exit `4` with deterministic file-and-reference diagnostics, without a network request.

### AC: typed-implementation-and-test-links-checked

**Requirements:** cli/code/deps#req:offline-typed-source-link-check

**Given** implementation code carries `specscore:implements ...#req:<id>` and an executable test carries `specscore:verifies ...#ac:<id>` using canonical lowercase fragments

**When** `specscore code deps --check` scans the changed source and test scope

**Then** it lists both Feature targets, accepts each exact live REQ and AC, and rejects a missing anchor or an invalid relation/target pair with a deterministic source diagnostic, without fetching or scanning unrelated repositories.

### AC: ac-citations-accept-lint-heading-forms

**Requirements:** cli/code/deps#req:offline-typed-source-link-check

**Given** a Feature whose Acceptance Criteria headings use each form `spec lint` accepts (`### AC: <id>` and `### AC: <id> (verifies REQ:<req>)`) and forms it rejects (for example a doubled space, an uppercase id such as `### AC: Total-Visible` cited as `#ac:Total-Visible`, or trailing text), plus an AC heading line indented as a Markdown code block (four or more columns, or a tab), and a test citing each with `specscore:verifies ...#ac:<id>`

**When** `specscore code deps --check` and `specscore spec lint --rules=ac-heading-format` run on the same tree

**Then** for every heading the two agree: a heading lint accepts resolves and `--check` exits `0`, and a heading lint rejects does not resolve and `--check` exits `4` naming the citation. A line indented as a code block is not a heading for either tool: `spec lint` neither flags nor rewrites it, and `--check` does not resolve it (exit `4` naming the citation).

### AC: nested-project-links-resolve

**Requirements:** cli/code/deps#req:nested-project-resolution

**Given** a git repository whose root project has a Feature `core`, a project nested at `examples/w` with its own `specscore.yaml` and a Feature `credit`, a directory `examples/stray/spec/features/x` with no `specscore.yaml`, and source under `examples/w/go/` that cites `https://specscore.org/<host>/<org>/<repo>/examples/w/spec/features/credit#req:paid`

**When** `specscore code deps --check --path 'examples/w/go/**/*.go'` runs from the repository root, or `specscore code deps --check` runs inside `examples/w`

**Then** both exit `0`, the listing keeps the repository-relative address, and `--type feature` lists it. From the nested project the short form `feature/credit#req:paid`, a `?ref=` pin of the checked-out commit, and the root URL `spec/features/core#req:base` resolve too. A missing anchor in the nested Feature exits `4`, and a URL into `examples/stray/` fails as naming no project.

### AC: formalizes-links-checked-and-indexed

**Requirements:** cli/code/deps#req:offline-typed-source-link-check, cli/code/deps#req:formalizes-reverse-index

**Given** a Lean file whose proposition doc comments carry `-- specscore:formalizes <target>` lines for live Feature REQs, two propositions linking the same REQ, a Markdown file with one such line, a short link and a full URL to one REQ, the same short link in two nested projects, a link to a missing REQ, a link to a plan, and a project with no `formalizes` directive

**When** `specscore code deps --check` runs

**Then** the live links are accepted and listed per REQ with each file and line, sorted; a short link and a URL to one REQ share a row, and the two nested projects get separate rows; the missing REQ and the plan target exit `4` with a diagnostic naming the file and, for a `formalizes` directive, its own line (`file:3,8:` when several name it), while a citation no `formalizes` directive names is reported by file alone, as before, and no "unknown source relation"; a `formalizes` link does not satisfy `verifies` or `implements` coverage; and the project with no such directive prints what it printed before.

### AC: formal-config-errors-fail-check

**Requirements:** cli/code/deps#req:formal-config-checked

**Given** a project whose `specscore.yaml` has a malformed `formal:` block (including a project nested below the working directory), and one whose `formal:` block is well formed or absent

**When** `specscore code deps --check` runs in each

**Then** the malformed one exits `4` naming its `specscore.yaml` and the offending entry, from the repository root as from inside the project; the others are unaffected.

## Open Questions

- Should `--path` accept a comma-separated list of globs for unions (e.g., `pkg/**/*.go,internal/**/*.go`) or should the current single-glob behavior stay, requiring callers to run the command twice?

---
*This document follows the https://specscore.org/feature-specification*
