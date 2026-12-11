import SpecscoreLifecycle.Tables
import SpecscoreLifecycle.Derive

/-!
# SpecsCore lifecycle model: `change-status`

`transition` decides one `specscore <kind> change-status` request: allowed (with
the resulting status and side effects) or refused (with a named reason and the
exit code the specs assign it).

Checks run in this order. The specs fix only part of it (an unrecognized or
derived `--to` exits 2 "BEFORE any state-machine check"; flag errors exit 2
"before any mutation"); the rest is a model choice recorded as Finding F-17.

1. flags the kind's verb does not have (`flag-not-supported`, 2);
2. `--to` recognition (`unknown-status`, 2), then derived targets (`not-settable`, 2);
3. requirements keyed on `--to`: note, successor, task provenance, issue
   severity and rejection reason (2);
4. the legal-transition matrix (`invalid-transition`, 4);
5. state preconditions after the matrix: Feature `Amending` band, Idea derived
   band, Lesson receipt and L-010 control (4);
6. the post-sync re-derivation of a feature-request Idea (`status-not-persisted`, 10).

Not modelled (PILOT.md, Scope): file resolution (3), locks, expected-byte fences,
coordination branch, preflight lint and archive collisions (1), I/O and lint
failures (10), `--dry-run`, `--amend-provenance`, plan-inline task mode and
Lesson note hygiene.
-/

namespace SpecscoreLifecycle

private def refuse {α : Type} (r : Reason) (status : String) (detail : String := "")
    (legal : List String := []) (derived : Option String := none) : Except Refusal α :=
  .error { reason := r, detail, status, legalTargets := legal, derived }

