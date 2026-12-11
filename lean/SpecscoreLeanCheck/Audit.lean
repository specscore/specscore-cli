import Lean
import SpecscoreLeanCheck.Digest

/-!
# The per-declaration audit

Loads compiled modules and reports, for every declaration whose doc comment
carries a `formalizes` directive line, the facts SpecsCore records as model
evidence: kind, links, statement fingerprint, model digest, axioms, placeholder
use, the non-vacuity witness and the policy violations.

Ported from the reviewed proof of concept (`examples/lean-wallet/Audit.lean` in
`specscore/specscore`); the semantics are unchanged unless a comment says
otherwise.

Policy (`lean4-default`):
* a linked declaration must be a theorem whose type is a proposition; an axiom,
  `def`, `opaque` or `unsafe def` could inhabit a proposition without a
  kernel-checked proof;
* axioms must be among `propext`, `Classical.choice`, `Quot.sound` (`sorryAx`,
  custom axioms and the compiler axioms of `native_decide` are refused);
* a proposition with a hypothesis needs a witness `<name>.nonvacuous`: a
  theorem, under the same axiom policy, whose statement is exactly "there are
  values of the data binders for which all hypotheses hold";
* no project definition behind a proposition may carry `@[implemented_by]` or
  `@[extern]`, and every `@[csimp]` rewrite of one must pass the axiom policy;
  no project module may register a `@[csimp]` rewrite of a toolchain function;
* every linked declaration must be approved, and every approved declaration
  must still exist with the same statement, model digest and links.

Statement fingerprints and model digests are SHA-256 digests of a full
structural encoding (`Digest.lean`), not Lean's 32-bit `Expr` hash, which can be
collided on purpose. Loading `.olean` files trusts them: run the audit only
inside an isolated environment when the project is not trusted, on files bound
to the kernel check (`Replay.lean`).

A module belongs to the toolchain when its `.olean` lies under the toolchain's
own library directory, never because of its name: a project may name a module
`Std.Hijack`.
-/

open Lean Meta

namespace SpecscoreLeanCheck

def policyId : String := "lean4-default"

def allowedAxioms : List Name := [``propext, ``Classical.choice, ``Quot.sound]

/-- Whitespace as the SpecsCore CLI's directive parser reads it: RE2's `\s`,
`[\t\n\f\r ]`. -/
def directiveSpace (c : Char) : Bool :=
  c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\x0c'

/-- The comment prefixes a directive line may start with, as the SpecsCore CLI
reads them. -/
def directiveCommentPrefixes : List (List Char) :=
  ["//", "#", "--", "/*", "*", "%", ";"].map (·.toList)

/-- The target of a directive line inside a doc comment, read as the SpecsCore
CLI reads it (`formalizesRe` in `pkg/sourceref/directive.go`), so both read the
same links: a comment prefix (`--` in the documented form), any whitespace,
`specscore:formalizes`, at least one whitespace character, and the target, the
first run of non-whitespace, less any closing doc-comment delimiter. -/
def formalizesTarget? (line : String) : Option String :=
  let cs := line.toList.dropWhile directiveSpace
  let kw := "specscore:formalizes".toList
  directiveCommentPrefixes.findSome? fun p =>
    if !p.isPrefixOf cs then none else
    let rest := (cs.drop p.length).dropWhile directiveSpace
    if !kw.isPrefixOf rest then none else
    match rest.drop kw.length with
    | c :: more =>
      if !directiveSpace c then none else
      let t := (String.ofList ((more.dropWhile directiveSpace).takeWhile (!directiveSpace ·))).replace "-/" ""
      if t.isEmpty then none else some t
    | [] => none

/-- `formalizes` targets found in a doc comment, one per directive line. -/
def formalizesTargets (doc : String) : List String :=
  doc.splitOn "\n" |>.filterMap formalizesTarget?

-- Neutral targets: a link-shaped one would be read by the CLI's source scan.
#guard formalizesTargets "-- specscore:formalizes t1" == ["t1"]
#guard formalizesTargets "-- specscore:formalizes\tt1\n  --\t specscore:formalizes \t t2 -/" == ["t1", "t2"]
#guard formalizesTargets "--specscore:formalizes t1 more\n-- specscore:formalizes t2-/" == ["t1", "t2"]
#guard formalizesTargets "-- specscore:formalizesX t1\n-- specscore:formalizes\n-- specscore:formalizes \t" == []
#guard formalizesTargets "see -- specscore:formalizes t1\n specscore:formalizes t2" == []
#guard formalizesTargets "* specscore:formalizes t1\n//\tspecscore:formalizes t2" == ["t1", "t2"]

/-- What a non-vacuity witness must prove for a statement. -/
inductive WitnessGoal where
  | notNeeded
  | goal (e : Expr)
  | unsupported

