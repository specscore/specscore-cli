# specscore-cli — Maintainer Notes

Internal notes for anyone (human or AI agent) working on the CLI itself. User-facing docs live in [`README.md`](README.md). The companion spec repo is [`specscore`](https://github.com/specscore/specscore) — its `AGENTS.md` covers the SpecsCore **format**; this file covers the **tool**.

## Repository scope

Go CLI that implements `specscore` — lint, query, scaffold, and lifecycle-transition commands over SpecsCore-formatted specifications. Spec for each subcommand lives in `spec/features/cli/<verb>/`; implementation in `cmd/`, `internal/cli/`, `pkg/`.

`lean/` is a separate Lake package, the SpecsCore Lean check ([lean/README.md](lean/README.md)), versioned with this repository's tags. It is not part of the Go module: `.github/workflows/lean-check.yml` builds and tests it and, on a push, runs the consumers' reusable workflow (`lean-check-reusable.yml`) on its fixture. It runs on every push, because `release.yml` requires it, and decides inside (`lean/ci/changed.sh`) whether a commit touches `lean/` or these workflows. Its fixtures write a `-- FORMALIZES <url>` placeholder instead of a `formalizes` directive line, so `code deps --check` does not read them as citations of this tree.

## Build, test, lint

- `go build ./...` — sanity check the build.
- `go test ./...` — full test suite (≈10–15s).
- `gofmt -l .` — every commit MUST be gofmt-clean (Go CI gates on this).
- `go build -o /tmp/specscore ./cmd/specscore && /tmp/specscore spec lint` — dogfood against the repo's own spec tree.
- `/tmp/specscore code deps --check > /dev/null` — every `specscore:` citation in source and tests must resolve against this tree (CI's dogfood job runs it). Test fixtures that contain annotation text must not put `// specscore:` at the start of a source line (build the fixture as a one-line string or by concatenation), or the check reads them as real citations.

## Release workflow

Releases are continuous. Every merge to `main` runs `release.yml`, which delegates to the shared `strongo/cicd` release workflow: it infers the bump from the conventional commits since the last tag (`feat:` → minor, `fix:` → patch; `chore:`/`ci:`/`docs:`/`refactor:` release nothing; a breaking change is capped to a minor bump while pre-1.0), then tags, builds, signs, and publishes via GoReleaser — blocked while `Go CI` is red for that commit (tag only commits already on `main`; `go-ci.yml` has no tag trigger). Pushing an explicit `vX.Y.Z` tag releases exactly that version. There is no dispatch input to pick a bump level or version: `gh workflow run release.yml` only re-runs the merge path for the head of `main`, i.e. it is a retry, not a release trigger. Details in the README's [Releasing](README.md#releasing) section.

After release, install with `curl -fsSL https://specscore.org/install/get-cli | sh` and verify `specscore --version` matches.

## Shipping a convention change

Convention changes (renamed sections, tightened rules, new required fields) coordinate across two repos and have a load-bearing gotcha: **CI in downstream repos pins `SPECSCORE_VERSION`**. If the pin lags behind a convention change, CI silently runs the old CLI against new artifacts. The `dogfood-version-bump` lint rule (`pkg/lint/dogfood_version.go`, warning severity) surfaces this drift, but the workflow below avoids it in the first place.

When changing a convention:

1. **Spec the change in the meta-spec** (`specscore` repo). Update the entity Features, indexes, AGENTS.md if relevant. PR + merge to main.
2. **Implement in the CLI** (this repo). Update lint rules, scaffolders, parsers, tests. Include spec edits to `spec/features/cli/spec/lint/README.md` if a new REQ or AC is added.
3. **Release the CLI** — merging step 2 to `main` with a `feat:`/`fix:` commit releases it automatically. Wait for the new tag to publish.
4. **Bump the pin** — every downstream repo's `.github/workflows/dogfood.yml` needs `SPECSCORE_VERSION: vNEW`. Start with `specscore` itself; sibling repos (`specstudio-skills`, `ai-plugin-specscore`, etc.) follow. Each bump is its own commit per the "`# bump intentionally via PR`" convention.
5. **Migrate existing artifacts** by running `specscore spec lint --fix` in each touched repo. Commit the mechanical rewrites.

Steps 1–3 are the same-PR critical path inside this repo + spec repo. Steps 4–5 are repeated per downstream consumer.

## Lint rules and the spec

Lint rules in `pkg/lint/*.go` are spec-anchored: every rule's behavior is described as REQs and ACs in `spec/features/cli/spec/lint/README.md` (or a child Feature like `plan-rules/`). When changing rule behavior, update the spec in the same commit. The dogfood lint job will fail if the spec and the rule disagree about, e.g., severity or message text — that's intentional.

## Citing acceptance criteria in tests

A test that covers an acceptance criterion names it with a `specscore:verifies` annotation in a comment, giving the Feature path and the AC id: `// specscore:verifies feature/<feature-path>#ac:<ac-id>` (for example `// specscore:verifies feature/cli/code/deps#ac:path-filter-works`), followed by any prose on the same line. Two parser constraints: the comment must start with `specscore:` (`// specscore:verifies ...`; a line with prose before `specscore:` is silently ignored), and the target ends at the first whitespace, so separate the AC id from trailing prose or punctuation with a space (`#ac:<ac-id> — <prose>`, never `#ac:<ac-id>:` or `#ac:<ac-id>.`, which name a different, non-existent id). Use one annotation line per AC. The short `// AC: <id>` form does not name the Feature, so the `feature-ac-test-coverage` lint rule ([spec](spec/features/cli/spec/lint/ac-test-coverage/README.md)) cannot count it; do not add new ones. Annotate only a test that really exercises the AC: its body must reach the code path the AC describes and assert the AC's defining outcome (for example the exit code, the unchanged tree, or the written-back file the AC names). A test that only checks static metadata, a helper, or a registration map does not cover it. Existing `// AC:` comments are unverified claims, so review each one before converting it (three review rounds of specscore-cli#234 found more than 25 false or vacuous ones).
