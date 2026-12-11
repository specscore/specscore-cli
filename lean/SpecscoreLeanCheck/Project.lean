import Lean
import SpecscoreLeanCheck.Sha256

/-!
# The project around the audit: pins, toolchain and kernel check

Everything here decides whether a verdict can be reached at all. A missing or
too old toolchain, an unpinned project, or a kernel check that could not start
makes the outcome `inconclusive`, never `pass` (formal-specifications
`fail-closed-toolchain`, `pinned-toolchain-and-dependencies`).
-/

open Lean

namespace SpecscoreLeanCheck

/-- The outcome of one part of the check, or of the whole of it. -/
inductive Outcome where
  | pass
  | fail
  | inconclusive
  | notRun
  deriving BEq, Inhabited, Repr

def Outcome.render : Outcome → String
  | .pass => "pass"
  | .fail => "fail"
  | .inconclusive => "inconclusive"
  | .notRun => "not_run"

def Outcome.parse? : String → Option Outcome
  | "pass" => some .pass
  | "fail" => some .fail
  | "inconclusive" => some .inconclusive
  | "not_run" => some .notRun
  | _ => none

/-- Lean 4.35 is the first release with `lake check`, the kernel check this
provider must run (formal-specifications `default-proof-policy`). -/
def toolchainSupported (major minor : Nat) : Bool :=
  major > 4 || (major == 4 && minor >= 35)

/-- What a project's `lean-toolchain` must say to be audited by this build. The
check loads the project's `.olean` files, which only the same toolchain can read. -/
def expectedToolchainPin : String := s!"leanprover/lean4:v{Lean.versionString}"

def isCommitHash (s : String) : Bool :=
  s.length == 40 && s.all fun c => c.isDigit || ('a' ≤ c && c ≤ 'f')

/-- Why `lake-manifest.json` does not pin a dependency, if it does not. A git
dependency needs a full commit hash; a path dependency must lie inside the
project (relative, without `..`), so it is versioned with the project rather
than taken from wherever it happens to be on this machine. -/
def packageProblem (p : Json) : Option String :=
  let name := (p.getObjValAs? String "name").toOption.getD "?"
  match p.getObjValAs? String "type" with
  | .ok "git" =>
    match p.getObjValAs? String "rev" with
    | .ok rev => if isCommitHash rev then none else some s!"dependencies-not-pinned:{name}"
    | .error _ => some s!"dependencies-not-pinned:{name}"
  | .ok "path" =>
    match p.getObjValAs? String "dir" with
    | .ok dir =>
      let d := System.FilePath.mk dir
      if dir.isEmpty || d.isAbsolute then some s!"dependencies-not-pinned:{name}"
      else if d.components.any (· == "..") then some s!"dependency-outside-project:{name}"
      else none
    | .error _ => some s!"dependencies-not-pinned:{name}"
  | _ => some s!"dependencies-not-pinned:{name}"

def manifestProblems (text : String) : Array String :=
  match Json.parse text >>= (·.getObjValAs? (Array Json) "packages") with
  | .error _ => #["dependencies-not-pinned:lake-manifest-unreadable"]
  | .ok pkgs => pkgs.filterMap packageProblem

/-- Reasons the project is not pinned (`lean-toolchain`, `lake-manifest.json`). -/
def pinningProblems (projectDir : System.FilePath) : IO (Array String) := do
  let mut out := #[]
  let toolchainFile := projectDir / "lean-toolchain"
  if ← toolchainFile.pathExists then
    let pinned := (← IO.FS.readFile toolchainFile).trimAscii.toString
    if pinned != expectedToolchainPin then
      out := out.push s!"toolchain-mismatch:{pinned}!={expectedToolchainPin}"
  else
    out := out.push "toolchain-not-pinned:lean-toolchain-missing"
  let manifest := projectDir / "lake-manifest.json"
  if ← manifest.pathExists then
    out := out ++ manifestProblems (← IO.FS.readFile manifest)
  else
    out := out.push "dependencies-not-pinned:lake-manifest-missing"
  return out

