import SpecscoreLeanCheck.Audit
import SpecscoreLeanCheck.Project
import SpecscoreLeanCheck.Replay

/-!
# `specscore-lean-check`: the provider check

Runs Lean's kernel check (`lake check`), audits the linked declarations, and
prints the provider check output that Rehearse records as model evidence
(rehearse-differential `model-evidence-record`). The output reports facts only:
it never carries an `evidence_class`, which Rehearse derives.

Exit codes: 0 pass, 1 fail, 2 inconclusive, 3 usage error (no report).
-/

open Lean Meta

namespace SpecscoreLeanCheck

def usage : String :=
  "usage: specscore-lean-check [--approvals FILE] [--write-approvals FILE]
                            [--project-path PATH] [--repo-root DIR]
                            [--kernel-check-only | --kernel-check-report FILE | --skip-kernel-check]
                            [--] MODULE...

Run from the root of the Lake project. Each option may be given once; `--` ends
the options, and everything after it is a module.

  --approvals FILE           the approval record (formal-approvals.json); without it no
                             linked declaration is approved, so the result cannot be pass
  --write-approvals FILE     write the approval record for the current declarations
  --project-path PATH        the formal project's path relative to its repository root,
                             for the report (default .); it must resolve to the current
                             directory, or the result is inconclusive
  --repo-root DIR            the repository root that PATH is relative to, as this process
                             sees it, where no .git is visible (a sandbox); by default the
                             nearest directory at or above the current one holding .git,
                             else the current directory. It must agree with a visible .git
  --kernel-check-only        run `lake check` and write a kernel-check report (the check
                             and the digests of the compiled modules it left, no verdict);
                             load no compiled module
  --kernel-check-report FILE take the kernel check from a --kernel-check-only report
                             instead of running it (to audit in a separate sandbox): the
                             audit loads only the modules it replayed, from those files
  --skip-kernel-check        audit only (through `lake env`); the result is then at best
                             inconclusive

Exit codes: 0 pass, 1 fail, 2 inconclusive, 3 usage error."

inductive KernelMode where
  | run
  | only
  | report (path : String)
  | skip

structure Options where
  approvals : Option String := none
  writeApprovals : Option String := none
  projectPath : Option String := none
  repoRoot : Option String := none
  kernel : Option KernelMode := none
  modules : List String := []

/-- A module name as given on the command line: dot-separated components, none
empty, and not something that looks like an option. -/
def moduleToken? (m : String) : Bool :=
  !m.startsWith "-" && !m.toName.isAnonymous &&
    (m.splitOn ".").all (fun c => !c.isEmpty && !c.any (fun ch => ch.isWhitespace || ch == '/'))

/-- Parses the command line. A repeated option, or two kernel modes, is a usage
error: a later value must not quietly override an earlier one. An option's
value may not look like an option, and every module must be a module name;
`--` ends the options. -/
def parseArgs (args : List String) : Except String Options :=
  go args {}
where
  once {α} (what : String) (cur : Option α) (v : α) : Except String (Option α) :=
    if cur.isSome then .error s!"{what} given more than once" else .ok (some v)
  value (opt v : String) : Except String String :=
    if v.isEmpty || v.startsWith "-" then .error s!"{opt} needs a value, not '{v}'" else .ok v
  finish (o : Options) : Except String Options :=
    if o.modules.isEmpty && !(o.kernel matches some .only) then .error "no module given"
    else match o.modules.find? (!moduleToken? ·) with
      | some m => .error s!"not a module name: '{m}'"
      | none => .ok o
  go : List String → Options → Except String Options
    | [], o => finish o
    | "--" :: rest, o => finish { o with modules := o.modules ++ rest }
    | "--approvals" :: f :: rest, o => do
      go rest { o with approvals := ← once "--approvals" o.approvals (← value "--approvals" f) }
    | "--write-approvals" :: f :: rest, o => do
      go rest { o with writeApprovals := ← once "--write-approvals" o.writeApprovals (← value "--write-approvals" f) }
    | "--project-path" :: p :: rest, o => do
      go rest { o with projectPath := ← once "--project-path" o.projectPath (← value "--project-path" p) }
    | "--repo-root" :: d :: rest, o => do
      go rest { o with repoRoot := ← once "--repo-root" o.repoRoot (← value "--repo-root" d) }
    | "--kernel-check-only" :: rest, o => do
      go rest { o with kernel := ← once "a kernel-check mode" o.kernel .only }
    | "--kernel-check-report" :: f :: rest, o => do
      go rest { o with kernel := ← once "a kernel-check mode" o.kernel (.report (← value "--kernel-check-report" f)) }
    | "--skip-kernel-check" :: rest, o => do
      go rest { o with kernel := ← once "a kernel-check mode" o.kernel .skip }
    | a :: rest, o =>
      if a.startsWith "-" then .error s!"unknown or incomplete option {a}"
      else go rest { o with modules := o.modules ++ [a] }

