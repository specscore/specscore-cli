# specscore-lean-check: the SpecsCore Lean check

A Lake package for Lean 4.35 or later (pinned here to `leanprover/lean4:v4.36.0`; it uses only the toolchain's own Lean and Lake libraries, no Mathlib) that checks a Lean formal model the way [formal-specifications](https://github.com/specscore/specscore/blob/main/spec/features/formal-specifications/README.md) requires, and prints the provider check output that Rehearse records as model evidence ([rehearse-differential `model-evidence-record`](https://github.com/specscore/specscore/blob/main/spec/features/rehearse-differential/README.md)).

A green build is not a proof. `sorry` is only a warning, a custom axiom produces no diagnostic at all, and an `unsafe def`, a vacuous theorem or a weakened statement all compile with exit code 0. This check:

1. runs Lean's own kernel check, `lake check`, in its Linux `bwrap` sandbox. Exit 2 ("could not start": no Linux namespaces, no `bwrap`, no `lake-manifest.json`) is **inconclusive**, never pass;
2. refuses to reach a verdict on an unpinned project (no `lean-toolchain` naming this toolchain, no `lake-manifest.json`, a git dependency without a commit hash, a path dependency outside the project), on a toolchain older than 4.35, on a layout it cannot bind to the kernel check, or on anything `lake check` did not replay (below);
3. loads only the compiled modules `lake check` replayed, from the files whose SHA-256 digests the kernel check recorded, and audits every declaration whose doc comment carries a `formalizes` directive line, read from the compiled environment rather than from source text;
4. prints one JSON report and exits `0` pass, `1` fail, `2` inconclusive (`3` for a usage error, with no report).

The audit is ported from the reviewed proof of concept, [`examples/lean-wallet`](https://github.com/specscore/specscore/tree/main/examples/lean-wallet) in `specscore/specscore`. Its fingerprints and model digests are SHA-256 digests of the terms' structure, not the proof of concept's 32-bit `Expr` hashes (see [Policy](#policy-lean4-default)).

## Use it

To run it with `lake exe` from your formal project, add the package to its `lakefile.toml`, pinned to a `specscore-cli` tag. This is for local use only: the [CI recipe](#run-it-in-ci) builds the checker itself, from the ref you pin there, and a `[[require]]` would only make `lake check` build it a second time.

```toml
[[require]]
name = "specscore"
git = "https://github.com/specscore/specscore-cli"
rev = "<specscore-cli tag>"
subDir = "lean"
```

Link each proposition to the requirement it formalizes with a line in its doc comment, as a `-- specscore:formalizes <REQ or AC URL>` line on its own (read as the CLI's `code deps` reads it: any spaces or tabs between the parts, the first word after `specscore:formalizes` as the link), and give every proposition with a hypothesis a `<name>.nonvacuous` witness. Then, from the project's root:

```bash
lake build                       # your default targets
# --project-path: this project's path from the repository root (. if it is the root)
lake exe specscore-lean-check --project-path specs/credits/formal \
  --write-approvals formal-approvals.json MyModel   # first time
# record the text of each linked REQ/AC (run from anywhere in the repository):
specscore rehearse requirement-digests specs/credits/formal/formal-approvals.json
# a person reviews formal-approvals.json and commits it; from then on:
lake exe specscore-lean-check --project-path specs/credits/formal --approvals formal-approvals.json MyModel
```

The check approves statements and models; the text of the requirements they formalize is approved through the same record. `specscore rehearse requirement-digests` adds to each approved declaration a `requirement_digests` object, the digest of each linked REQ or AC as Rehearse reads it, because the check cannot read Markdown as Rehearse does. The check ignores that field, and `--write-approvals` rewrites the record without it, so run the command again after every `--write-approvals`; until then Rehearse reports statement approval as `reconfirm` (`requirement_baseline_missing`). Rehearse also reports `reconfirm` when a linked requirement's text no longer matches its approved digest, until a person records the new text and commits the record. See the [formal evidence feature](../spec/features/cli/rehearse/formal-evidence/README.md#req-requirement-text-baseline-approved).

| Option | Meaning |
|---|---|
| `--approvals FILE` | The approval record. Without it no linked declaration is approved, so the result cannot be pass. |
| `--write-approvals FILE` | Write the approval record for the current declarations: statement fingerprint, model digest, statement and links. Never edit it by hand. |
| `--project-path PATH` | The formal project's path relative to its repository root, as Rehearse reads the report's `project` (default `.`). It must name the project the check runs on: see [The project path](#the-project-path). |
| `--repo-root DIR` | The repository root `PATH` is relative to, as the check's own process sees it, for a sandbox where no `.git` is visible. By default, the nearest directory at or above the current one that holds `.git`, or else the current directory. Where a `.git` is visible, it must name that directory (`repo-root-mismatch:<dir>` otherwise). |
| `--kernel-check-only` | Run `lake check` and write a kernel-check report (below); load no compiled module. |
| `--kernel-check-report FILE` | Take the kernel check from a `--kernel-check-only` report instead of running it, so the audit can run in a separate sandbox. It runs no `lake`, and loads only the modules the kernel replayed, from files matching the recorded digests. A report of another kind or toolchain, or whose fields disagree, is inconclusive. |
| `--skip-kernel-check` | Audit only, through `lake env`, for local use. The result is then at best inconclusive. |
| `--` | Ends the options: everything after it is a module. |

Each option may be given once; a repeated option, or two kernel-check modes, is a usage error (exit 3).

### The project path

The check runs on the project in the current directory, and the report names it in `project`, from which Rehearse hashes the sources it records the proof against. So the two must be the same directory: the check resolves `--repo-root`/`--project-path` and the current directory to real paths (symbolic links resolved) and compares them. A path that names another directory is `project-path-mismatch:<path>`, an absolute path or one with a `..` component `project-path-invalid:<path>`; either is inconclusive, and nothing runs and nothing compiled is loaded. Run from `models/reference` with `--project-path models/current`, the check refuses; so it does from `archive/models/current` in the same repository, as the root is found by `.git`, not by the path's last components.

The root is the one Rehearse resolves `project` against: the repository's top level, the nearest directory holding `.git`. Where that `.git` is not visible, such as in a container that mounts only the project, give the root with `--repo-root`, as a path inside the sandbox; it is then taken as given, so run the kernel check, where the `.git` is visible, with the same arguments: that run binds them. The reusable workflow below mounts the project at its host path, so the checkout's real root is a path in the container too (the mount's parent directories exist there): it passes `--repo-root` that root and, on the runner and in the container, `--project-path` the `project-path` input with every symbolic link resolved (`guard.sh canonical`). An alias such as `models/current -> reference` exists only in the checkout, not in the container, so the check and its report name the project `models/reference`; the run logs a notice when the two differ. A sandbox that mounts the project elsewhere passes the root that holds it there. Without `.git` and without `--repo-root`, only `.` holds.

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

`violations` at the top level are policy failures that belong to no single declaration: `approved-proposition-missing:<name>`, `toolchain-changed-since-approval:<old>-><new>`, `project-csimp-rewrites-toolchain:<theorem>`, `no-linked-declarations`, `kernel-check-rejected` (or the reason the kernel check gave). `inconclusive` lists why no verdict was possible: for example `project-path-mismatch:<path>`, `project-path-invalid:<path>`, `repo-root-mismatch:<dir>`, `kernel-check-could-not-start`, `sandbox-unavailable`, `toolchain-missing:lake-could-not-be-run`, `dependencies-not-pinned:<package>`, `dependency-outside-project:<package>`, `toolchain-mismatch:<pinned>!=<running>`, `modules-not-built-or-stale`, `kernel-check-not-run`, `kernel-check-report-unusable:<why>`, `module-not-kernel-checked:<module>`, `kernel-replay-unknown:<why>`, `artifact-changed:<file>`, `artifact-not-replayed:<file>`, `approvals-digest-scheme:<scheme>`.

The result is `fail` when any violation is found or the kernel check failed, else `inconclusive` when anything could not run, else `pass`. Without a passing kernel check no compiled module is loaded, so `declarations` is empty (except with `--skip-kernel-check`).

### The kernel-check report

`--kernel-check-only` writes a different document: the kernel check and what it left behind, never a verdict on the linked declarations. It has no `policy`, `declarations` or `result`, and its `kind` says what it is:

```json
{
  "provider": "lean4",
  "kind": "lean4-kernel-check",
  "toolchain": "4.36.0",
  "project": "specs/credits/formal",
  "kernel_check": { "command": "lake check", "source": "run", "exit_code": 0, "result": "pass", "reason": null },
  "artifacts": { ".lake/build/lib/lean/Credits.olean": "<sha256>", "…": "…" },
  "inconclusive": []
}
```

It exits `0` when `lake check` passed, `1` when it failed, `2` otherwise, and records `artifacts` only when it passed. `--kernel-check-report` reads it back: a `pass` needs exit code 0, no reason and an empty `inconclusive`, or the report is unusable; a `fail` stays `fail`, with or without a reason.

### What the kernel check covers

`lake check` builds the project's default targets in its sandbox and replays, through the kernel, the modules those targets select (each default library's globs, each default executable's root) and every module they import. Other modules are built on demand but never replayed. The audit is bound to that set:

- the default targets are read from `lakefile.toml` with Lake's own decoders, without loading the workspace, and as strictly as Lake reads them: a repeated target name or an unknown default target is refused;
- the kernel check records the SHA-256 digest of every compiled module file (`.olean`, `.olean.server`, `.olean.private`, `.ir`, `.ir.sig`) in each package's library directory, as `lake-manifest.json` names the packages;
- the audit sets the search path itself (those directories, then the toolchain's), walks the import closure of the default targets' modules, through toolchain modules too (the imports every compiled part names: `.olean`, a `module`'s `.olean.server` and `.olean.private`, and its IR), and verifies each project module's files against those digests before reading any; then it loads them, once. A file changed since the kernel check is `artifact-changed:<file>`, one it never recorded `artifact-not-replayed:<file>`;
- a module belongs to the toolchain when its `.olean` lies under the toolchain's library directory, never because of its name: a project module named `Std.Hijack` is audited like any other;
- each requested module must be in the replayed set, or it is named as `module-not-kernel-checked:<module>` and nothing is audited. Make the modules you audit default targets, or modules a default target imports.

So the layout must be one the audit can read without running anything, or the result is inconclusive (`kernel-replay-unknown:<why>`): no `lakefile.lean` in the project or any dependency (it is code, and Lake prefers it over `lakefile.toml`); Lake's default `buildDir`, `leanLibDir` and `packagesDir`; no source directory inside `.lake` (it is written to while `lake check` runs); no symbolic link where modules are enumerated or compiled modules are read; path dependencies inside the project.

What this does not close: the digests describe the files after `lake check` exits, not the instant its export read them. Code run while the project is built could rewrite a compiled file after the export and before the sandbox ends. See [Open Questions](#open-questions).

## Policy `lean4-default`

Per declaration violations:

| Violation | Cause |
|---|---|
| `declaration-is-not-a-theorem`, `declaration-is-an-axiom` | A linked `def`, `unsafe def`, `opaque` or axiom: it can inhabit a proposition without a kernel-checked proof |
| `declaration-is-not-a-proposition` | A `formalizes` link on something that is not a proposition |
| `uses-sorry`, `disallowed-axiom:<axiom>` | A placeholder, a custom axiom, or a compiler axiom (`native_decide`); only `propext`, `Classical.choice` and `Quot.sound` are allowed |
| `no-nonvacuity-witness`, `nonvacuity-witness-wrong-statement`, `nonvacuity-witness-not-a-theorem`, `nonvacuity-witness-…`, `nonvacuity-not-checkable` | A proposition with a hypothesis needs a theorem `<name>.nonvacuous` stating exactly `∃ data binders, hyp₁ ∧ … ∧ hypₙ`. The binders are read through `let` and reducible definitions (`abbrev`); a hypothesis behind any other definition, irreducible ones included (a conclusion, or a whole statement, that unfolds to binders with a hypothesis among them, other than a negation's `¬ p`) is `nonvacuity-not-checkable` |
| `model-uses-implemented-by:<def>`, `model-csimp-<theorem>-…` | A definition behind the statement carries `@[implemented_by]` or `@[extern]`, or a `@[csimp]` rewrite of it fails the axiom policy: compiled code (an oracle) would run something other than what was proved |
| `not-approved` | No approval for the declaration |
| `statement-changed-since-approval`, `model-changed-since-approval`, `links-changed-since-approval` | The statement, a definition behind it (transitively) or its links changed after approval |

The fingerprint is the SHA-256 digest of the statement's structure (its universe parameters and type); the model digest is the SHA-256 digest of every definition behind it (name, kind, universe parameters, type, value, an inductive type's constructors), each term encoded in full, binder names and kinds included, with tags and lengths, so that two different terms never share an encoding (only `let`'s non-dependency flag, which the kernel ignores, is left out). The approval record names its digest scheme (`"digest": "sha256-structural-1"`). A record without it, written by an earlier build with Lean's 32-bit `Expr` hashes (which can be collided on purpose), is not compared: the result is inconclusive with `approvals-digest-scheme:none`. Regenerate it with `--write-approvals`, review it, and commit it. A toolchain upgrade also asks for re-approval (`toolchain-changed-since-approval`): the digests describe terms as one toolchain elaborates them.

## Running it on untrusted code

Building a Lean project runs its code (macros, `#eval`, `initialize`, a `lakefile.lean`), and the audit loads compiled `.olean` files into its own process, which trusts them. `lake check`'s sandbox covers only its own build. So, for a project from an untrusted source such as a pull request:

- delete every `.lake` in the project before the kernel check, and refuse a checkout with a symbolic link that leaves it: `lake check` binds `.lake` writable into its sandbox, so a `.lake` that is a link would make whatever it points to writable to the project's code;
- run `--kernel-check-only` on a Linux machine where `bwrap` works, then, only if it passed, audit with `--kernel-check-report` in a separate container or virtual machine with no network and no credentials, the kernel report and the project mounted read-only;
- run the check itself there, not through `lake env` or `lake exe`: those load the workspace first, so a `lakefile.lean` (the project's or a dependency's) runs in the process whose output and exit code are the verdict, and can forge both. In that mode the check runs no `lake` and sets its own search path; set `LEAN_SYSROOT` to the toolchain. Take the verdict from the exit code, and check the report against the trusted approval record outside the container;
- install only allow-listed toolchains, and run the toolchain's own `lake`, not elan's proxy, which installs whatever `lean-toolchain` names;
- take the check, the approval record, the toolchain allow-list and the scenario definitions from the trusted base, not from the change.

[`.github/workflows/lean-check.yml`](../.github/workflows/lean-check.yml) runs these on this repository's fixture: the toolchain allow-list, `bwrap` with unprivileged user namespaces allowed (Ubuntu 24.04 restricts them through AppArmor), the kernel check on the runner, and the audit in a `docker run --network none` container. It tests this check itself, so it builds the check from the change. It runs on every push, so that the release can require it ([`release.yml`](../.github/workflows/release.yml) cuts no tag unless it passed for that commit), and checks `lean/` on every push to `main` (so each commit the release may cut had `lean/` checked as it is there) and elsewhere whenever a commit touches it or these workflows.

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

- **The checker** is built from `specscore-cli` at `checker-ref`, never from the change. Prefer a full commit SHA: it cannot move. A `vX.Y.Z` tag is checked out as `refs/tags/vX.Y.Z`, never as a branch of the same name.
- **The approval record and the toolchain allow-list** (one toolchain per line, such as `leanprover/lean4:v4.36.0`) are read from the trusted base: the pull request's base commit on `pull_request`, the pushed commit on `push` (a push needs write access). Any other event fails. So a change to either takes effect once it is on the base: land it, reviewed, before the change it approves.
- **The formal project under test** comes from the change, or from an artifact of the calling run (`project-artifact`), for a project that is generated.
- **The inputs** are checked before anything else: paths relative to the repository root, without `..`, `:` or control characters (`.` is the root); `modules` holds Lean module names of ASCII identifiers, separated by spaces or newlines.
- **Before the change is built**, the approval record, the allow-list, the guard script and the checker are copied out of the workspace, read-only; the checkout is refused if a symbolic link in it resolves nowhere, outside it or into a `.lake`, or if the project path does (checked before a `project-artifact` is moved into place, which is refused through any link); and every `.lake` in the project is deleted, so nothing compiled comes from the checkout or the artifact.
- The project's `lean-toolchain` must be on the allow-list; that toolchain builds the checker too. Lean's kernel check runs in its `bwrap` sandbox on the runner, and must pass, as the runner checks from its report and exit code, before anything compiled is loaded. The audit runs the checker directly in a container with no network, no credentials, no `lake` and a read-only root, and sees only the toolchain, the checker, the approval record, the kernel report and the project, all read-only. A project with a `lakefile.lean`, or with a dependency that has one (Mathlib, for example), is inconclusive (see above).
- The job passes only on `pass`, with exit code 0, a passing kernel check, and every declaration of the trusted approval record reported as `pass`, which the runner checks itself; without an approval record, or with one that approves nothing, it fails. The kernel-check report and the report are uploaded as the artifact `lean-check-report`; the outputs are `result` and `base-sha`. The check reads no scenario definitions; a later step that does (Rehearse, for example) should read them from `base-sha`, not from the change.
- It assumes an ephemeral runner, as GitHub's hosted runners are: it lifts Ubuntu's AppArmor restriction on unprivileged user namespaces for `bwrap` and restores it at the end, but a self-hosted runner that other jobs share is exposed while it runs.
- On `pull_request`, GitHub runs the calling workflow from the change, so a change can edit the call itself: its ref, its inputs, or the call. The recipe protects the judge only as far as that file is protected: require review of `.github/workflows/` (code owners) and require this job's check, or require the workflow with a repository ruleset.

[`.github/workflows/lean-check.yml`](../.github/workflows/lean-check.yml) also runs it in this repository on the fixture, on every push that touches `lean/` or these workflows. The host-side guards are [`ci/guard.sh`](ci/guard.sh), tested by `test/run-tests.sh ci`.

## Layout

| Path | Contents |
|---|---|
| [SpecscoreLeanCheck/](SpecscoreLeanCheck/README.md) | The library: audit, digests, project checks, the binding to the kernel check, command line |
| `ci/` | The reusable workflow's host-side guards (`guard.sh`) and the Lean check's path classifier (`changed.sh`) |
| `SpecscoreLeanCheckMain.lean` | The `specscore-lean-check` executable |
| [test/](test/README.md) | The wallet fixture and `run-tests.sh` |

## Develop

```bash
cd lean
lake build                    # the check
test/run-tests.sh all         # every test; on macOS the kernel check is inconclusive
```

## Open Questions

- The digests bind the audit to the files `lake check` left, not to what its export read: code run during the build could rewrite a compiled module after the export and before the sandbox ends. Should the audit replay the loaded environment through the kernel itself (`Lean.Environment.replay`), or take the declarations from `lake check`'s export file, so that what is audited is what was replayed? Either costs a second replay, minutes on a large project.
- A dependency with a `lakefile.lean` makes the result inconclusive, because its build directories cannot be read without running it. Mathlib and other common dependencies use one. Should `lake check` report the library directories it used, so such a dependency can be bound too?
- Should a path dependency outside the formal project but inside its repository be accepted? The audit container sees only the project today.
- Should the approval record move to `lake comparator` challenges once they can carry a model digest (see the feature's open questions)?
