/-!
# SpecsCore lifecycle model: vocabulary

Plain data types shared by the per-kind tables (`Tables.lean`), the transition
function (`Transition.lean`) and the derivations (`Derive.lean`).

Statuses are canonical `String`s spelled exactly as the specifications spell
them (`In Review`, `in_progress`, ...). A string keeps the tables readable as
copies of the specs' own matrices and makes the oracle's JSON trivial; the
model never compares statuses other than through the tables.

This file is written from the specifications only (see `PILOT.md`, Scope), never
from specscore-cli's Go source.
-/

namespace SpecscoreLifecycle

/-- The status-bearing artifact kinds that have a `change-status` verb. -/
inductive Kind where
  | idea | feature | plan | decision | seed | task | issue | lesson
  deriving DecidableEq, Repr, Inhabited, BEq

def Kind.all : List Kind :=
  [.idea, .feature, .plan, .decision, .seed, .task, .issue, .lesson]

def Kind.name : Kind → String
  | .idea => "idea" | .feature => "feature" | .plan => "plan"
  | .decision => "decision" | .seed => "seed" | .task => "task"
  | .issue => "issue" | .lesson => "lesson"

/-- Parse a kind name. `sidekick` is accepted as an alias of `seed`
(the CLI verb is `specscore sidekick change-status`). -/
def Kind.ofString? : String → Option Kind
  | "idea" => some .idea | "feature" => some .feature | "plan" => some .plan
  | "decision" => some .decision | "seed" => some .seed | "sidekick" => some .seed
  | "task" => some .task | "issue" => some .issue | "lesson" => some .lesson
  | _ => none