def Finding.result (f : Finding) (verdictPossible : Bool) : Outcome :=
  if !f.violations.isEmpty then .fail else if verdictPossible then .pass else .inconclusive

def Finding.render (f : Finding) (verdictPossible : Bool) : Json :=
  Json.mkObj [
    ("declaration", toJson f.name.toString),
    ("kind", toJson f.kind),
    ("formalizes", toJson f.targets),
    ("statement", toJson f.statement),
    ("fingerprint", toJson f.fingerprint),
    ("approved_fingerprint", toJson f.approvedFingerprint),
    ("model", toJson f.model),
    ("approved_model", toJson f.approvedModel),
    ("model_deps", toJson (f.modelDeps.map (·.toString))),
    ("axioms", toJson (f.axioms.map (·.toString))),
    ("placeholders", toJson f.placeholders),
    ("nonvacuous", toJson f.nonvacuous),
    ("violations", toJson f.violations),
    ("result", toJson (f.result verdictPossible).render)]

/-- What the audit produced, when it ran. -/
structure AuditResult where
  findings : Array Finding
  /-- Policy violations that belong to no single declaration. -/
  violations : Array String

/-- Audits `mods` in a loaded environment. Deliberately NOT calling
`enableInitializersExecution`: it would run code from the audited modules inside
this process. Statements therefore print without user notation (for example
`instHAdd.hAdd a b` for `a + b`). -/
def auditEnv (env : Environment) (tc : ToolchainModules) (mods : List Name)
    (approvals : Option Approvals) : IO AuditResult := do
  let ctx : Core.Context := { fileName := "<specscore-lean-check>", fileMap := default }
  let rw := csimpRewrites env tc
  let (findings, _) ← Core.CoreM.toIO (MetaM.run' (auditModules tc rw mods)) ctx { env }
  let mut violations := toolchainRewrites env tc rw
  if findings.isEmpty then
    violations := violations.push "no-linked-declarations"
  let (findings, extra) := applyApprovals findings approvals
  return { findings, violations := violations ++ extra }

/-- The audit after a passing kernel check: loads only the modules `lake check`
replayed, from the files whose digests it recorded (`Replay.lean`), and audits
`mods` among them. Each requested module must be one of them. -/
def runReplayedAudit (mods : List Name) (approvals : Option Approvals)
    (recorded : Std.HashMap String String) : IO (Except (Array String) AuditResult) := do
  let roots ← match ← defaultTargetModules "." with
    | .ok r => pure r
    | .error why => return .error #[s!"kernel-replay-unknown:{why}"]
  let libs ← match ← libRoots "." with
    | .ok l => pure l
    | .error why => return .error #[s!"kernel-replay-unknown:{why}"]
  let loaded ← try loadReplayed roots libs (← findSysroot) recorded
    catch e => return .error #[s!"modules-not-loadable:{e}"]
  let (env, tc) ← match loaded with
    | .ok r => pure r
    | .error why => return .error #[why]
  let missing := mods.filter (env.getModuleIdx? · |>.isNone)
  unless missing.isEmpty do
    return .error (missing.toArray.map (s!"module-not-kernel-checked:{·}"))
  return .ok (← auditEnv env tc mods approvals)

/-- The audit without a kernel check, for local use: loads `mods` from the
search path `lake env` sets, once Lake confirms they are up to date. -/
def runUncheckedAudit (mods : List Name) (approvals : Option Approvals) :
    IO (Except (Array String) AuditResult) := do
  if let some why ← modulesUpToDate mods then return .error #[why]
  try
    let sysroot ← findSysroot
    initSearchPath sysroot
    let env ← importModules (mods.toArray.map fun m => { module := m }) {}
    return .ok (← auditEnv env (← toolchainModules env sysroot) mods approvals)
  catch e => return .error #[s!"modules-not-loadable:{e}"]

/-- Records the digests of the compiled module files `lake check` left. -/
def recordArtifacts : IO (Array (String × String) × Array String) := do
  match ← libRoots "." with
  | .error why => return (#[], #[s!"kernel-replay-unknown:{why}"])
  | .ok libs =>
    match ← artifactDigests "." libs with
    | .ok a => return (a, #[])
    | .error why => return (#[], #[s!"artifacts-unreadable:{why}"])

def Outcome.exitCode : Outcome → UInt32
  | .pass => 0
  | .fail => 1
  | _ => 2

def main (args : List String) : IO UInt32 := do
  let opts ← match parseArgs args with
    | .ok o => pure o
    | .error e =>
      IO.eprintln s!"specscore-lean-check: {e}\n\n{usage}"
      return 3
  let mode := opts.kernel.getD .run
  let projectPath := opts.projectPath.getD "."
  let mut inconclusive : Array String := #[]
  let mut violations : Array String := #[]
  unless toolchainSupported Lean.version.major Lean.version.minor do
    inconclusive := inconclusive.push s!"toolchain-too-old:{Lean.versionString}<4.35"
  -- Read before any `lake` process starts: a `lakefile.lean` is code, and so
  -- is anything a non-default layout would let Lake read from elsewhere.
  let pins ← pinningProblems "."
  let layout ← rootLayoutProblems "."
  let hasLakefileLean ← System.FilePath.pathExists "lakefile.lean"
  -- The report names the project it checked: a path that names another one
  -- would bind this verdict to sources it never read. Nothing runs then.
  let place ← projectPathProblems opts.repoRoot projectPath
  inconclusive := inconclusive ++ place ++ pins ++ layout
  -- Kernel check.
  let (kernel, recorded, recordProblems) ← match mode with
    | .skip => pure ({ source := "skipped", outcome := .notRun : KernelCheck }, ({} : Std.HashMap String String), #[])
    | .report path => do
      let r ← readKernelReport path
      pure (r.kernel, r.artifacts, #[])
    | .run | .only =>
      if !place.isEmpty then
        pure ({ source := "run", outcome := .notRun, reason := some "project-path-unverified" }, {}, #[])
      else if !pins.isEmpty then
        pure ({ source := "run", outcome := .notRun, reason := some "project-not-pinned" }, {}, #[])
      else if !layout.isEmpty then
        pure ({ source := "run", outcome := .notRun, reason := some "project-layout-unsupported" }, {}, #[])
      else do
        let k ← runKernelCheck "."
        -- Digests only of what a passing kernel check left: nothing else is loaded.
        let (arts, problems) ← if k.outcome == .pass then recordArtifacts else pure (#[], #[])
        if mode matches .only then
          let all := inconclusive ++ problems
          IO.println (renderKernelReport projectPath k arts all).pretty
          return (if all.isEmpty then k.outcome else if k.outcome == .fail then .fail else .inconclusive).exitCode
        pure (k, Std.HashMap.ofList arts.toList, problems)
  if mode matches .only then
    -- Not run: the project could not be checked.
    IO.println (renderKernelReport projectPath kernel #[] inconclusive).pretty
    return Outcome.inconclusive.exitCode
  inconclusive := inconclusive ++ recordProblems
  -- A failed kernel check is a failure, with or without a stated reason.
  match kernel.outcome with
  | .pass => pure ()
  | .fail => violations := violations.push (kernel.reason.getD "kernel-check-rejected")
  | _ => inconclusive := inconclusive.push (kernel.reason.getD "kernel-check-not-run")
  -- Audit.
  let mods := opts.modules.map String.toName
  let approvals : Except String (Option Approvals) ← match opts.approvals with
    | none => pure (.ok none)
    | some p =>
      match parseApprovals (← try IO.FS.readFile p catch _ => pure "") with
      | .ok a => pure (.ok (some a))
      | .error e =>
        pure (.error (if e.startsWith "digest-scheme:" then s!"approvals-{e}" else "approvals-unreadable"))
  let mut audit : Option AuditResult := none
  match approvals with
  | .error why => inconclusive := inconclusive.push why
  | .ok approvals =>
    -- Compiled modules are loaded only after a passing kernel check, and only
    -- those it replayed; or, when asked to skip the check, for a local audit
    -- that can never pass. Never with a `lakefile.lean`, the project's or a
    -- dependency's: `lake` would run it.
    let mut run? : Option (IO (Except (Array String) AuditResult)) := none
    match mode with
    | .skip =>
      unless hasLakefileLean || !place.isEmpty do
        match ← libRoots "." with
        | .error why => inconclusive := inconclusive.push s!"kernel-replay-unknown:{why}"
        | .ok _ => run? := some (runUncheckedAudit mods approvals)
    | _ =>
      if kernel.outcome == .pass && place.isEmpty && pins.isEmpty && layout.isEmpty && recordProblems.isEmpty then
        run? := some (runReplayedAudit mods approvals recorded)
    if let some run := run? then
      match ← run with
      | .ok a => audit := some a
      | .error why => inconclusive := inconclusive ++ why
  let findings := audit.map (·.findings) |>.getD #[]
  violations := violations ++ (audit.map (·.violations) |>.getD #[])
  let verdictPossible := inconclusive.isEmpty && kernel.outcome == .pass
  let failed := kernel.outcome == .fail || !violations.isEmpty ||
    findings.any (!·.violations.isEmpty)
  let result : Outcome := if failed then .fail else if verdictPossible then .pass else .inconclusive
  if let some p := opts.writeApprovals then
    if audit.isSome then
      IO.FS.writeFile p ((renderApprovals findings).pretty ++ "\n")
    else
      IO.eprintln "specscore-lean-check: the audit did not run; no approval record written"
  let report := Json.mkObj [
    ("provider", toJson "lean4"),
    ("toolchain", toJson Lean.versionString),
    ("project", toJson projectPath),
    ("modules", toJson opts.modules),
    ("policy", Json.mkObj [
      ("id", toJson policyId),
      ("allowed_axioms", toJson (allowedAxioms.map (·.toString))),
      ("require_theorem", toJson true),
      ("require_nonvacuity_witness", toJson true)]),
    ("approvals", toJson opts.approvals),
    ("kernel_check", kernel.render),
    ("declarations", toJson (findings.map (·.render verdictPossible))),
    ("violations", toJson violations),
    ("inconclusive", toJson inconclusive),
    ("result", toJson result.render)]
  IO.println report.pretty
  return result.exitCode

#guard (parseArgs ["--approvals", "a", "--approvals", "b", "M"]) matches .error _
#guard (parseArgs ["--kernel-check-report", "k", "--skip-kernel-check", "M"]) matches .error _
#guard (parseArgs ["--kernel-check-only", "--kernel-check-only"]) matches .error _
#guard (parseArgs ["--repo-root", "a", "--repo-root", "b", "M"]) matches .error _
#guard (parseArgs ["--repo-root", "M"]) matches .error _
#guard (parseArgs ["--approvals", "a", "--", "--approvals", "b"]) matches .error _
#guard match parseArgs ["--approvals", "a", "--", "M", "N"] with
  | .ok o => o.modules == ["M", "N"] && o.approvals == some "a"
  | .error _ => false
#guard (parseArgs ["--kernel-check-only"]) matches .ok _
#guard (parseArgs ["--approvals", "--skip-kernel-check", "M"]) matches .error _
#guard (parseArgs ["--", "-M"]) matches .error _
#guard (parseArgs ["--", "A..B"]) matches .error _
#guard (parseArgs ["--", "A.", "B"]) matches .error _
#guard (parseArgs ["--", "Wallet.Credits", "Ünïcode.M'"]) matches .ok _
#guard (parseArgs ["--approvals", "a"]) matches .error _

end SpecscoreLeanCheck