/-- Issue severity levels (cli/issue/change-status#req:severity-required-on-transition). -/
def issueSeverities : List String := ["low", "medium", "high", "critical"]

/-- Issue rejection reasons (cli/issue/change-status#req:rejection-reason-required). -/
def issueRejectionReasons : List String :=
  ["not-a-defect", "wont-fix", "duplicate", "not-reproducible", "by-design", "deferred"]

/-- `--evidence` normalization: split on commas, trim, drop empties, rejoin with ", "
(cli/task/change-status#req:task-annotation-fields). -/
def normalizeEvidence (s : String) : String :=
  ", ".intercalate (((s.splitOn ",").map trim).filter (!·.isEmpty))

/-- `**Implemented-by:**` reference: `<repo>@<sha>` or bare `<sha>`, optionally
followed by ` (<branch>)` (cli/task/change-status#req:provenance-ref-assembly). -/
def provenanceRef (repo : Option String) (commit : String) (branch : Option String) : String :=
  (repo.map (· ++ "@")).getD "" ++ commit ++ (branch.map (" (" ++ · ++ ")")).getD ""

/-- The on-disk status as the verb reads it: canonical spelling when recognized.
Only the seed verb is specified to read its status case-insensitively. -/
def canonicalFrom (k : KindSpec) (s : String) : Option String :=
  if k.fromCaseInsensitive then canonicalIn k.statuses s else k.statuses.find? (· == s)

def transition (q : Request) : Outcome := do
  let k := specOf q.kind
  let src := (canonicalFrom k q.src).getD q.src
  -- 1. flags this kind's verb does not define
  if q.note.isSome && k.noteFlag == .unsupported then
    refuse .flagNotSupported src "--note"
  if q.successor.isSome && !k.successorFlag then
    refuse .flagNotSupported src "--successor"
  if q.kind != .task then
    for (flag, v) in [("--evidence", q.evidence), ("--repo", q.repo), ("--commit", q.commit),
                      ("--branch", q.branch)] do
      if v.isSome then refuse .flagNotSupported src flag
  if q.kind != .issue then
    for (flag, v) in [("--severity", q.severity), ("--reason", q.reason), ("--notes", q.notes)] do
      if v.isSome then refuse .flagNotSupported src flag
  -- 2. --to recognition
  let some dst := canonicalIn k.targets q.to
    | if (canonicalIn k.derivedTargets q.to).isSome then refuse .notSettable src q.to
      else refuse .unknownStatus src q.to
  -- 3. requirements keyed on --to
  if k.noteRequiredTargets.contains dst && (q.note.map isBlank).getD true then
    refuse .noteRequired src dst
  if k.successorFlag then
    if k.successorTargets.contains dst then
      if (q.successor.map isBlank).getD true then refuse .successorRequired src dst
      if !q.successorExists then refuse .successorUnresolved src (q.successor.getD "")
    else if q.successor.isSome then refuse .successorNotAllowed src dst
  if q.kind == .task && (q.repo.isSome || q.commit.isSome || q.branch.isSome) then
    if dst != "complete" then refuse .provenanceRequiresComplete src dst
    if q.commit.isNone then refuse .provenanceCommitRequired src dst
  if q.kind == .issue then
    if let some s := q.severity then
      if !issueSeverities.contains s then refuse .severityInvalid src s
    let unset := match q.currentSeverity with
      | none => true
      | some s => s == "unset" || isBlank s
    if unset && q.severity.isNone then refuse .severityRequired src dst
    if dst == "rejected" then
      match q.reason with
      | none => refuse .rejectionReasonRequired src dst
      | some r => if !issueRejectionReasons.contains r then refuse .rejectionReasonInvalid src r
    else
      if q.reason.isSome then refuse .rejectionFlagNotAllowed src "--reason"
      if q.notes.isSome then refuse .rejectionFlagNotAllowed src "--notes"
  -- 4. the legal-transition matrix
  if !(k.statuses.contains src && k.arcs.contains (src, dst)) then
    refuse .invalidTransition src "" (k.successorsOf src)
  -- 5. state preconditions
  if q.kind == .feature && src == "Amending" then
    if let some band := q.amendedFrom then
      if lower band != lower dst then refuse .amendingBandMismatch src band
  if q.kind == .idea && q.ideaType == .featureRequest && ideaSpec.derived.contains dst then
    match q.promotesTo with
    | .none => refuse .derivedBandUnpromoted src dst
    | .crossRepo => pure ()
    | .local =>
      -- 6. the post-mutation sync re-derives the band; the verb rolls back on disagreement
      match deriveIdea q.ideaType q.featureStatuses with
      | .status d => if d != dst then refuse .statusNotPersisted src dst [] (some d)
      | _ => refuse .statusNotPersisted src dst [] (some "undetermined")
  if q.kind == .lesson then
    if dst == "Enforced" && q.receiptDisproved then refuse .receiptDisproved src dst
    if dst == "Recorded" && !q.controlNamesMechanism then refuse .controlNotMechanism src dst
  -- allowed: assemble the side effects
  let successor := if k.successorTargets.contains dst then
      (q.successor.map Effect.supersededBy).toList else []
  let note := match k.noteFlag, q.note with
    | .resolution, some n => if isBlank n then [] else [Effect.resolutionNote n]
    | _, _ => []
  let taskFields := if q.kind != .task then [] else
    (q.commit.map (fun c => Effect.taskField "Implemented-by" (provenanceRef q.repo c q.branch))).toList ++
    (match q.note with
      | some n => if isBlank n then [] else [Effect.taskField "Note" (trim n)]
      | none => []) ++
    (match q.evidence with
      | some e => let v := normalizeEvidence e; if v.isEmpty then [] else [Effect.taskField "Evidence" v]
      | none => [])
  let issueFields := if q.kind != .issue then [] else
    (q.severity.map (Effect.setFrontmatter "severity")).toList ++
    (q.reason.map (Effect.setFrontmatter "rejection_reason")).toList ++
    (q.notes.map (Effect.setFrontmatter "rejection_notes")).toList
  pure { src, dst,
         effects := k.baseEffects src dst ++ successor ++ note ++ taskFields ++ issueFields ++
                    k.indexEffect }

/-! ### Convenience predicates for the executable examples -/

def Outcome.allowsTo (o : Outcome) (s : String) : Bool :=
  match o with | .ok a => a.dst == s | .error _ => false

def Outcome.refusedWith (o : Outcome) (r : Reason) : Bool :=
  match o with | .ok _ => false | .error e => e.reason == r

def Outcome.exitCode (o : Outcome) : Nat :=
  match o with | .ok _ => 0 | .error e => e.reason.exitCode

def Outcome.hasEffect (o : Outcome) (e : Effect) : Bool :=
  match o with | .ok a => a.effects.contains e | .error _ => false

def Outcome.effects (o : Outcome) : List Effect :=
  match o with | .ok a => a.effects | .error _ => []

def Outcome.legalTargets (o : Outcome) : List String :=
  match o with | .ok _ => [] | .error e => e.legalTargets

/-- One request's verdict, as a short string: `ok:<dst>` or `<reason>`. -/
def verdict (q : Request) : String :=
  match transition q with
  | .ok a => s!"ok:{a.dst}"
  | .error e => e.reason.name

end SpecscoreLifecycle
