import Lean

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

/-- Dependencies that `lake-manifest.json` does not pin. A git dependency needs
a full commit hash; a path dependency must be relative, so it is versioned with
the project rather than taken from wherever it happens to be on this machine. -/
def packagePinned (p : Json) : Bool :=
  match p.getObjValAs? String "type" with
  | .ok "git" =>
    match p.getObjValAs? String "rev" with
    | .ok rev => isCommitHash rev
    | .error _ => false
  | .ok "path" =>
    match p.getObjValAs? String "dir" with
    | .ok dir => !dir.isEmpty && !(System.FilePath.mk dir).isAbsolute
    | .error _ => false
  | _ => false

def manifestProblems (text : String) : Array String :=
  match Json.parse text >>= (·.getObjValAs? (Array Json) "packages") with
  | .error _ => #["dependencies-not-pinned:lake-manifest-unreadable"]
  | .ok pkgs => pkgs.filterMap fun p =>
    if packagePinned p then none
    else some s!"dependencies-not-pinned:{(p.getObjValAs? String "name").toOption.getD "?"}"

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

/-- Reads the kernel check from a report written by `--kernel-check-only`, so
that `lake check` (in its own build sandbox) and the audit (which loads the
compiled project, in a separate isolated environment) can run apart. A report
from another toolchain, or one that cannot be read, is inconclusive. -/
def readKernelCheck (path : System.FilePath) : IO KernelCheck := do
  let unusable (why : String) : KernelCheck :=
    { source := "report", outcome := .inconclusive, reason := some s!"kernel-check-report-unusable:{why}" }
  let text ← try IO.FS.readFile path catch _ => return unusable "unreadable"
  let parsed : Except String (String × String × Json) := do
    let j ← Json.parse text
    return (← j.getObjValAs? String "provider", ← j.getObjValAs? String "toolchain",
            ← j.getObjVal? "kernel_check")
  let .ok (provider, toolchain, k) := parsed | return unusable "malformed"
  if provider != "lean4" then return unusable "provider"
  if toolchain != Lean.versionString then return unusable "toolchain"
  let some outcome := (k.getObjValAs? String "result").toOption.bind Outcome.parse?
    | return unusable "malformed"
  if (k.getObjValAs? String "source").toOption != some "run" then return unusable "not-run"
  let exitCode := (k.getObjValAs? Nat "exit_code").toOption.map (·.toUInt32)
  let reason := (k.getObjValAs? String "reason").toOption
  return { source := "report", exitCode, outcome, reason }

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
                  {\"type\": \"path\", \"name\": \"d\", \"dir\": \"/opt/d\"}]}"
  == #["dependencies-not-pinned:b", "dependencies-not-pinned:d"]
#guard kernelOutcome (some 2) == (.inconclusive, some "kernel-check-could-not-start")
#guard kernelOutcome (some 1) == (.fail, some "kernel-check-rejected")
#guard kernelOutcome none == (.inconclusive, some "toolchain-missing:lake-could-not-be-run")

end SpecscoreLeanCheck