/-- The `lake` to run: the one that started this process (`lake exe` and
`lake env` set `LAKE`), else the one on `PATH`. -/
def lakeCommand : IO String := return (← IO.getEnv "LAKE").getD "lake"

/-- The executable `cmd` names: a path, or a name looked up on `PATH`.
`IO.Process.output` does not fail on a missing executable (the child exits 255),
so a missing toolchain is detected here instead. -/
def findExecutable (cmd : String) : IO (Option System.FilePath) := do
  let isFile (p : System.FilePath) : IO Bool := do
    return (← p.pathExists) && !(← p.isDir)
  if cmd.contains '/' then
    return if ← isFile cmd then some cmd else none
  for dir in ((← IO.getEnv "PATH").getD "").splitOn ":" do
    unless dir.isEmpty do
      let p := System.FilePath.mk dir / cmd
      if ← isFile p then return some p
  return none

/-- Runs a command, forwarding its output to standard error so that standard
output carries only the JSON report. `none` when it could not be started. -/
def runForwarding (cmd : String) (args : Array String) (cwd : Option System.FilePath := none) :
    IO (Option UInt32) := do
  let some exe ← findExecutable cmd | return none
  try
    let out ← IO.Process.output { cmd := exe.toString, args, cwd }
    IO.eprint out.stdout
    IO.eprint out.stderr
    return some out.exitCode
  catch _ => return none

/-- The result of Lean's own kernel check (`lake check`). -/
structure KernelCheck where
  /-- `run` (this process ran it), `report` (read from a kernel-check report)
  or `skipped`. -/
  source : String
  exitCode : Option UInt32 := none
  outcome : Outcome
  /-- Why the outcome is not `pass`, when that is known. -/
  reason : Option String := none
  deriving Inhabited

def KernelCheck.render (k : KernelCheck) : Json :=
  Json.mkObj [
    ("command", toJson "lake check"),
    ("source", toJson k.source),
    ("exit_code", match k.exitCode with | some c => toJson c.toNat | none => Json.null),
    ("result", toJson k.outcome.render),
    ("reason", toJson k.reason)]

/-- Maps `lake check`'s exit code. Exit 2 means it could not start (no Linux
namespaces, no `bwrap`, no manifest): that is inconclusive, never a pass and
never skipped-and-green. -/
def kernelOutcome : Option UInt32 → Outcome × Option String
  | none => (.inconclusive, some "toolchain-missing:lake-could-not-be-run")
  | some 0 => (.pass, none)
  | some 1 => (.fail, some "kernel-check-rejected")
  | some 2 => (.inconclusive, some "kernel-check-could-not-start")
  | some c => (.inconclusive, some s!"kernel-check-exited:{c}")

/-- On Linux, whether `bwrap` can create the namespaces `lake check` needs. A
`bwrap` that is present but blocked (for example by AppArmor) makes `lake check`
exit 1, which would read as a rejection; it is reported as inconclusive
instead. `none` when there is no `bwrap` to probe: `lake check` then exits 2. -/
def probeSandbox : IO (Option Bool) := do
  unless System.Platform.isLinux do return none
  let some bwrap ← findExecutable ((← IO.getEnv "COMPARATOR_BWRAP").getD "bwrap")
    | return none
  try
    let out ← IO.Process.output {
      cmd := bwrap.toString,
      args := #["--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
                "--unshare-all", "--die-with-parent", "--", "true"] }
    if out.exitCode != 0 then IO.eprint out.stderr
    return some (out.exitCode == 0)
  catch _ => return none

/-- Runs `lake check` in `projectDir`. -/
def runKernelCheck (projectDir : System.FilePath) : IO KernelCheck := do
  if (← probeSandbox) == some false then
    return { source := "run", outcome := .inconclusive, reason := some "sandbox-unavailable" }
  let code ← runForwarding (← lakeCommand) #["check"] (some projectDir)
  let (outcome, reason) := kernelOutcome code
  return { source := "run", exitCode := code, outcome, reason }

