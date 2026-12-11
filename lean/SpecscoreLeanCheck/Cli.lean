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
  "usage: specscore-lean-check [--approvals FILE] [--write-approvals FILE] [--project-path PATH]
                            [--kernel-check-only | --kernel-check-report FILE | --skip-kernel-check]
                            MODULE...

Run from the root of the Lake project, through `lake exe` or `lake env`.

  --approvals FILE           the approval record (formal-approvals.json); without it no
                             linked declaration is approved, so the result cannot be pass
  --write-approvals FILE     write the approval record for the current declarations
  --project-path PATH        the formal project's path in its repository, for the report
  --kernel-check-only        run `lake check` and report it; load no compiled module
  --kernel-check-report FILE take the kernel check from a --kernel-check-only report
                             instead of running it (to audit in a separate sandbox)
  --skip-kernel-check        audit only; the result is then at best inconclusive

Exit codes: 0 pass, 1 fail, 2 inconclusive, 3 usage error."

inductive KernelMode where
  | run
  | only
  | report (path : String)
  | skip

structure Options where
  approvals : Option String := none
  writeApprovals : Option String := none
  projectPath : String := "."
  kernel : KernelMode := .run
  modules : List String := []

def parseArgs : List String → Options → Except String Options
  | [], o => if o.modules.isEmpty && !(o.kernel matches .only) then
      .error "no module given" else .ok o
  | "--approvals" :: f :: rest, o => parseArgs rest { o with approvals := some f }
  | "--write-approvals" :: f :: rest, o => parseArgs rest { o with writeApprovals := some f }
  | "--project-path" :: p :: rest, o => parseArgs rest { o with projectPath := p }
  | "--kernel-check-only" :: rest, o => parseArgs rest { o with kernel := .only }
  | "--kernel-check-report" :: f :: rest, o => parseArgs rest { o with kernel := .report f }
  | "--skip-kernel-check" :: rest, o => parseArgs rest { o with kernel := .skip }
  | a :: rest, o =>
    if a.startsWith "-" then .error s!"unknown or incomplete option {a}"
    else parseArgs rest { o with modules := o.modules ++ [a] }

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
  /-- Why no verdict can rest on the audit: modules `lake check` did not replay. -/
  inconclusive : Array String := #[]

/-- The modules a verdict rests on: those holding each linked declaration, its
non-vacuity witness and the model definitions behind it. -/
def auditedModules (env : Environment) (findings : Array Finding) : Array Name := Id.run do
  let mut seen : NameSet := {}
  let mut out : Array Name := #[]
  for f in findings do
    for n in #[f.name, f.name ++ `nonvacuous] ++ f.modelDeps do
      let some idx := env.getModuleIdxFor? n | continue
      let m := env.header.moduleNames[idx.toNat]!
      unless seen.contains m do
        seen := seen.insert m
        out := out.push m
  return out.qsort (·.toString < ·.toString)

/-- Each audited module that `lake check` did not replay, by name. -/
def replayGaps (env : Environment) (findings : Array Finding) : IO (Array String) := do
  match ← replayedModules "." with
  | .error why => return #[s!"kernel-replay-unknown:{why}"]
  | .ok replayed =>
    return (auditedModules env findings).filter (!replayed.contains ·)
      |>.map (s!"module-not-kernel-checked:{·}")

/-- Loads the compiled modules and audits them. Deliberately NOT calling
`enableInitializersExecution`: it would run code from the audited modules inside
this process. Statements therefore print without user notation (for example
`instHAdd.hAdd a b` for `a + b`). Loading the `.olean` files still trusts them. -/
def runAudit (mods : List Name) (approvals : Option Approvals) (checkReplay : Bool) :
    IO AuditResult := do
  initSearchPath (← findSysroot)
  let env ← importModules (mods.toArray.map fun m => { module := m }) {}
  let ctx : Core.Context := { fileName := "<specscore-lean-check>", fileMap := default }
  let rw := csimpRewrites env
  let (findings, _) ← Core.CoreM.toIO (MetaM.run' (auditModules rw mods)) ctx { env }
  let mut violations := toolchainRewrites env rw
  if findings.isEmpty then
    violations := violations.push "no-linked-declarations"
  let inconclusive ← if checkReplay then replayGaps env findings else pure #[]
  let (findings, extra) := applyApprovals findings approvals
  return { findings, violations := violations ++ extra, inconclusive }

def main (args : List String) : IO UInt32 := do
  let opts ← match parseArgs args {} with
    | .ok o => pure o
    | .error e =>
      IO.eprintln s!"specscore-lean-check: {e}\n\n{usage}"
      return 3
  let mut inconclusive : Array String := #[]
  let mut violations : Array String := #[]
  unless toolchainSupported Lean.version.major Lean.version.minor do
    inconclusive := inconclusive.push s!"toolchain-too-old:{Lean.versionString}<4.35"
  let pins ← pinningProblems "."
  inconclusive := inconclusive ++ pins
  -- Kernel check.
  let kernel ← match opts.kernel with
    | .skip => pure { source := "skipped", outcome := .notRun : KernelCheck }
    | .report path => readKernelCheck path
    | .run | .only =>
      if pins.isEmpty then runKernelCheck "."
      else pure { source := "run", outcome := .notRun, reason := some "project-not-pinned" }
  if let some r := kernel.reason then
    if kernel.outcome == .fail then violations := violations.push r
    else inconclusive := inconclusive.push r
  if kernel.outcome == .notRun && kernel.reason.isNone then
    inconclusive := inconclusive.push "kernel-check-not-run"
  -- Audit.
  let mut audit : Option AuditResult := none
  unless opts.kernel matches .only do
    let mods := opts.modules.map String.toName
    let approvals ← match opts.approvals with
      | none => pure (some none)
      | some p =>
        match parseApprovals (← try IO.FS.readFile p catch _ => pure "") with
        | .ok a => pure (some (some a))
        | .error _ => pure none
    match approvals with
    | none => inconclusive := inconclusive.push "approvals-unreadable"
    | some approvals =>
      match ← modulesUpToDate mods with
      | some why => inconclusive := inconclusive.push why
      | none =>
        try
          -- Without a kernel check there is no replayed set to compare with.
          audit := some (← runAudit mods approvals !(opts.kernel matches .skip))
        catch e =>
          inconclusive := inconclusive.push s!"modules-not-loadable:{e}"
  let findings := audit.map (·.findings) |>.getD #[]
  violations := violations ++ (audit.map (·.violations) |>.getD #[])
  inconclusive := inconclusive ++ (audit.map (·.inconclusive) |>.getD #[])
  let verdictPossible := inconclusive.isEmpty && kernel.outcome == .pass
  let failed := !violations.isEmpty || findings.any (!·.violations.isEmpty)
  let result : Outcome := if failed then .fail else if verdictPossible then .pass else .inconclusive
  if let some p := opts.writeApprovals then
    if audit.isSome then
      IO.FS.writeFile p ((renderApprovals findings).pretty ++ "\n")
    else
      IO.eprintln "specscore-lean-check: the audit did not run; no approval record written"
  let report := Json.mkObj [
    ("provider", toJson "lean4"),
    ("toolchain", toJson Lean.versionString),
    ("project", toJson opts.projectPath),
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
  return match result with
    | .pass => 0
    | .fail => 1
    | _ => 2

end SpecscoreLeanCheck
