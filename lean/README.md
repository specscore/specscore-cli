# specscore-lean-check: the SpecsCore Lean check

A Lake package for Lean 4.35 or later (pinned here to `leanprover/lean4:v4.36.0`; it uses only the toolchain's own Lean and Lake libraries, no Mathlib) that checks a Lean formal model the way [formal-specifications](https://github.com/specscore/specscore/blob/main/spec/features/formal-specifications/README.md) requires, and prints the provider check output that Rehearse records as model evidence ([rehearse-differential `model-evidence-record`](https://github.com/specscore/specscore/blob/main/spec/features/rehearse-differential/README.md)).

A green build is not a proof. `sorry` is only a warning, a custom axiom produces no diagnostic at all, and an `unsafe def`, a vacuous theorem or a weakened statement all compile with exit code 0. This check:

1. runs Lean's own kernel check, `lake check`, in its Linux `bwrap` sandbox. Exit 2 ("could not start": no Linux namespaces, no `bwrap`, no `lake-manifest.json`) is **inconclusive**, never pass;
2. refuses to reach a verdict on an unpinned project (no `lean-toolchain` naming this toolchain, no `lake-manifest.json`, a git dependency without a commit hash, an absolute path dependency), on a toolchain older than 4.35, on compiled modules that are missing or older than their sources, or on anything `lake check` did not replay (below);
3. loads the compiled modules and audits every declaration whose doc comment carries a `formalizes` directive line, read from the compiled environment rather than from source text;
4. prints one JSON report and exits `0` pass, `1` fail, `2` inconclusive (`3` for a usage error, with no report).

The audit is ported from the reviewed proof of concept, [`examples/lean-wallet`](https://github.com/specscore/specscore/tree/main/examples/lean-wallet) in `specscore/specscore`, with the same fingerprints and model digests.

## Use it

Add the package to your formal project's `lakefile.toml`, pinned to a `specscore-cli` tag:

```toml
[[require]]
name = "specscore"
git = "https://github.com/specscore/specscore-cli"
rev = "<specscore-cli tag>"
subDir = "lean"
```

Link each proposition to the requirement it formalizes with a line in its doc comment, as a `-- specscore:formalizes <REQ or AC URL>` line on its own, and give every proposition with a hypothesis a `<name>.nonvacuous` witness. Then, from the project's root:

```bash
lake build                       # your default targets
lake exe specscore-lean-check --write-approvals formal-approvals.json MyModel   # first time
# a person reviews formal-approvals.json and commits it; from then on:
lake exe specscore-lean-check --approvals formal-approvals.json MyModel
```

| Option | Meaning |
|---|---|
| `--approvals FILE` | The approval record. Without it no linked declaration is approved, so the result cannot be pass. |
| `--write-approvals FILE` | Write the approval record for the current declarations: statement fingerprint, model digest, statement and links. Never edit it by hand. |
| `--project-path PATH` | The formal project's path in its repository, copied into the report. |
| `--kernel-check-only` | Run `lake check` and report it; load no compiled module. |
| `--kernel-check-report FILE` | Take the kernel check from a `--kernel-check-only` report instead of running it, so the audit can run in a separate sandbox. A report from another toolchain is inconclusive. |
| `--skip-kernel-check` | Audit only. The result is then at best inconclusive. |

## The report

Facts per declaration, and no `evidence_class`: Rehearse derives that, and rejects provider output that supplies one. Keys are snake_case.

```json
{
  "provider": "lean4",
  "toolchain": "4.36.0",
  "project": "specs/credits/formal",
  "modules": ["Credits"],
  "policy": { "id": "lean4-default", "allowed_axioms": ["propext", "Classical.choice", "Quot.sound"],
              "require_theorem": true, "require_nonvacuity_witness": true },
  "approvals": "formal-approvals.json",
  "kernel_check": { "command": "lake check", "source": "run", "exit_code": 0, "result": "pass", "reason": null },
  "declarations": [{
    "declaration": "Credits.reserve_le_balance", "kind": "theorem",
    "formalizes": ["<REQ or AC URL>"], "statement": "…",
    "fingerprint": "9f2c…", "approved_fingerprint": "9f2c…",
    "model": "41ab…", "approved_model": "41ab…", "model_deps": ["Credits.reserve", "…"],
    "axioms": ["propext"], "placeholders": false, "nonvacuous": true,
    "violations": [], "result": "pass"
  }],
  "violations": [],
  "inconclusive": [],
  "result": "pass"
}
```

`violations` at the top level are policy failures that belong to no single declaration: `approved-proposition-missing:<name>`, `toolchain-changed-since-approval:<old>-><new>`, `project-csimp-rewrites-toolchain:<theorem>`, `no-linked-declarations`, `kernel-check-rejected`. `inconclusive` lists why no verdict was possible: for example `kernel-check-could-not-start`, `sandbox-unavailable`, `toolchain-missing:lake-could-not-be-run`, `dependencies-not-pinned:<package>`, `toolchain-mismatch:<pinned>!=<running>`, `modules-not-built-or-stale`, `kernel-check-not-run`, `module-not-kernel-checked:<module>`, `kernel-replay-unknown:<why>`.

### What the kernel check covers

`lake check` builds the project's default targets in its sandbox and replays, through the kernel, the modules those targets select (each default library's globs, each default executable's root) and every module they import. Other modules are built on demand but never replayed. So every module that holds a linked declaration, its `<name>.nonvacuous` witness or a model definition behind its statement must be in that set; each one that is not is named as `module-not-kernel-checked:<module>`, and the result is at best inconclusive. The default targets are read from `lakefile.toml` with Lake's own decoders, without loading the workspace. A `lakefile.lean` is code (and Lake prefers it when both files exist), so with one the replayed set is unknown: `kernel-replay-unknown:lakefile.lean`. Make the modules you audit default targets, or modules a default target imports.

The result is `fail` when any violation is found, else `inconclusive` when anything could not run, else `pass`.

## Policy `lean4-default`

Per declaration violations:

| Violation | Cause |
|---|---|
| `declaration-is-not-a-theorem`, `declaration-is-an-axiom` | A linked `def`, `unsafe def`, `opaque` or axiom: it can inhabit a proposition without a kernel-checked proof |
| `declaration-is-not-a-proposition` | A `formalizes` link on something that is not a proposition |
| `uses-sorry`, `disallowed-axiom:<axiom>` | A placeholder, a custom axiom, or a compiler axiom (`native_decide`); only `propext`, `Classical.choice` and `Quot.sound` are allowed |
| `no-nonvacuity-witness`, `nonvacuity-witness-wrong-statement`, `nonvacuity-witness-not-a-theorem`, `nonvacuity-witness-…`, `nonvacuity-not-checkable` | A proposition with a hypothesis needs a theorem `<name>.nonvacuous` stating exactly `∃ data binders, hyp₁ ∧ … ∧ hypₙ` |
| `model-uses-implemented-by:<def>`, `model-csimp-<theorem>-…` | A definition behind the statement carries `@[implemented_by]` or `@[extern]`, or a `@[csimp]` rewrite of it fails the axiom policy: compiled code (an oracle) would run something other than what was proved |
| `not-approved` | No approval for the declaration |
| `statement-changed-since-approval`, `model-changed-since-approval`, `links-changed-since-approval` | The statement, a definition behind it (transitively) or its links changed after approval |

The fingerprint and model digest are Lean's structural `Expr` hash: stable for one toolchain, not cryptographic. A toolchain upgrade therefore asks for re-approval (`toolchain-changed-since-approval`).

## Running it on untrusted code

Building a Lean project runs its code (macros, `#eval`, `initialize`, a `lakefile.lean`), and the audit loads compiled `.olean` files into its own process, which trusts them. `lake check`'s sandbox covers only its own build. So, for a project from an untrusted source such as a pull request:

- run `--kernel-check-only` on a Linux machine where `bwrap` works, then audit with `--kernel-check-report` in a separate container or virtual machine with no network and no credentials, the kernel report and the project mounted read-only;
- run the check itself there, with `LEAN_PATH` set to the project's and its packages' `.lake/build/lib/lean`, not through `lake env` or `lake exe`: those load the workspace first, so a `lakefile.lean` (the project's or a dependency's) runs in the process whose output and exit code are the verdict, and can forge both. Take the verdict from the exit code;
- install only allow-listed toolchains, and run the toolchain's own `lake`, not elan's proxy, which installs whatever `lean-toolchain` names;
- take the check, the approval record, the toolchain allow-list and the scenario definitions from the trusted base, not from the change.

[`.github/workflows/lean-check.yml`](../.github/workflows/lean-check.yml) runs the first two on this repository's fixture: the toolchain allow-list, `bwrap` with unprivileged user namespaces allowed (Ubuntu 24.04 restricts them through AppArmor), the kernel check on the runner, and the audit in a `docker run --network none` container. It tests this check itself, so it builds the check from the change.

### Run it in CI

[`.github/workflows/lean-check-reusable.yml`](../.github/workflows/lean-check-reusable.yml) does all three for a consumer repository. Call it with a pinned ref, and pass the same ref as `checker-ref`:

```yaml
name: Lean check
on:
  push:
    branches: [main]
  pull_request:
permissions:
  contents: read
jobs:
  lean-check:
    uses: specscore/specscore-cli/.github/workflows/lean-check-reusable.yml@<specscore-cli tag or commit SHA>
    with:
      checker-ref: <the same tag or commit SHA>
      project-path: specs/credits/formal
      modules: Credits
      approvals: specs/credits/formal/formal-approvals.json
      toolchain-allow-list: specs/credits/formal/lean-toolchains.txt
```

- **The checker** is built from `specscore-cli` at `checker-ref` (a `vX.Y.Z` tag or a full commit SHA), never from the change.
- **The approval record and the toolchain allow-list** (one toolchain per line, such as `leanprover/lean4:v4.36.0`) are read from the trusted base: the pull request's base commit on `pull_request`, the pushed commit on `push` (a push needs write access). Any other event fails. So a change to either takes effect once it is on the base: land it, reviewed, before the change it approves.
- **The formal project under test** comes from the change, or from an artifact of the calling run (`project-artifact`), for a project that is generated.
- The project's `lean-toolchain` must be on the allow-list; that toolchain builds the checker too. Lean's kernel check runs in its `bwrap` sandbox on the runner; the audit runs the checker directly in a container with no network, no credentials and a read-only root, and sees only the toolchain, the checker, the approval record, the kernel report and the project, all read-only. A project with a `lakefile.lean` is inconclusive (see above).
- The job passes only on `pass`. The report is uploaded as the artifact `lean-check-report`; the outputs are `result` and `base-sha`. The check reads no scenario definitions; a later step that does (Rehearse, for example) should read them from `base-sha`, not from the change.
- On `pull_request`, GitHub runs the calling workflow from the change, so a change can edit the call itself: its ref, its inputs, or the call. The recipe protects the judge only as far as that file is protected: require review of `.github/workflows/` (code owners) and require this job's check, or require the workflow with a repository ruleset.

[`.github/workflows/lean-check-caller.yml`](../.github/workflows/lean-check-caller.yml) runs it in this repository on the fixture, on every push that touches `lean/`.

## Layout

| Path | Contents |
|---|---|
| [SpecscoreLeanCheck/](SpecscoreLeanCheck/README.md) | The library: audit, project checks, command line |
| `SpecscoreLeanCheckMain.lean` | The `specscore-lean-check` executable |
| [test/](test/README.md) | The wallet fixture and `run-tests.sh` |

## Develop

```bash
cd lean
lake build                    # the check
test/run-tests.sh all         # every test; on macOS the kernel check is inconclusive
```

## Open Questions

- The replay rule above is enforced by module name: an audited module outside the set `lake check` replayed makes the result inconclusive. Nothing binds the `.olean` files the audit loads to the ones `lake check` exported. The reusable workflow mounts the project read-only for the audit, so nothing that runs there can change them; but the project's own code runs during `lake check`'s sandboxed build, with `.lake` writable, and could leave files other than the ones it exported. Should the kernel report carry a digest of each replayed module, taken from the export, so the audit can compare? And should a `lakefile.lean` project be supported, by having `lake check` report what it replayed rather than reading the configuration?
- Should a path dependency count as pinned only when it stays inside the project's repository? Today any relative path is accepted.
- Should the approval record move to `lake comparator` challenges once they can carry a model digest (see the feature's open questions)?
