import Lake.Load.Toml

/-!
# Which modules `lake check` replays

`lake check` builds the root package's default targets in its sandbox, imports
their modules and replays that whole environment through the kernel
(`checkExport` in Lake's `CLI/Main.lean`): each default library's modules, as
its globs select them, and each default executable's root, together with every
module they import. A module outside that set was never replayed, so nothing a
verdict rests on may come from one.

The default targets are read from `lakefile.toml` with Lake's own decoders,
without loading the workspace. A `lakefile.lean` is code, and Lake prefers it
when both exist: reading its targets means running it, so the replayed set is
then unknown. This module links part of Lake (its TOML reader and target
configuration) into the check; it uses no package beyond the toolchain.
-/

open Lean System Lake Toml

namespace SpecscoreLeanCheck

/-- The modules a library or executable target selects, as Lake reads them. -/
structure TargetModules where
  name : Name
  srcDir : FilePath
  globs : Array Glob

/-- The tables of an array of tables such as `[[lean_lib]]`. -/
def tablesOf (t : Table) (key : Name) : DecodeM (Array Table) := do
  let some v := t.find? key | return #[]
  let vals ← tryDecodeD #[] v.decodeValueArray
  vals.filterMapM fun v => tryDecode? v.decodeTable

/-- What `lake check` needs from a `lakefile.toml`: the package source directory,
the default target names, and each library's and executable's modules. -/
def decodeTargets (t : Table) : DecodeM (FilePath × Array Name × Array TargetModules) := do
  let srcDir : FilePath ← t.tryDecodeD `srcDir "."
  let defaults : Array String ← t.tryDecodeD `defaultTargets #[]
  let mut targets : Array TargetModules := #[]
  for lt in ← tablesOf t `lean_lib do
    let some s ← tryDecode? (lt.decode `name : EDecodeM String) | continue
    let name := stringToLegalOrSimpleName s
    let cfg ← @LeanLibConfig.decodeToml name lt
    targets := targets.push { name, srcDir := cfg.srcDir, globs := cfg.globs }
  for et in ← tablesOf t `lean_exe do
    let some s ← tryDecode? (et.decode `name : EDecodeM String) | continue
    let name := stringToLegalOrSimpleName s
    let cfg ← @LeanExeConfig.decodeToml name et
    targets := targets.push { name, srcDir := cfg.srcDir, globs := #[.one cfg.root] }
  return (srcDir, defaults.map stringToLegalOrSimpleName, targets)

/-- The modules `lake check` exports from the project in `dir`, before the
modules they import are added; or why they cannot be known. -/
def defaultTargetModules (dir : FilePath) : IO (Except String (Array Name)) := do
  if ← (dir / "lakefile.lean").pathExists then
    return .error "lakefile.lean"
  let file := dir / "lakefile.toml"
  let input ← try IO.FS.readFile file catch _ => return .error "lakefile.toml-unreadable"
  let table ← match ← (loadToml (Parser.mkInputContext input file.toString)).toBaseIO with
    | .ok t => pure t
    | .error _ => return .error "lakefile.toml-invalid"
  let (srcDir, defaults, targets) ← match (decodeTargets table).run #[] with
    | .ok r errs => if errs.isEmpty then pure r else return .error "lakefile.toml-invalid"
    | .error e _ => nomatch e
  let acc ← IO.mkRef (#[] : Array Name)
  for d in defaults do
    -- A default target that is neither a library nor an executable builds no module.
    let some tgt := targets.find? (·.name == d) | continue
    for g in tgt.globs do
      try
        g.forEachModuleIn (dir / srcDir.normalize / tgt.srcDir.normalize) fun m =>
          acc.modify (·.push m)
      catch _ => return .error s!"glob-unreadable:{g}"
  return .ok (← acc.get)

/-- The modules `lake check` replays in the project in `dir`: its default
targets' modules and every module they import, read from the compiled modules
(the search path must be set); or why they cannot be known. -/
def replayedModules (dir : FilePath) : IO (Except String NameSet) := do
  match ← defaultTargetModules dir with
  | .error why => return .error why
  | .ok roots =>
    try
      let env ← importModules (roots.map ({ module := · })) {}
      return .ok (env.header.moduleNames.foldl NameSet.insert {})
    catch e => return .error s!"default-targets-not-loadable:{e}"

end SpecscoreLeanCheck