/-- Idea type (idea#req:type-field). Only feature-request Ideas have a derived band. -/
inductive IdeaType where
  | featureRequest | changeRequest
  deriving DecidableEq, Repr, Inhabited, BEq

/-- What an Idea's `**Promotes To:**` names (cli/idea/change-status#req:derived-band-precondition). -/
inductive Promotion where
  /-- empty `**Promotes To:**` -/
  | none
  /-- at least one Feature in this tree; its statuses are given in `featureStatuses` -/
  | local
  /-- a Feature in another repository, whose status this tree cannot see -/
  | crossRepo
  deriving DecidableEq, Repr, Inhabited, BEq

/-- How a kind's verb handles `--note`. -/
inductive NoteFlag where
  /-- the verb has no `--note` flag; supplying one is an unknown flag (exit 2) -/
  | unsupported
  /-- `--note` writes a `## Resolution` section (lifecycle-transitions#req:optional-transition-note) -/
  | resolution
  /-- `--note` writes a `**Note:**` field (cli/task/change-status#req:task-annotation-fields) -/
  | taskField
  deriving DecidableEq, Repr, Inhabited, BEq

/-- Where a kind's status lives on disk. -/
inductive Surface where
  | body | frontmatter
  deriving DecidableEq, Repr, Inhabited, BEq

def Surface.name : Surface → String
  | .body => "body" | .frontmatter => "frontmatter"

/-- One `change-status` request. Defaults describe the plainest case, so a
request names only what matters to it. `src` is the status currently on disk
(JSON key `from`; `from` is a Lean keyword). -/
structure Request where
  kind : Kind
  src : String
  to : String
  /-- `--note` (present = flag supplied, possibly blank) -/
  note : Option String := none
  /-- `--successor` -/
  successor : Option String := none
  /-- whether `--successor` resolves to an existing artifact of the same kind -/
  successorExists : Bool := true
  /-- task `--evidence` -/
  evidence : Option String := none
  /-- task `--repo` / `--commit` / `--branch` -/
  repo : Option String := none
  commit : Option String := none
  branch : Option String := none
  /-- issue: current frontmatter `severity` (none = absent) -/
  currentSeverity : Option String := none
  /-- issue `--severity` / `--reason` / `--notes` -/
  severity : Option String := none
  reason : Option String := none
  notes : Option String := none
  /-- idea: type, promotion and the statuses of local promoting Features -/
  ideaType : IdeaType := .featureRequest
  promotesTo : Promotion := .none
  featureStatuses : List String := []
  /-- feature: the band an `Amending` Feature was entered from, when known -/
  amendedFrom : Option String := none
  /-- lesson: the current Enforcement receipt equals one an audited correction recorded -/
  receiptDisproved : Bool := false
  /-- lesson: `**Control:**` names a mechanism or `none-yet: <why>` (L-010) -/
  controlNamesMechanism : Bool := true
  deriving Repr, Inhabited

/-- A side effect of an allowed transition, in the order the verb performs it. -/
inductive Effect where
  | statusRewrite (surface : Surface) (src dst : String)
  | relocate (dir : String)
  | setFrontmatter (key value : String)
  | supersededBy (successor : String)
  | resolutionNote (text : String)
  | taskField (field value : String)
  /-- `spec lint --fix` index sync; `none` where the spec names no index -/
  | indexSync (index : Option String)
  deriving DecidableEq, Repr, Inhabited, BEq

/-- Why a request is refused. Each maps to one exit code (`Reason.exitCode`). -/
inductive Reason where
  | unknownStatus
  | notSettable
  | flagNotSupported
  | noteRequired
  | successorRequired
  | successorUnresolved
  | successorNotAllowed
  | provenanceRequiresComplete
  | provenanceCommitRequired
  | severityRequired
  | severityInvalid
  | rejectionReasonRequired
  | rejectionReasonInvalid
  | rejectionFlagNotAllowed
  | invalidTransition
  | amendingBandMismatch
  | derivedBandUnpromoted
  | receiptDisproved
  | controlNotMechanism
  | statusNotPersisted
  deriving DecidableEq, Repr, Inhabited, BEq

def Reason.name : Reason → String
  | .unknownStatus => "unknown-status"
  | .notSettable => "not-settable"
  | .flagNotSupported => "flag-not-supported"
  | .noteRequired => "note-required"
  | .successorRequired => "successor-required"
  | .successorUnresolved => "successor-unresolved"
  | .successorNotAllowed => "successor-not-allowed"
  | .provenanceRequiresComplete => "provenance-requires-complete"
  | .provenanceCommitRequired => "provenance-commit-required"
  | .severityRequired => "severity-required"
  | .severityInvalid => "severity-invalid"
  | .rejectionReasonRequired => "rejection-reason-required"
  | .rejectionReasonInvalid => "rejection-reason-invalid"
  | .rejectionFlagNotAllowed => "rejection-flag-not-allowed"
  | .invalidTransition => "invalid-transition"
  | .amendingBandMismatch => "amending-band-mismatch"
  | .derivedBandUnpromoted => "derived-band-unpromoted"
  | .receiptDisproved => "receipt-disproved"
  | .controlNotMechanism => "control-not-mechanism"
  | .statusNotPersisted => "status-not-persisted"

/-- Exit code per lifecycle-transitions' shared exit-code mapping and each verb's
own table: 2 = invalid arguments, 4 = invalid transition/state, 10 = the
post-mutation sync left another status on disk (rolled back). -/
def Reason.exitCode : Reason → Nat
  | .invalidTransition | .amendingBandMismatch | .derivedBandUnpromoted
  | .receiptDisproved | .controlNotMechanism => 4
  | .statusNotPersisted => 10
  | _ => 2

/-- A refusal: the reason, a detail (e.g. the offending flag), the status left on
disk, the legal targets from it (filled for `invalid-transition`), and the status
the derivation would leave (filled for `status-not-persisted`). -/
structure Refusal where
  reason : Reason
  detail : String := ""
  status : String
  legalTargets : List String := []
  derived : Option String := none
  deriving DecidableEq, Repr, Inhabited, BEq

structure Allowed where
  src : String
  dst : String
  effects : List Effect
  deriving DecidableEq, Repr, Inhabited, BEq

abbrev Outcome := Except Refusal Allowed

instance : BEq Outcome where
  beq a b := match a, b with
    | .ok x, .ok y => x == y
    | .error x, .error y => x == y
    | _, _ => false

/-! ### String helpers (core only) -/

def lower (s : String) : String := s.map Char.toLower

def trim (s : String) : String := s.trimAscii.toString

def isBlank (s : String) : Bool := (trim s).isEmpty

/-- Case-insensitive lookup of `s` in `xs`, returning the canonical spelling. -/
def canonicalIn (xs : List String) (s : String) : Option String :=
  xs.find? (fun x => lower x == lower s)

end SpecscoreLifecycle
