# SpecscoreLeanCheck

The library behind `specscore-lean-check`. See [../README.md](../README.md) for what the check does and how to run it.

| Module | Contents |
|---|---|
| [Audit.lean](Audit.lean) | The per-declaration audit, ported from the proof of concept: theorem-only and proposition-only rules, axioms and placeholders, non-vacuity witnesses, statement fingerprint and model digest, compiler overrides (`@[implemented_by]`, `@[extern]`, `@[csimp]`), and the approval record |
| [Project.lean](Project.lean) | What decides whether a verdict is possible: toolchain version and pins, `lake-manifest.json`, the `bwrap` probe, `lake check` and its exit codes, kernel-check reports, and whether the compiled modules are current |
| [Replay.lean](Replay.lean) | Which modules `lake check` replays: the default targets read from `lakefile.toml` with Lake's own decoders, and the modules they import |
| [Cli.lean](Cli.lean) | Options, the order of the checks, the JSON report and the exit code |

## Open Questions

None at this time.