/-- Whether `p` can name a project inside a repository, as Rehearse reads the
report's `project`: relative, and with no `..` component. -/
def projectPathWellFormed (p : String) : Bool :=
  !p.isEmpty && !p.startsWith "/" && !(p.splitOn "/").any (· == "..")

/-- The nearest directory at or above `dir` (a real path) holding a `.git`
entry, a directory or a worktree's file. -/
partial def findRepositoryRoot (dir : System.FilePath) : IO (Option System.FilePath) := do
  if ← (dir / ".git").pathExists then return some dir
  match dir.parent with
  | some up => if up.toString.length < dir.toString.length then findRepositoryRoot up else return none
  | none => return none

/-- Reasons `projectPath` does not name the project in the current directory,
the one this run checks. `projectPath` is relative to the repository root, as
Rehearse reads it (`git rev-parse --show-toplevel`): the nearest directory at
or above the current one that holds `.git`. Where none is visible (a sandbox
that mounts only the project), `repoRoot` names it, as this process sees it;
otherwise the current directory stands in, so that only `.` holds there. A
`repoRoot` that disagrees with a visible `.git` is refused. Paths are compared
as resolved real paths; anything that cannot be resolved is a mismatch. -/
def projectPathProblems (repoRoot : Option String) (projectPath : String) : IO (Array String) := do
  unless projectPathWellFormed projectPath do return #[s!"project-path-invalid:{projectPath}"]
  let mismatch := #[s!"project-path-mismatch:{projectPath}"]
  let some here ← (try some <$> IO.FS.realPath "." catch _ => pure none) | return mismatch
  let found ← findRepositoryRoot here
  if let (some r, some f) := (repoRoot, found) then
    let given ← try some <$> IO.FS.realPath r catch _ => pure none
    if given != some f then return #[s!"repo-root-mismatch:{r}"]
  let root : System.FilePath := match repoRoot with
    | some r => r
    | none => found.getD here
  let named ← try some <$> IO.FS.realPath (root / projectPath) catch _ => pure none
  return if named == some here then #[] else mismatch

/-- What `--kernel-check-only` writes: the kernel check, and the SHA-256 digest
of every compiled module file it left (`Replay.lean`). It is not a provider
check output: it carries no policy, declarations or overall result, and its
`kind` says so. -/
def kernelReportKind : String := "lean4-kernel-check"

def renderKernelReport (projectPath : String) (k : KernelCheck)
    (artifacts : Array (String × String)) (problems : Array String) : Json :=
  Json.mkObj [
    ("provider", toJson "lean4"),
    ("kind", toJson kernelReportKind),
    ("toolchain", toJson Lean.versionString),
    ("project", toJson projectPath),
    ("kernel_check", k.render),
    ("artifacts", Json.mkObj (artifacts.toList.map fun (p, d) => (p, toJson d))),
    ("inconclusive", toJson problems)]

/-- A kernel check read from a `--kernel-check-only` report, and the digests it
recorded. -/
structure KernelReport where
  kernel : KernelCheck
  artifacts : Std.HashMap String String := {}

