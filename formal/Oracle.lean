import Lean.Data.Json
import SpecscoreLifecycle

/-!
# lifecycle-oracle: the lifecycle model as an executable reference

Reads one JSON request per line on stdin and writes one JSON result per line on
stdout, using the very definitions in `SpecscoreLifecycle`. A differential test
sends the same requests to specscore-cli's `change-status` code and compares.
The protocol is specified in README.md ("Oracle protocol"); this file is its
only implementation.

A malformed request is answered with {"ok":false,"error":"bad-request: ..."} and
makes the process exit 2 at the end, so a broken harness cannot pass.
-/

open Lean SpecscoreLifecycle

/-! ### Reading requests -/

def optField (j : Json) (k : String) : Option Json :=
  match j.getObjVal? k with
  | .ok .null => none
  | .ok v => some v
  | .error _ => none

def optStr (j : Json) (k : String) : Except String (Option String) :=
  match optField j k with
  | none => pure none
  | some v => match v.getStr? with
    | .ok s => pure (some s)
    | .error _ => throw s!"field {k} must be a string"

def optBool (j : Json) (k : String) (dflt : Bool) : Except String Bool :=
  match optField j k with
  | none => pure dflt
  | some (.bool b) => pure b
  | some _ => throw s!"field {k} must be a boolean"

def optStrList (j : Json) (k : String) : Except String (List String) :=
  match optField j k with
  | none => pure []
  | some v => do
    let arr ← v.getArr?
    arr.toList.mapM fun x => match x.getStr? with
      | .ok s => pure s
      | .error _ => throw s!"field {k} must be an array of strings"

def reqStr (j : Json) (k : String) : Except String String :=
  match optField j k with
  | some (.str s) => pure s
  | _ => throw s!"missing string field {k}"

def parseKind (j : Json) : Except String Kind := do
  let k ← reqStr j "kind"
  match Kind.ofString? k with
  | some kind => pure kind
  | none => throw s!"unknown kind {k}"

def parseIdeaType (j : Json) : Except String IdeaType := do
  match ← optStr j "ideaType" with
  | none | some "feature-request" => pure .featureRequest
  | some "change-request" => pure .changeRequest
  | some other => throw s!"unknown ideaType {other}"

def parsePromotion (j : Json) : Except String Promotion := do
  match ← optStr j "promotesTo" with
  | none | some "none" => pure .none
  | some "local" => pure .local
  | some "cross-repo" => pure .crossRepo
  | some other => throw s!"unknown promotesTo {other}"

def parseRequest (j : Json) : Except String Request := do
  pure {
    kind := ← parseKind j
    src := ← reqStr j "from"
    to := ← reqStr j "to"
    note := ← optStr j "note"
    successor := ← optStr j "successor"
    successorExists := ← optBool j "successorExists" true
    evidence := ← optStr j "evidence"
    repo := ← optStr j "repo"
    commit := ← optStr j "commit"
    branch := ← optStr j "branch"
    currentSeverity := ← optStr j "currentSeverity"
    severity := ← optStr j "severity"
    reason := ← optStr j "reason"
    notes := ← optStr j "notes"
    ideaType := ← parseIdeaType j
    promotesTo := ← parsePromotion j
    featureStatuses := ← optStrList j "featureStatuses"
    amendedFrom := ← optStr j "amendedFrom"
    receiptDisproved := ← optBool j "receiptDisproved" false
    controlNamesMechanism := ← optBool j "controlNamesMechanism" true
  }

/-! ### Writing results -/

def strs (xs : List String) : Json := Json.arr (xs.map Json.str).toArray

def optJson (o : Option String) : Json := match o with
  | some s => Json.str s
  | none => Json.null

def effectJson : Effect → Json
  | .statusRewrite surface src dst => Json.mkObj [("effect", "status-rewrite"),
      ("surface", surface.name), ("from", src), ("to", dst)]
  | .relocate dir => Json.mkObj [("effect", "relocate"), ("dir", dir)]
  | .setFrontmatter key value => Json.mkObj [("effect", "set-frontmatter"),
      ("key", key), ("value", value)]
  | .supersededBy s => Json.mkObj [("effect", "superseded-by"), ("successor", s)]
  | .resolutionNote text => Json.mkObj [("effect", "resolution-note"), ("text", text)]
  | .taskField field value => Json.mkObj [("effect", "task-field"),
      ("field", field), ("value", value)]
  | .indexSync index => Json.mkObj [("effect", "index-sync"), ("index", optJson index)]