/-- Whether a conclusion, unfolded through any definition (irreducible ones
too: the kernel unfolds them), hides a hypothesis: a proposition binder, except
the last one of a negation (`¬ p`, `a ≠ b`). -/
def hidesHypothesis (body : Expr) : MetaM Bool :=
  withTransparency .all <| forallTelescopeReducing body fun ys tail => do
    let mut props : Array Nat := #[]
    for h : i in [:ys.size] do
      if ← isProp (← inferType ys[i]) then props := props.push i
    if props.isEmpty then return false
    return !(props == #[ys.size - 1] && tail.isConstOf ``False)

/-- `∃ data binders, hyp₁ ∧ … ∧ hypₙ` for the statement's top-level binders.
The binders are read through `let` and reducible definitions (`abbrev`), so a
hypothesis cannot hide behind either. One that hides behind any other
definition, in a conclusion that unfolds to binders with a hypothesis among
them (other than a negation's), makes the witness not checkable. -/
def witnessGoal (type : Expr) : MetaM WitnessGoal :=
  withReducible <| forallTelescopeReducing type fun xs body => withDefault do
    if ← hidesHypothesis body then return .unsupported
    let mut data : Array Expr := #[]
    let mut hyps : Array Expr := #[]
    let mut hypVars : Array Expr := #[]
    for x in xs do
      let t ← inferType x
      if ← isProp t then
        hyps := hyps.push t
        hypVars := hypVars.push x
      else
        data := data.push x
    if hyps.isEmpty then return .notNeeded
    let dependsOnHyp (e : Expr) : Bool := hypVars.any fun v => e.containsFVar v.fvarId!
    if hyps.any dependsOnHyp then return .unsupported
    for d in data do
      if dependsOnHyp (← inferType d) then return .unsupported
    let conj := hyps.pop.foldr (fun h acc => mkApp2 (mkConst ``And) h acc) hyps.back!
    let mut e := conj
    for x in data.reverse do
      e ← mkAppM ``Exists #[← mkLambdaFVars #[x] e]
    return .goal e

/-- Violations of the axiom policy, named with `pre`. -/
def axiomViolations (pre : String) (axioms : Array Name) : Array String :=
  axioms.filterMap fun ax =>
    if allowedAxioms.contains ax then none
    else some (if ax == ``sorryAx then s!"{pre}uses-sorry" else s!"{pre}disallowed-axiom:{ax}")

/-- Checks `<name>.nonvacuous`. Returns `none` when no witness is needed. -/
def checkWitness (name : Name) (type : Expr) : MetaM (Option Bool × Array String) := do
  match ← witnessGoal type with
  | .notNeeded => return (none, #[])
  | .unsupported => return (some false, #["nonvacuity-not-checkable"])
  | .goal g =>
    let wName := name ++ `nonvacuous
    let some wci := (← getEnv).find? wName | return (some false, #["no-nonvacuity-witness"])
    let mut v := axiomViolations "nonvacuity-witness-" (← collectAxioms wName)
    unless wci matches .thmInfo _ do v := v.push "nonvacuity-witness-not-a-theorem"
    unless ← withReducible (isDefEq g wci.type) do v := v.push "nonvacuity-witness-wrong-statement"
    return (some v.isEmpty, v)

/-- Which of an environment's modules belong to the toolchain, by module index. -/
abbrev ToolchainModules := Array Bool

/-- Which of `env`'s modules belong to the toolchain: those whose `.olean`,
found the way `importModules` found it (`findOLean`, on the same search path),
lies under the toolchain's library directory. Call it right after loading. -/
def toolchainModules (env : Environment) (sysroot : System.FilePath) : IO ToolchainModules := do
  let sysLib := sysroot / "lib" / "lean"
  let pre := (← IO.FS.realPath sysLib).toString ++ System.FilePath.pathSeparator.toString
  env.header.moduleNames.mapM fun m => do
    try
      -- Found under the toolchain's directory, and really there.
      let olean ← findOLean m
      return olean.toString.startsWith (sysLib.toString ++ "/") &&
        (← IO.FS.realPath olean).toString.startsWith pre
    catch _ => return false

def inToolchain (env : Environment) (tc : ToolchainModules) (n : Name) : Bool :=
  match env.getModuleIdxFor? n with
  | some idx => tc[idx.toNat]?.getD false
  | none => false

/-- `@[csimp]` rewrites registered by project modules, keyed by the constant
they replace in compiled code. Every entry is kept, global or scoped, so that
no rewrite hides another. Read from each imported module's entries:
`importModules` alone does not populate `CSimp.ext`'s combined state. -/
def csimpRewrites (env : Environment) (tc : ToolchainModules) :
    NameMap (Array Compiler.CSimp.Entry) := Id.run do
  let mut m : NameMap (Array Compiler.CSimp.Entry) := {}
  for i in [0:env.header.moduleNames.size] do
    if tc[i]?.getD false then continue
    for se in Compiler.CSimp.ext.ext.getModuleEntries env i do
      let e := match se with | .global e => e | .scoped _ e => e
      m := m.insert e.fromDeclName ((m.getD e.fromDeclName #[]).push e)
  return m

/-- Project constants (outside the toolchain) behind a statement: followed
through types, definition and `opaque` bodies, inductive types and their
constructors, and `@[csimp]` rewrites (the replacement and the theorem that
justifies it), since compiled code runs the replacement. -/
def projectDeps (env : Environment) (tc : ToolchainModules)
    (rw : NameMap (Array Compiler.CSimp.Entry)) (start : Expr) : Array Name := Id.run do
  let mut seen : NameSet := {}
  let mut out : Array Name := #[]
  let mut todo : Array Name := start.getUsedConstants
  while todo.size > 0 do
    let n := todo.back!
    todo := todo.pop
    if seen.contains n || inToolchain env tc n then continue
    seen := seen.insert n
    let some ci := env.find? n | continue
    out := out.push n
    todo := todo ++ ci.type.getUsedConstants
    match ci with
    | .defnInfo dv => todo := todo ++ dv.value.getUsedConstants
    | .opaqueInfo ov => todo := todo ++ ov.value.getUsedConstants
    | .inductInfo iv => todo := todo ++ iv.ctors.toArray
    | .ctorInfo cv => todo := todo.push cv.induct
    | _ => pure ()
    for ent in rw.getD n #[] do
      todo := (todo.push ent.toDeclName).push ent.thmName
  return out.qsort (·.toString < ·.toString)

/-- What the audit found about one linked declaration. -/
structure Finding where
  name : Name
  kind : String
  targets : List String
  statement : String
  fingerprint : String
  model : String
  modelDeps : Array Name
  axioms : Array Name
  nonvacuous : Option Bool
  violations : Array String
  approvedFingerprint : Option String := none
  approvedModel : Option String := none
  deriving Inhabited

/-- A placeholder is `sorry`, which Lean records as the axiom `sorryAx`. -/
def Finding.placeholders (f : Finding) : Bool := f.axioms.contains ``sorryAx

def kindName : ConstantInfo → String
  | .thmInfo _ => "theorem"
  | .defnInfo dv => if dv.safety == .unsafe then "unsafe def" else "def"
  | .axiomInfo _ => "axiom"
  | .opaqueInfo _ => "opaque"
  | _ => "other"

def auditDecl (tc : ToolchainModules) (rw : NameMap (Array Compiler.CSimp.Entry)) (name : Name)
    (ci : ConstantInfo) (targets₀ : List String) : MetaM Finding := do
  let env ← getEnv
  -- Links are compared as a set: reordering directive lines is not a change.
  let targets := (targets₀.toArray.qsort (· < ·)).toList
  let axioms ← collectAxioms name
  let statement := toString (← ppExpr ci.type)
  let mut violations := axiomViolations "" axioms
  match ci with
  | .thmInfo _ => pure ()
  | .axiomInfo _ => violations := violations.push "declaration-is-an-axiom"
  | _ => violations := violations.push "declaration-is-not-a-theorem"
  -- The source of a `formalizes` link is a proposition (formal-specifications
  -- `formalizes-relation`). The proof of concept caught a non-proposition only
  -- as "not a theorem"; it is named here too.
  unless ← isProp ci.type do
    violations := violations.push "declaration-is-not-a-proposition"
  let (nonvacuous, wv) ← checkWitness name ci.type
  violations := violations ++ wv
  let deps := projectDeps env tc rw ci.type
  for d in deps do
    if (Compiler.implementedByAttr.getParam? env d).isSome || isExtern env d then
      violations := violations.push s!"model-uses-implemented-by:{d}"
    -- A `@[csimp]` theorem swaps code in the compiled model (the oracle); it
    -- must itself pass the axiom policy, or the oracle may differ from what
    -- was proved.
    for ent in rw.getD d #[] do
      violations := violations ++
        axiomViolations s!"model-csimp-{ent.thmName}-" (← collectAxioms ent.thmName)
  return { name, kind := kindName ci, targets, statement, axioms, nonvacuous, violations,
           fingerprint := Digest.statement ci.levelParams ci.type,
           model := Digest.model env deps, modelDeps := deps }

/-- Audits every declaration of `mods` (or their submodules) that carries a
`formalizes` directive in its doc comment, read from the compiled
environment. -/
def auditModules (tc : ToolchainModules) (rw : NameMap (Array Compiler.CSimp.Entry))
    (mods : List Name) : MetaM (Array Finding) := do
  let mut out : Array Finding := #[]
  for (name, ci) in (← getEnv).constants.toList do
    let some idx := (← getEnv).getModuleIdxFor? name | continue
    let modName := (← getEnv).header.moduleNames[idx.toNat]!
    unless mods.any (fun m => m == modName || m.isPrefixOf modName) do continue
    let some doc ← findDocString? (← getEnv) name | continue
    let targets := formalizesTargets doc
    if targets.isEmpty then continue
    out := out.push (← auditDecl tc rw name ci targets)
  return out.qsort (fun a b => a.name.toString < b.name.toString)

/-- Project modules that register a `@[csimp]` rewrite of a toolchain function.
Such a rewrite may reach any compiled code that calls it, including inlined
toolchain code; it is refused outright. -/
def toolchainRewrites (env : Environment) (tc : ToolchainModules)
    (rw : NameMap (Array Compiler.CSimp.Entry)) : Array String := Id.run do
  let mut out := #[]
  for (_, ents) in rw.toList do
    for e in ents do
      if inToolchain env tc e.fromDeclName then
        out := out.push s!"project-csimp-rewrites-toolchain:{e.thmName}"
  return out

/-- One approved declaration, as recorded in the approval record. -/
structure Approved where
  fingerprint : String
  statement : String
  model : String
  formalizes : List String

/-- The approval record: the digest scheme and toolchain it was generated with,
and one entry per approved declaration. Generated with `--write-approvals`,
never edited by hand. -/
structure Approvals where
  toolchain : String
  approved : List (String × Approved)

/-- Reads an approval record. A record written with another digest scheme (or
none: the 32-bit `Expr` hashes of earlier builds) is refused with
`digest-scheme:<scheme>`, never compared. -/
def parseApprovals (text : String) : Except String Approvals := do
  let j ← Json.parse text
  let scheme := (j.getObjValAs? String "digest").toOption.getD "none"
  if scheme != Digest.digestScheme then throw s!"digest-scheme:{scheme}"
  let toolchain ← j.getObjValAs? String "toolchain"
  match ← j.getObjVal? "approved" with
  | .obj kvs =>
    let approved ← kvs.toList.mapM fun (k, v) => do
      return (k, { fingerprint := ← v.getObjValAs? String "fingerprint"
                   statement := ← v.getObjValAs? String "statement"
                   model := ← v.getObjValAs? String "model"
                   formalizes := ← v.getObjValAs? (List String) "formalizes" })
    return { toolchain, approved }
  | _ => throw "\"approved\" must be an object"

/-- Compares findings with the approval record. Returns the updated findings and
the violations that belong to no linked declaration. -/
def applyApprovals (findings : Array Finding) (approvals : Option Approvals) :
    Array Finding × Array String := Id.run do
  let mut findings := findings
  let mut extra : Array String := #[]
  let some a := approvals
    | -- No record means no declaration is approved (formal-specifications
      -- `approved-statements`); the proof of concept skipped the check instead.
      return (findings.map fun f => { f with violations := f.violations.push "not-approved" }, extra)
  -- Fingerprints and digests describe terms as this toolchain elaborates
  -- them: a different toolchain needs a re-approval even if they agree.
  if a.toolchain != Lean.versionString then
    extra := extra.push s!"toolchain-changed-since-approval:{a.toolchain}->{Lean.versionString}"
  for (decl, ap) in a.approved do
    match findings.findIdx? (·.name.toString == decl) with
    | none => extra := extra.push s!"approved-proposition-missing:{decl}"
    | some i =>
      let f := findings[i]!
      let mut v := #[]
      if f.fingerprint != ap.fingerprint || f.statement != ap.statement then
        v := v.push "statement-changed-since-approval"
      if f.model != ap.model then
        v := v.push "model-changed-since-approval"
      if f.targets != ap.formalizes then
        v := v.push "links-changed-since-approval"
      findings := findings.modify i fun f =>
        { f with violations := f.violations ++ v,
                 approvedFingerprint := some ap.fingerprint, approvedModel := some ap.model }
  for i in [0:findings.size] do
    let f := findings[i]!
    unless a.approved.any (·.1 == f.name.toString) do
      findings := findings.modify i fun f => { f with violations := f.violations.push "not-approved" }
  return (findings, extra)

/-- The approval record for the current findings. -/
def renderApprovals (findings : Array Finding) : Json :=
  let approved := Json.mkObj (findings.toList.map fun f =>
    (f.name.toString, Json.mkObj [("fingerprint", toJson f.fingerprint),
                                  ("statement", toJson f.statement),
                                  ("model", toJson f.model),
                                  ("formalizes", toJson f.targets)]))
  Json.mkObj [("digest", toJson Digest.digestScheme), ("toolchain", toJson Lean.versionString),
              ("approved", approved)]

end SpecscoreLeanCheck
