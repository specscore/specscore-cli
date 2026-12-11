import Lake.Load.Toml
import SpecscoreLeanCheck.Audit
import SpecscoreLeanCheck.Sha256

/-!
# Binding the audit to what `lake check` replayed

`lake check` builds the root package's default targets in its sandbox, imports
their modules and replays that whole environment through the kernel
(`checkExport` in Lake's `CLI/Main.lean`): each default library's modules, as
its globs select them, and each default executable's root, together with every
module they import. A verdict may rest only on modules from that set, loaded
from the very files the kernel check left behind:

* the default targets are read from `lakefile.toml` with Lake's own decoders,
  without loading the workspace, as strictly as Lake reads them (a repeated
  target name or an unknown default target is refused). A `lakefile.lean` is
  code: reading its targets means running it, so a project or dependency with
  one cannot be bound;
* the build directories are Lake's defaults: a `buildDir`, `leanLibDir` or
  `packagesDir` elsewhere is refused, and so is a source directory inside
  `.lake` (written to while `lake check` runs) or a symbolic link where modules
  are enumerated or compiled modules are read;
* after `lake check`, the kernel-check phase records the SHA-256 digest of
  every compiled module file (`.olean`, `.olean.server`, `.olean.private`,
  `.ir`, `.ir.sig`) under each package's library directory, as named by
  `lake-manifest.json`;
* the audit sets the search path itself (those library directories, then the
  toolchain's), walks the import closure of the default targets' modules, and
  verifies every project module's files against those digests before it reads
  a single one; only then does it load the modules, once.

What this does not close: the digests describe the files after `lake check`
exits, not the instant its export read them. Code run while the project is
built could rewrite a compiled file after the export and before the sandbox
ends. A kernel replay inside the audit (`Lean.Environment.replay`) would close
that; it is not done here.

This module links part of Lake (its TOML reader and configuration decoders)
into the check; it uses no package beyond the toolchain.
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

/-- What the check needs from a package's `lakefile.toml`. -/
structure PackageFile where
  srcDir : FilePath
  buildDir : FilePath
  leanLibDir : FilePath
  packagesDir : FilePath
  defaults : Array Name
  /-- Every declared target's name, of every kind, in order. -/
  names : Array Name
  /-- The libraries and executables: the targets that select modules. -/
  targets : Array TargetModules

def decodePackage (t : Table) : DecodeM PackageFile := do
  let cfg ← @PackageConfig.decodeToml `pkg `pkg t
  let defaults : Array String ← t.tryDecodeD `defaultTargets #[]
  let mut names : Array Name := #[]
  let mut targets : Array TargetModules := #[]
  for lt in ← tablesOf t `lean_lib do
    let some s ← tryDecode? (lt.decode `name : EDecodeM String) | continue
    let name := stringToLegalOrSimpleName s
    names := names.push name
    let c ← @LeanLibConfig.decodeToml name lt
    targets := targets.push { name, srcDir := c.srcDir, globs := c.globs }
  for et in ← tablesOf t `lean_exe do
    let some s ← tryDecode? (et.decode `name : EDecodeM String) | continue
    let name := stringToLegalOrSimpleName s
    names := names.push name
    let c ← @LeanExeConfig.decodeToml name et
    targets := targets.push { name, srcDir := c.srcDir, globs := #[.one c.root] }
  -- Targets that select no module still take a name.
  for kw in [`input_file, `input_dir] do
    for it in ← tablesOf t kw do
      let some s ← tryDecode? (it.decode `name : EDecodeM String) | continue
      names := names.push (stringToLegalOrSimpleName s)
  return { srcDir := cfg.srcDir, buildDir := cfg.buildDir, leanLibDir := cfg.leanLibDir,
           packagesDir := cfg.packagesDir, defaults := defaults.map stringToLegalOrSimpleName,
           names, targets }

/-- Whether a relative path has a `.lake` or `..` component. -/
def climbsOrEntersLake (p : FilePath) : Bool :=
  p.components.any fun c => c == ".lake" || c == ".."

/-- Why a package file cannot be bound to the kernel check, if it cannot. `root`
is the root package: its default targets and `packagesDir` count. -/
def PackageFile.problem? (pf : PackageFile) (root : Bool) : Option String := Id.run do
  if pf.buildDir.toString != defaultBuildDir.toString then return some "non-default-dir:buildDir"
  if pf.leanLibDir.toString != defaultLeanLibDir.toString then return some "non-default-dir:leanLibDir"
  if root && pf.packagesDir.toString != defaultPackagesDir.toString then
    return some "non-default-dir:packagesDir"
  let mut seen : NameSet := {}
  for n in pf.names do
    if seen.contains n then return some s!"duplicate-target:{n}"
    seen := seen.insert n
  if root then
    for d in pf.defaults do
      unless seen.contains d do return some s!"unknown-default-target:{d}"
  for t in pf.targets do
    if pf.srcDir.isAbsolute || t.srcDir.isAbsolute || climbsOrEntersLake (pf.srcDir / t.srcDir) then
      return some s!"source-dir-unsupported:{t.name}"
  return none

/-- Reads and checks the `lakefile.toml` of the package in `dir`. -/
def readPackage (dir : FilePath) (root : Bool) : IO (Except String PackageFile) := do
  if ← (dir / "lakefile.lean").pathExists then return .error "lakefile.lean"
  let file := dir / "lakefile.toml"
  let input ← try IO.FS.readFile file catch _ => return .error "lakefile.toml-unreadable"
  let table ← match ← (loadToml (Parser.mkInputContext input file.toString)).toBaseIO with
    | .ok t => pure t
    | .error _ => return .error "lakefile.toml-invalid"
  let pf ← match (decodePackage table).run #[] with
    | .ok r errs => if errs.isEmpty then pure r else return .error "lakefile.toml-invalid"
    | .error e _ => nomatch e
  match pf.problem? root with
  | some why => return .error why
  | none => return .ok pf

/-- Why the root package's layout cannot be bound, before anything is built. -/
def rootLayoutProblems (dir : FilePath) : IO (Array String) := do
  let mut out := #[]
  if let .error why ← readPackage dir true then out := out.push s!"kernel-replay-unknown:{why}"
  if let some text ← try some <$> IO.FS.readFile (dir / "lake-manifest.json") catch _ => pure none then
    if let .ok j := Json.parse text then
      if let some why := manifestDirProblem j then out := out.push s!"kernel-replay-unknown:{why}"
  return out
where
  manifestDirProblem (j : Json) : Option String :=
    let dirOk (key : String) (dflt : FilePath) : Bool :=
      match j.getObjVal? key with
      | .ok (.str s) => s == dflt.toString
      | .ok .null | .error _ => true
      | .ok _ => false
    if !dirOk "packagesDir" defaultPackagesDir then some "non-default-dir:manifest-packagesDir"
    else if !dirOk "lakeDir" defaultLakeDir then some "non-default-dir:manifest-lakeDir"
    else none

/-- The modules under `dir`, named from `pre`, as Lake's glob enumeration finds
them; a symbolic link anywhere below is refused rather than followed. -/
partial def modulesIn (dir : FilePath) (pre : Name) (acc : IO.Ref (Array Name)) : IO Unit := do
  for e in ← dir.readDir do
    let md ← e.path.symlinkMetadata
    match md.type with
    | .symlink => throw (IO.userError s!"symlink-in-sources:{e.path}")
    | .dir => modulesIn e.path (.str pre e.fileName) acc
    | _ =>
      if e.path.extension == some "lean" then
        acc.modify (·.push (.str pre (FilePath.withExtension e.fileName "").toString))

/-- The modules `lake check` exports from the project in `dir` (its default
targets' modules, before the modules they import are added), or why they
cannot be known. -/
def defaultTargetModules (dir : FilePath) : IO (Except String (Array Name)) := do
  let pf ← match ← readPackage dir true with
    | .ok pf => pure pf
    | .error why => return .error why
  let lakeReal ← try some <$> IO.FS.realPath (dir / ".lake") catch _ => pure none
  let acc ← IO.mkRef (#[] : Array Name)
  for d in pf.defaults do
    -- A default `input_file` or `input_dir` builds no module.
    let some tgt := pf.targets.find? (·.name == d) | continue
    for g in tgt.globs do
      let enumerate (n : Name) : IO (Except String Unit) := do
        let sub := modToFilePath (dir / pf.srcDir / tgt.srcDir) n ""
        try
          let real ← IO.FS.realPath sub
          if let some l := lakeReal then
            if real == l || real.toString.startsWith (l.toString ++ "/") then
              return .error s!"source-dir-unsupported:{tgt.name}"
          modulesIn sub n acc
          return .ok ()
        catch e =>
          let msg := toString e
          return .error (if msg.startsWith "symlink-in-sources:" then msg else s!"glob-unreadable:{g}:{msg}")
      match g with
      | .one n => acc.modify (·.push n)
      | .submodules n => if let .error why ← enumerate n then return .error why
      | .andSubmodules n =>
        acc.modify (·.push n)
        if let .error why ← enumerate n then return .error why
  return .ok (← acc.get)

/-- The library directory of every package of the project in `dir`, relative
to it: the root package's, then each dependency's from `lake-manifest.json`.
Each dependency must be a `lakefile.toml` package with Lake's default build
directories. -/
def libRoots (dir : FilePath) : IO (Except String (Array FilePath)) := do
  let libOf (pkg : FilePath) : FilePath := pkg / defaultBuildDir / defaultLeanLibDir
  let text ← try IO.FS.readFile (dir / "lake-manifest.json")
    catch _ => return .error "lake-manifest-unreadable"
  let .ok pkgs := Json.parse text >>= (·.getObjValAs? (Array Json) "packages")
    | return .error "lake-manifest-unreadable"
  let mut out := #[libOf "."]
  for p in pkgs do
    let name := (p.getObjValAs? String "name").toOption.getD "?"
    let pkgDir : FilePath ← match p.getObjValAs? String "type" with
      | .ok "git" =>
        let base := defaultPackagesDir / name
        match p.getObjValAs? String "subDir" with
        | .ok sub => pure (base / sub)
        | .error _ => pure base
      | .ok "path" =>
        match p.getObjValAs? String "dir" with
        | .ok d => pure (FilePath.mk d)
        | .error _ => return .error s!"dependency-unsupported:{name}"
      | _ => return .error s!"dependency-unsupported:{name}"
    if pkgDir.isAbsolute || pkgDir.components.any (· == "..") || name.any (· == '/') then
      return .error s!"dependency-outside-project:{name}"
    match ← readPackage (dir / pkgDir) false with
    | .error why => return .error s!"dependency-{why}:{name}"
    | .ok _ => out := out.push (libOf pkgDir)
  return .ok out

/-- Whether `name` is a file the loader reads for a module. -/
def isModuleArtifact (name : String) : Bool :=
  [".olean", ".olean.server", ".olean.private", ".ir", ".ir.sig"].any (name.endsWith ·)

/-- Fails unless `rel` (relative to `dir`) resolves to itself: no symbolic link
on the way. -/
def requireDirect (dir rel : FilePath) : IO (Except String Unit) := do
  let base ← IO.FS.realPath dir
  let real ← try IO.FS.realPath (dir / rel) catch _ => return .error s!"artifact-missing:{rel}"
  if real.toString != (base / rel).toString then return .error s!"artifact-path-indirect:{rel}"
  return .ok ()

partial def collectArtifacts (dir rel : FilePath) (acc : IO.Ref (Array (String × String))) :
    IO Unit := do
  for e in ← (dir / rel).readDir do
    let r := rel / e.fileName
    match (← e.path.symlinkMetadata).type with
    | .symlink => throw (IO.userError s!"artifact-path-indirect:{r}")
    | .dir => collectArtifacts dir r acc
    | _ =>
      if isModuleArtifact e.fileName then
        acc.modify (·.push (r.toString, Sha256.hex (Sha256.hash (← IO.FS.readBinFile e.path))))

/-- The SHA-256 digest of every compiled module file under the library
directories `libs` (relative to `dir`), keyed by its path relative to `dir`. -/
def artifactDigests (dir : FilePath) (libs : Array FilePath) :
    IO (Except String (Array (String × String))) := do
  let acc ← IO.mkRef #[]
  for lib in libs do
    unless ← (dir / lib).pathExists do continue
    if let .error why ← requireDirect dir lib then return .error why
    try collectArtifacts dir lib acc
    catch e => return .error s!"{e}"
  return .ok ((← acc.get).qsort (·.1 < ·.1))

/-- Verifies one project module's files against the recorded digests. -/
def verifyModuleFiles (dir olean : FilePath) (recorded : Std.HashMap String String) :
    IO (Except String Unit) := do
  if let .error why ← requireDirect dir olean then return .error why
  for f in [olean, olean.addExtension "server", olean.addExtension "private",
            olean.withExtension "ir", olean.withExtension "ir.sig"] do
    let key := f.toString
    let kind : Option IO.FS.FileType ←
      try pure (some (← (dir / f).symlinkMetadata).type) catch _ => pure none
    match recorded.get? key, kind with
    | none, none => pure ()
    | some _, none => return .error s!"artifact-missing:{key}"
    | none, some _ => return .error s!"artifact-not-replayed:{key}"
    | some want, some IO.FS.FileType.file =>
      let got := Sha256.hex (Sha256.hash (← IO.FS.readBinFile (dir / f)))
      if got != want then return .error s!"artifact-changed:{key}"
    | some _, some _ => return .error s!"artifact-path-indirect:{key}"
  return .ok ()

/-- Every module a module's compiled files import: those its `.olean` names
and, for a `module`, its `.olean.server` and `.olean.private` parts, and its
IR (`.ir.sig`, `.ir`), whose imports `importModules` may follow instead. -/
def moduleImports (olean : FilePath) : IO (Array Name) := do
  let (md, _) ← readModuleData olean
  let mut imps := md.imports.map (·.module)
  if md.isModule then
    -- The parts present, in order: each may refer to the ones before it.
    let mut parts := #[olean]
    for f in [olean.addExtension "server", olean.addExtension "private"] do
      if ← f.pathExists then parts := parts.push f else break
    for (p, _) in ← readModuleDataParts parts do
      imps := imps ++ p.imports.map (·.module)
  let sig := olean.withExtension "ir.sig"
  if ← sig.pathExists then
    let ir := olean.withExtension "ir"
    let parts := if ← ir.pathExists then #[sig, ir] else #[sig]
    for (p, _) in ← readModuleDataParts parts do
      imps := imps ++ p.imports.map (·.module)
  return imps

/-- Whether `olean`, as found on the search path, is the toolchain's: found
under the toolchain's library directory `sysLib`, and really there (not a link
from it to elsewhere, nor a project file linked to it). -/
def isToolchainOLean (sysLib olean : FilePath) : IO Bool := do
  unless olean.toString.startsWith (sysLib.toString ++ "/") do return false
  let pre := (← IO.FS.realPath sysLib).toString ++ "/"
  try return (← IO.FS.realPath olean).toString.startsWith pre
  catch _ => return false

/-- Loads the modules `lake check` replayed in the project in the current
directory, from the files it left: `roots` (the default targets' modules) and
every module they import, through toolchain modules too. Every project module's
files are verified against `recorded` before any is read; toolchain modules are
read from `sysroot`. -/
def loadReplayed (roots : Array Name) (libs : Array FilePath) (sysroot : FilePath)
    (recorded : Std.HashMap String String) : IO (Except String (Environment × ToolchainModules)) := do
  let dir : FilePath := "."
  let sysLib := sysroot / "lib" / "lean"
  searchPathRef.set (libs.toList ++ [sysLib])
  let mut seen : NameSet := {}
  let mut todo := roots
  while h : todo.size > 0 do
    let m := todo.back
    todo := todo.pop
    if seen.contains m then continue
    seen := seen.insert m
    let olean ← try findOLean m catch _ => return .error s!"module-not-found:{m}"
    if ← isToolchainOLean sysLib olean then
      -- Trusted, but its imports are followed too, from every part: a library
      -- directory ahead of the toolchain's on the search path could shadow one.
      todo := todo ++ (← moduleImports olean)
      continue
    if let .error why ← verifyModuleFiles dir olean recorded then return .error why
    todo := todo ++ (← moduleImports olean)
  let env ← importModules (roots.map ({ module := · })) {}
  return .ok (env, ← toolchainModules env sysroot)

#guard isModuleArtifact "A/B.olean" && isModuleArtifact "B.olean.private" && isModuleArtifact "B.ir.sig"
#guard !isModuleArtifact "B.ilean" && !isModuleArtifact "B.trace" && !isModuleArtifact "B.hash"
#guard climbsOrEntersLake ".lake/gen" && climbsOrEntersLake "a/../b" && !climbsOrEntersLake "src/lake"

end SpecscoreLeanCheck