def outcomeJson (q : Request) (o : Outcome) : Json :=
  match o with
  | .ok a => Json.mkObj [("ok", true), ("allowed", true), ("kind", q.kind.name),
      ("from", a.src), ("to", a.dst), ("status", a.dst), ("exit", (0 : Nat)),
      ("effects", Json.arr (a.effects.map effectJson).toArray)]
  | .error e => Json.mkObj [("ok", true), ("allowed", false), ("kind", q.kind.name),
      ("reason", e.reason.name), ("exit", e.reason.exitCode), ("detail", e.detail),
      ("status", e.status), ("legalTargets", strs e.legalTargets),
      ("derivedStatus", optJson e.derived)]

def derivationJson : Derivation → Json
  | .status s => Json.str s
  | .undetermined => Json.str "undetermined"
  | .notApplicable => Json.str "not-applicable"

def kindJson (k : KindSpec) : Json :=
  let arc (a : String × String) : Json := Json.mkObj [
    ("from", a.1), ("to", a.2),
    ("noteRequired", k.noteRequiredTargets.contains a.2),
    ("successorRequired", k.successorTargets.contains a.2),
    ("effects", Json.arr ((k.baseEffects a.1 a.2 ++ k.indexEffect).map effectJson).toArray)]
  Json.mkObj [
    ("kind", k.kind.name),
    ("statuses", strs k.statuses),
    ("targets", strs k.targets),
    ("derivedTargets", strs k.derivedTargets),
    ("derived", strs k.derived),
    ("initial", k.initial),
    ("initialOnly", strs k.initialOnly),
    ("terminal", strs k.terminal),
    ("noteFlag", match k.noteFlag with
      | .unsupported => "none" | .resolution => "resolution" | .taskField => "task-field"),
    ("successorFlag", k.successorFlag),
    ("statusSurface", k.surface.name),
    ("fromCaseInsensitive", k.fromCaseInsensitive),
    ("transitions", Json.arr (k.arcs.map arc).toArray)]

def handle (j : Json) : Except String Json := do
  let op ← reqStr j "op"
  match op with
  | "transition" =>
    let q ← parseRequest j
    pure (outcomeJson q (transition q))
  | "list" =>
    let kinds ← match ← optStr j "kind" with
      | none => pure Kind.all
      | some k => match Kind.ofString? k with
        | some kind => pure [kind]
        | none => throw s!"unknown kind {k}"
    pure <| Json.mkObj [("ok", true),
      ("kinds", Json.arr (kinds.map (kindJson ∘ specOf)).toArray)]
  | "derive-idea" =>
    let t ← parseIdeaType j
    let fs ← optStrList j "featureStatuses"
    pure <| Json.mkObj [("ok", true), ("derived", derivationJson (deriveIdea t fs))]
  | "derive-plan" =>
    let cur ← reqStr j "current"
    let ts ← optStrList j "taskStatuses"
    pure <| Json.mkObj [("ok", true), ("derived", derivationJson (derivePlan cur ts))]
  | other => throw s!"unknown op {other}"

partial def loop (stdin : IO.FS.Stream) (stdout : IO.FS.Stream) (bad : Nat) : IO Nat := do
  let line ← stdin.getLine
  if line.isEmpty then return bad
  let line := line.trimAscii.toString
  if line.isEmpty then loop stdin stdout bad else
  let out := match Json.parse line >>= handle with
    | .ok j => (j, bad)
    | .error msg => (Json.mkObj [("ok", false), ("error", s!"bad-request: {msg}")], bad + 1)
  stdout.putStrLn out.1.compress
  loop stdin stdout out.2

def main : IO UInt32 := do
  let bad ← loop (← IO.getStdin) (← IO.getStdout) 0
  (← IO.getStdout).flush
  return if bad == 0 then 0 else 2