/-- Reads a report written by `--kernel-check-only`, so that `lake check` (in its
own build sandbox) and the audit (which loads the compiled project, in a
separate isolated environment) can run apart. A report of another kind or
toolchain, one that cannot be read, or one whose fields disagree (a pass with a
non-zero exit code, a reason or an inconclusive reason) is inconclusive. A failed check stays failed. -/
def readKernelReport (path : System.FilePath) : IO KernelReport := do
  let unusable (why : String) : KernelReport :=
    { kernel := { source := "report", outcome := .inconclusive,
                  reason := some s!"kernel-check-report-unusable:{why}" } }
  let text ← try IO.FS.readFile path catch _ => return unusable "unreadable"
  let parsed : Except String (String × String × String × Json × Json × Array Json) := do
    let j ← Json.parse text
    return (← j.getObjValAs? String "provider", (j.getObjValAs? String "kind").toOption.getD "",
            ← j.getObjValAs? String "toolchain", ← j.getObjVal? "kernel_check",
            ← j.getObjVal? "artifacts", ← j.getObjValAs? (Array Json) "inconclusive")
  let .ok (provider, kind, toolchain, k, arts, inconclusive) := parsed | return unusable "malformed"
  if provider != "lean4" then return unusable "provider"
  if kind != kernelReportKind then return unusable "kind"
  if toolchain != Lean.versionString then return unusable "toolchain"
  let some outcome := (k.getObjValAs? String "result").toOption.bind Outcome.parse?
    | return unusable "malformed"
  if (k.getObjValAs? String "source").toOption != some "run" then return unusable "not-run"
  let exitCode ← match k.getObjVal? "exit_code" with
    | .ok .null | .error _ => pure none
    | .ok v => match v.getNat? with
      | .ok n => pure (some n.toUInt32)
      | .error _ => return unusable "malformed"
  let reason ← match k.getObjVal? "reason" with
    | .ok .null | .error _ => pure none
    | .ok (.str r) => pure (some r)
    | .ok _ => return unusable "malformed"
  let some artifacts := readArtifacts arts | return unusable "malformed"
  match outcome with
  | .pass =>
    unless exitCode == some 0 && reason.isNone && inconclusive.isEmpty do return unusable "inconsistent"
    return { kernel := { source := "report", exitCode, outcome, reason }, artifacts }
  | .fail =>
    return { kernel := { source := "report", exitCode, outcome,
                         reason := some (reason.getD "kernel-check-rejected") } }
  | _ =>
    return { kernel := { source := "report", exitCode, outcome := .inconclusive,
                         reason := some (reason.getD "kernel-check-not-passed") } }
where
  readArtifacts : Json → Option (Std.HashMap String String)
    | .obj kvs => kvs.foldl (init := some {}) fun acc p v => do
      let m ← acc
      let .str d := v | none
      let f := System.FilePath.mk p
      if !Sha256.isHexDigest d || p.isEmpty || f.isAbsolute || f.components.any (· == "..") then none
      return m.insert p d
    | _ => none

/-- Whether the compiled modules are up to date with their sources. The audit
reads `.olean` files; a stale one would describe code that is no longer there.
`lake build --no-build` builds nothing and exits non-zero when a build is due. -/
def modulesUpToDate (mods : List Name) : IO (Option String) := do
  let args := #["build", "--no-build"] ++ mods.toArray.map (s!"+{·}")
  match ← runForwarding (← lakeCommand) args with
  | some 0 => return none
  | some _ => return some "modules-not-built-or-stale"
  | none => return some "toolchain-missing:lake-could-not-be-run"

-- Checked when this module compiles: the 4.35 floor and the pinning rules.
#guard toolchainSupported 4 35
#guard toolchainSupported 4 36
#guard toolchainSupported 5 0
#guard !toolchainSupported 4 34
#guard !toolchainSupported 3 99
#guard manifestProblems "{\"packages\": []}" == #[]
#guard manifestProblems "not json" == #["dependencies-not-pinned:lake-manifest-unreadable"]
#guard manifestProblems
  "{\"packages\": [{\"type\": \"git\", \"name\": \"a\", \"rev\": \"0123456789abcdef0123456789abcdef01234567\"},
                  {\"type\": \"git\", \"name\": \"b\", \"rev\": \"main\"},
                  {\"type\": \"path\", \"name\": \"c\", \"dir\": \"../shared\"},
                  {\"type\": \"path\", \"name\": \"d\", \"dir\": \"/opt/d\"},
                  {\"type\": \"path\", \"name\": \"e\", \"dir\": \"vendor/e\"}]}"
  == #["dependencies-not-pinned:b", "dependency-outside-project:c", "dependencies-not-pinned:d"]
#guard kernelOutcome (some 2) == (.inconclusive, some "kernel-check-could-not-start")
#guard kernelOutcome (some 1) == (.fail, some "kernel-check-rejected")
#guard kernelOutcome none == (.inconclusive, some "toolchain-missing:lake-could-not-be-run")

end SpecscoreLeanCheck
