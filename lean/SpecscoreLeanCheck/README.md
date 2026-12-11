# SpecscoreLeanCheck

The library behind `specscore-lean-check`. See [../README.md](../README.md) for what the check does and how to run it.

| Module | Contents |
|---|---|
| [Audit.lean](Audit.lean) | The per-declaration audit, ported from the proof of concept: theorem-only and proposition-only rules, axioms and placeholders, non-vacuity witnesses, statement fingerprint and model digest, compiler overrides (`@[implemented_by]`, `@[extern]`, `@[csimp]`), which modules belong to the toolchain (by where their `.olean` is), and the `formalizes` directive parser (the CLI's whitespace and comment prefixes), and the approval record |
| [Sha256.lean](Sha256.lean) | SHA-256 (core Lean has none), with the FIPS 180-4 vectors checked when it compiles |
| [Digest.lean](Digest.lean) | The structural digests of statements and model definitions (`sha256-structural-1`) |
| [Project.lean](Project.lean) | What decides whether a verdict is possible: whether the project path names the project checked, toolchain version and pins, `lake-manifest.json`, the `bwrap` probe, `lake check` and its exit codes, the kernel-check report, and whether the compiled modules are current (`--skip-kernel-check` only) |
| [Replay.lean](Replay.lean) | The binding to what `lake check` replayed: the default targets read strictly from `lakefile.toml` with Lake's own decoders, the layout rules, the digests of the compiled module files, and loading only the verified import closure |
| [Cli.lean](Cli.lean) | Options, the order of the checks, the JSON report and the exit code |

## Open Questions

None at this time.
