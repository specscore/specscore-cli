---
format: https://specscore.org/feature-specification
status: Stable
---

# Feature: Version

> [SpecsCore.**Studio**](https://specscore.studio): | [Explore](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/version?op=explore) | [Edit](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/version?op=edit) | [Ask question](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/version?op=ask) | [Request change](https://specscore.studio/app/github.com/specscore/specscore-cli/spec/features/cli/version?op=request-change) |

**Status:** Stable
**Source Ideas:** —

## Summary

`specscore version` and `specscore --version` (with its `-v` short alias) report the CLI's build identity. The subcommand prints the version, commit, and build date on a single line for humans and bug reports. The flag prints only the bare semver so scripts, installers, and CI gates can consume it without parsing.

## Synopsis

```
specscore version
specscore version --json
specscore --version
specscore -v
```

## Problem

Users, install scripts, and support workflows need a reliable way to identify which `specscore` binary is running. Two things typically go wrong when this is not specified:

- **Inconsistent surfaces.** A CLI that only ships `--version` forces humans to read a terse, context-free string. A CLI that only ships a `version` subcommand forces scripts to parse a multi-field line. Shipping both without pinning their formats leads to drift when one is changed and the other is not.
- **Unstable output format.** Users write regexes against version output. When the format changes — extra prose, a `v` prefix, a reordered field — those regexes break. Without a spec, every release is free to change the shape of the output.

Pinning both surfaces keeps humans and scripts from stepping on each other.

## Behavior

### Two output surfaces

The CLI exposes version information through two distinct surfaces that serve different audiences but read from the same underlying values.

| Surface | Audience | Output shape |
|---|---|---|
| `specscore version` | Humans, bug reports, support | `specscore <version> (<commit>) <date>` |
| `specscore --version` / `-v` | Scripts, installers, CI | `<version>` |

#### REQ: subcommand-output

`specscore version` MUST print a single line of the form:

```
specscore <version> (<commit>) <date>
```

`<version>` is the bare semver (see [REQ: no-v-prefix](#req-no-v-prefix)). `<commit>` is the full git commit SHA the binary was built from. `<date>` is the build timestamp in RFC 3339 / ISO 8601 form. The line MUST end with a single trailing newline.

#### REQ: flag-output

`specscore --version` MUST print only the bare semver on a single line, terminated by a newline. The output MUST NOT include the program name, the commit, the build date, or any other decoration. A caller MUST be able to consume the output with `$(specscore --version)` and receive exactly the version string.

#### REQ: short-flag

`-v` MUST be accepted as a short alias for `--version` and MUST produce identical output.

#### REQ: json-output

`specscore version --json` MUST print exactly one JSON object to stdout and
nothing else, and exit `0`. The object is `buildinfo.VersionJSON` — the
fleet-wide `version --json` contract owned by
[strongo/cli-helpers: CLI Install Command Library](https://specscore.studio/app/github.com/strongo/cli-helpers/spec/features/cli-install?op=explore)'s
`cli-install#req:version-json-contract` — carrying `name` (equal to
specscore's catalog id, `"specscore"`), `version`, `commit`, `date`, and
`date_source`. `--json` is the fleet-wide probe flag, independent of any
`--format` flag other specscore commands offer; specscore's `version`
subcommand has no `--format` flag of its own. This surface is wired by
`github.com/strongo/buildinfo/fangcmd.Wire` — the same wiring point as
[REQ: subcommand-output](#req-subcommand-output) — so it can never disagree
with the plain `version` and `--version` surfaces on the same build's
identity.

`--json` MUST perform no network I/O, write or create no files, start no
daemons, run no update checks, and emit no telemetry — including the
start/exit telemetry event every other specscore command sends
(`cli-install#req:version-json-side-effect-free`) — so that a fleet CLI
probing an installed specscore is safe to repeat.

#### REQ: no-v-prefix

The `<version>` field MUST NOT carry a leading `v`. `0.11.0` is correct; `v0.11.0` is not. This holds on both surfaces. The `v` prefix remains on git tags, release filenames, and the `SPECSCORE_VERSION` install variable — those are outside the scope of CLI output.

The convention matches the broader Go ecosystem: `go version`, `gh --version`, `docker version`, `hugo version`, and `kubectl` client version all print bare semver even though their tags carry `v`.

### Build-time value injection

The version, commit, and date fields are populated at build time and baked into the binary.

#### REQ: ldflag-injection

The three values MUST be injected via Go linker flags against the package-level `var` symbols in the shared build-identity module `github.com/strongo/buildinfo`, which `internal/cli` wires up via `buildinfo.Get("specscore")` (resolved once at package-init time):

```
-X github.com/strongo/buildinfo.version=<semver>
-X github.com/strongo/buildinfo.commit=<full-sha>
-X github.com/strongo/buildinfo.date=<rfc3339>
```

A release build MUST supply all three. The release workflow (goreleaser / equivalent) is the canonical producer of these values; see `.goreleaser.yml`'s `ldflags` block, which passes `{{.Version}}`, `{{.FullCommit}}` (the full SHA, not GoReleaser's short-SHA `{{.Commit}}`), and `{{.Date}}`.

#### REQ: published-artifact-revalidation

The repository MUST provide a manually dispatched, validation-only workflow that accepts one exact existing release tag and executes the published archive's `specscore --version` command. It MUST call a reusable workflow whose maximum permission is `contents: read`, pass `specscore` as the explicit expected executable, and use only the requested tag when downloading release assets. It MUST NOT call the write-capable release workflow, create a tag, run GoReleaser, publish a release, or install a Homebrew cask. This preserves a safe way to revalidate an already published SpecsCore CLI artifact after a shared CI repair without creating a new release or granting publication permission to validation.

#### REQ: default-placeholders

When the binary is built without `-ldflags` (typical of `go run`, `go build` during development, or `go install` from a consumer), `github.com/strongo/buildinfo`'s `Get` MUST fall back to `runtime/debug.ReadBuildInfo()` for whichever of version, commit, and date the linker left unset, and MUST NOT error or panic when version information is missing.

`ReadBuildInfo()` resolves real values whenever any VCS information is available to the Go toolchain at build time — which is the common case for any `go build`/`go run`/`go install` invoked inside a git checkout:

- **Version** comes from the main module's resolved version: the exact tag (e.g. `0.37.12`) when the build commit is exactly on a clean, tagged commit; otherwise a Go pseudo-version derived from the nearest tag, commit timestamp, and short SHA (e.g. `0.37.13-0.20260831115230-0532fcee7af1`).
- **Commit** comes from the `vcs.revision` build setting — the full commit SHA.
- **Date** comes from the `vcs.time` build setting — the commit's timestamp, not the build's wall-clock time.
- If the working tree has uncommitted changes (`vcs.modified=true`), a `+dirty` suffix is appended to both the version and the commit (each independently, per Go's and buildinfo's own dirty-marking — e.g. `0.37.13-0.20260831115230-0532fcee7af1+dirty` and `0532fcee7af1ba6483a10b08e506a19616bd3908+dirty`).

Only when `ReadBuildInfo()` itself cannot resolve anything at all — no VCS metadata reachable by the Go toolchain, e.g. a build outside any git checkout or with `-buildvcs=false` — MUST the fields fall back to genuine placeholders: `version="dev"`, with commit and date left empty (rendered as the word `unknown` by the `version` subcommand's formatter; see below). The CLI MUST NOT error in this case either — this is the terminal fallback, not an error condition.

A binary built this way therefore prints, depending on which fallback tier applies:

- Inside a git checkout exactly on a clean tag: `specscore --version` → `0.37.12`; `specscore version` → `specscore 0.37.12 (0532fcee7af1ba6483a10b08e506a19616bd3908) 2026-08-31T10:36:37Z`.
- Inside a git checkout not exactly on a tag (or with a dirty tree): `specscore --version` → a pseudo-version such as `0.37.13-0.20260831115230-0532fcee7af1`; `specscore version` → `specscore 0.37.13-0.20260831115230-0532fcee7af1 (0532fcee7af1ba6483a10b08e506a19616bd3908) 2026-08-31T11:52:30Z`.
- With no VCS information resolvable at all: `specscore --version` → `dev`; `specscore version` → `specscore dev (unknown) unknown`.

### No public API

Version information is read-only and confined to the CLI.

#### REQ: no-public-api

The `pkg/` tree MUST NOT expose version, commit, or date values. Consumers that import `specscore` as a library depend on the Go module version, not the CLI's build-time metadata.

## Parameters

None. Neither the subcommand nor the flag accepts arguments.

## Exit codes

| Exit code | Meaning |
|---|---|
| `0` | Success (always, for both surfaces) |

The version command cannot fail under normal operation — missing ldflags-stamped build metadata falls back to VCS-derived values or, failing that, to placeholders (see [REQ: default-placeholders](#req-default-placeholders)) rather than erroring. Exits other than `0` indicate an unexpected runtime fault in the CLI itself, handled by the shared error path defined in the [CLI parent feature](../README.md).

## Interaction with Other Features

| Feature | Interaction |
|---|---|
| [CLI](../README.md) | Parent feature. `version` inherits any shared CLI conventions introduced there. |
| [Project Definition](../../project-definition/README.md) | Unrelated. The CLI version is a property of the binary, not of the spec repo it operates on. A spec repo does not pin a CLI version. |
| [`install` skill](https://github.com/specscore/ai-plugin-specscore/blob/main/skills/install/SKILL.md) (ai-plugin-specscore) | Uses `specscore --version` as its post-install verification step; depends on the bare-semver shape pinned by [REQ: flag-output](#req-flag-output). |

The installation documentation in `docs/installation.md` shows users how to verify a successful install by matching the shape defined in [REQ: subcommand-output](#req-subcommand-output). Changes to that format MUST be reflected in the installation docs.

## Acceptance Criteria

### AC: surfaces-agree

**Requirements:** cli/version#req:subcommand-output, cli/version#req:flag-output, cli/version#req:short-flag

`specscore version`, `specscore --version`, and `specscore -v` all print the same version string (with different surrounding context). The flag surfaces print only the bare semver; the subcommand adds commit and date in parentheses.

### AC: scripting-friendly-flag

**Requirements:** cli/version#req:flag-output, cli/version#req:no-v-prefix

`$(specscore --version)` yields a single bare semver with no prefix, no program name, no commit, no trailing whitespace beyond a single newline — safe to feed directly into semver comparators, installer version checks, and CI gates.

### AC: dev-build-works

**Requirements:** cli/version#req:default-placeholders

A `specscore` binary built without `-ldflags` exits `0` and never errors or panics because version metadata is missing. What it prints depends on what `runtime/debug.ReadBuildInfo()` can resolve:

- Built inside a git checkout (e.g., `go run ./cmd/specscore --version` from this repo), it reports real VCS-derived values, not placeholders: the exact tag when the checkout is exactly on a clean tag, otherwise a Go pseudo-version (with a `+dirty` suffix when the tree has uncommitted changes), alongside the real commit SHA and commit timestamp.
- Only with no VCS information resolvable at all (e.g. built with `-buildvcs=false` or outside any git checkout) does it fall back to genuine placeholders: `specscore --version` prints `dev`; `specscore version` prints `specscore dev (unknown) unknown`.

### AC: go-idiom-format

**Requirements:** cli/version#req:no-v-prefix

Version output follows Go-ecosystem convention: no `v` prefix on the printed number, even though the underlying git tag is `v`-prefixed. Any CLI output containing `v0.` or `v1.` at the start of the version field is a regression.

### AC: json-is-uniform-and-quiet

**Requirements:** cli/version#req:json-output

**Given** a specscore binary built with release ldflags and, separately, a plain `go build`, with telemetry configured and no network access
**When** the user runs `specscore version --json` against each
**Then** stdout is exactly one JSON object whose `name` is `"specscore"`, `date_source` is `build` for the stamped build and `commit`/`date_source` empty or `commit` for the plain build, no network connection or file write occurs, and no telemetry event is emitted — verified by comparing against the events a plain `specscore version` invocation (without `--json`) does emit.

### AC: published-artifact-revalidation

**Requirements:** cli/version#req:flag-output, cli/version#req:published-artifact-revalidation

Dispatching the validation-only workflow with an existing SpecsCore CLI release tag starts successfully with only `contents: read`, downloads that exact published archive, and runs `specscore --version`. The workflow does not call the release workflow, create a tag or release, run GoReleaser, or execute the Homebrew-cask layer.

## Open Questions

- Should the build-date field have a normative time-zone requirement (UTC only) to make output reproducible across release machines, or is any valid RFC 3339 value acceptable?

---
*This document follows the https://specscore.org/feature-specification*
