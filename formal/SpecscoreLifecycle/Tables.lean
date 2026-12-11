import SpecscoreLifecycle.Types

/-!
# SpecsCore lifecycle model: one table per kind

Each `KindSpec` is a transcription of one kind's specification. Both the
transition function and the oracle's `list` request read these tables, so the
legal-transition matrix exists in exactly one place.

Source precedence (PILOT.md, Scope): a kind's own `change-status` verb spec in
specscore-cli `spec/features/cli/<kind>/change-status/` is the most explicit
source; the specscore/specscore meta-spec (`spec/features/<kind>/`) is the
cross-check. Decision has no verb spec, so it is transcribed from the meta-spec.
Every place where the two disagree is a Finding in PILOT.md; the comment on the
table entry names it (F-nn).
-/

namespace SpecscoreLifecycle

structure KindSpec where
  kind : Kind
  /-- every status the verb recognizes on disk, canonical spelling -/
  statuses : List String
  /-- the `--to` values the verb accepts as settable -/
  targets : List String
  /-- recognized statuses that `--to` refuses as derived (exit 2, `not-settable`) -/
  derivedTargets : List String := []
  /-- statuses set by derivation rather than by an author (informational, for `list`) -/
  derived : List String := []
  /-- the status the kind's `new`/scaffold verb writes -/
  initial : String
  /-- the legal-transition matrix -/
  arcs : List (String × String)
  noteFlag : NoteFlag
  /-- `--to` values on which `--note` is mandatory (reason-required) -/
  noteRequiredTargets : List String := []
  /-- whether the verb has a `--successor` flag -/
  successorFlag : Bool := false
  /-- `--to` values on which `--successor` is mandatory -/
  successorTargets : List String := []
  /-- `--to` values whose transition relocates the file, and the destination directory -/
  relocations : List (String × String) := []
  /-- frontmatter keys added on every allowed transition -/
  addFrontmatter : List (String × String) := []
  surface : Surface
  /-- whether the on-disk `from` status is matched case-insensitively -/
  fromCaseInsensitive : Bool := false
  /-- `none`: no index sync; `some none`: sync, index not named; `some (some p)`: sync of `p` -/
  indexSync : Option (Option String)
  deriving Repr, Inhabited

/-- Idea: cli/idea/change-status legal-transition matrix (19 rows); statuses per
status-vocabulary#req:per-artifact-status-sets. No `--note` flag (F-03). -/
def ideaSpec : KindSpec where
  kind := .idea
  statuses := ["Draft", "In Review", "Approved", "Specifying", "Specified",
               "Implementing", "Implemented", "Rejected", "Stale"]
  targets := ["Draft", "In Review", "Approved", "Specifying", "Specified",
              "Implementing", "Implemented", "Rejected", "Stale"]
  derived := ["Specifying", "Specified", "Implementing", "Implemented"]
  initial := "Draft"
  arcs := [
    ("Draft", "In Review"), ("Draft", "Approved"), ("Draft", "Rejected"), ("Draft", "Stale"),
    ("In Review", "Approved"), ("In Review", "Rejected"), ("In Review", "Stale"),
    ("Approved", "Rejected"), ("Approved", "Specifying"), ("Approved", "Stale"),
    ("Specifying", "Specified"), ("Specifying", "Rejected"), ("Specifying", "Stale"),
    ("Specified", "Implementing"), ("Specified", "Rejected"), ("Specified", "Stale"),
    ("Implementing", "Implemented"), ("Implementing", "Rejected"), ("Implementing", "Stale")]
  noteFlag := .unsupported
  surface := .body
  indexSync := some (some "spec/ideas/README.md")

/-- Feature: cli/feature/change-status legal-transition matrix (18 rows, including
the legacy `Planned` source, F-05). `Amending` returns to the band it came from
when that band is known (status-vocabulary#req:feature-amending, F-07). -/
def featureSpec : KindSpec where
  kind := .feature
  statuses := ["Draft", "In Review", "Approved", "Implementing", "Stable", "Amending",
               "Rejected", "Deprecated", "Planned"]
  targets := ["Draft", "In Review", "Approved", "Implementing", "Stable", "Amending",
              "Rejected", "Deprecated", "Planned"]
  initial := "Draft"
  arcs := [
    ("Draft", "In Review"), ("Draft", "Approved"), ("Draft", "Deprecated"),
    ("In Review", "Approved"), ("In Review", "Rejected"),
    ("Approved", "Implementing"), ("Approved", "Amending"), ("Approved", "Rejected"),
    ("Approved", "Deprecated"),
    ("Implementing", "Stable"), ("Implementing", "Deprecated"),
    ("Stable", "Amending"), ("Amending", "Stable"), ("Amending", "Approved"),
    ("Stable", "Deprecated"),
    ("Planned", "In Review"), ("Planned", "Approved"), ("Planned", "Deprecated")]
  noteFlag := .unsupported
  surface := .body
  indexSync := some (some "spec/features/README.md")

/-- Plan: cli/plan/change-status matrix (20 human-authored rows). The execution
band is lint-derived: recognized, refused as `--to` (exit 2). -/
def planSpec : KindSpec where
  kind := .plan
  statuses := ["Draft", "In Review", "Approved", "Executing", "Blocked", "Implemented",
               "Failed", "Rejected", "Withdrawn", "Superseded", "Deprecated"]
  targets := ["Draft", "In Review", "Approved", "Rejected", "Withdrawn", "Superseded",
              "Deprecated"]
  derivedTargets := ["Executing", "Blocked", "Implemented", "Failed"]
  derived := ["Executing", "Blocked", "Implemented", "Failed"]
  initial := "Draft"
  arcs := [
    ("Draft", "In Review"), ("Draft", "Approved"),
    ("In Review", "Draft"), ("In Review", "Approved"), ("In Review", "Rejected")] ++
    (["Approved", "Executing", "Blocked", "Implemented", "Failed"].flatMap fun s =>
      [(s, "Withdrawn"), (s, "Superseded"), (s, "Deprecated")])
  noteFlag := .resolution
  noteRequiredTargets := ["Withdrawn", "Superseded"]
  successorFlag := true
  successorTargets := ["Superseded"]
  surface := .body
  indexSync := some (some "spec/plans/README.md")

/-- Decision: no verb spec exists (F-20); transcribed from the meta-spec
decision#status-lifecycle diagram and REQs archived-location and
superseded-requires-successor. -/
def decisionSpec : KindSpec where
  kind := .decision
  statuses := ["Draft", "In Review", "Approved", "Rejected", "Superseded", "Deprecated"]
  targets := ["Draft", "In Review", "Approved", "Rejected", "Superseded", "Deprecated"]
  initial := "Draft"
  arcs := [
    ("Draft", "In Review"), ("In Review", "Approved"), ("In Review", "Rejected"),
    ("Approved", "Superseded"), ("Approved", "Deprecated")]
  noteFlag := .resolution
  successorFlag := true
  successorTargets := ["Superseded"]
  relocations := [("Rejected", "spec/decisions/archived/"),
                  ("Superseded", "spec/decisions/archived/"),
                  ("Deprecated", "spec/decisions/archived/")]
  surface := .body
  indexSync := some (some "spec/decisions/README.md")

/-- Sidekick seed: cli/sidekick/change-status. Status lives in frontmatter, is
written lowercase `queued` by `sidekick new`, and is matched case-insensitively
(AC non-queued-source-rejected / implemented-relocates-and-tags). -/
def seedSpec : KindSpec where
  kind := .seed
  statuses := ["Queued", "Implemented", "Rejected", "Stale"]
  targets := ["Implemented", "Rejected", "Stale"]
  initial := "queued"
  arcs := [("Queued", "Implemented"), ("Queued", "Rejected"), ("Queued", "Stale")]
  noteFlag := .resolution
  noteRequiredTargets := ["Rejected"]
  relocations := [("Implemented", "spec/ideas/archived/"),
                  ("Rejected", "spec/ideas/archived/"),
                  ("Stale", "spec/ideas/archived/")]
  addFrontmatter := [("type", "sidekick-seed")]
  surface := .frontmatter
  fromCaseInsensitive := true
  indexSync := some none

/-- Task: cli/task/change-status#req:task-legal-transition-matrix (board mode).
`failed` is terminal here; the meta-spec allows `failed → queued` (F-01). -/
def taskSpec : KindSpec where
  kind := .task
  statuses := ["planning", "queued", "in_progress", "blocked", "complete", "failed", "aborted"]
  targets := ["planning", "queued", "in_progress", "blocked", "complete", "failed", "aborted"]
  initial := "planning"
  arcs := [
    ("planning", "queued"), ("planning", "aborted"),
    ("queued", "in_progress"), ("queued", "aborted"),
    ("in_progress", "blocked"), ("in_progress", "complete"), ("in_progress", "failed"),
    ("in_progress", "aborted"),
    ("blocked", "in_progress"), ("blocked", "aborted")]
  noteFlag := .taskField
  surface := .body
  indexSync := none

/-- Issue: cli/issue/change-status. `--to=open` is not a recognized target value
(REQ target-status-flag), so it exits 2, not 4. -/
def issueSpec : KindSpec where
  kind := .issue
  statuses := ["open", "investigating", "resolved", "rejected"]
  targets := ["investigating", "resolved", "rejected"]
  initial := "open"
  arcs := [
    ("open", "investigating"), ("open", "resolved"), ("open", "rejected"),
    ("investigating", "resolved"), ("investigating", "rejected")]
  noteFlag := .unsupported
  surface := .frontmatter
  indexSync := some none

/-- Lesson: cli/lesson/change-status matrix (11 rows). `Recorded` is a target per
REQ target-status-flag although the flags table omits it (F-16). -/
def lessonSpec : KindSpec where
  kind := .lesson
  statuses := ["Recorded", "Stated", "Enforced", "Withdrawn", "Superseded"]
  targets := ["Stated", "Enforced", "Withdrawn", "Superseded", "Recorded"]
  initial := "Recorded"
  arcs := [
    ("Recorded", "Stated"), ("Recorded", "Enforced"), ("Stated", "Enforced"),
    ("Recorded", "Withdrawn"), ("Stated", "Withdrawn"), ("Enforced", "Withdrawn"),
    ("Recorded", "Superseded"), ("Stated", "Superseded"), ("Enforced", "Superseded"),
    ("Stated", "Recorded"), ("Enforced", "Recorded")]
  noteFlag := .resolution
  noteRequiredTargets := ["Withdrawn", "Superseded", "Recorded"]
  successorFlag := true
  successorTargets := ["Superseded"]
  surface := .body
  indexSync := some (some "spec/lessons/README.md")

def specOf : Kind → KindSpec
  | .idea => ideaSpec | .feature => featureSpec | .plan => planSpec
  | .decision => decisionSpec | .seed => seedSpec | .task => taskSpec
  | .issue => issueSpec | .lesson => lessonSpec

/-! ### Table queries (shared by `transition` and the oracle's `list`) -/

def KindSpec.successorsOf (k : KindSpec) (s : String) : List String :=
  (k.arcs.filter (·.1 == s)).map (·.2)

def KindSpec.predecessorsOf (k : KindSpec) (s : String) : List String :=
  (k.arcs.filter (·.2 == s)).map (·.1)

/-- Statuses with no legal successor (lifecycle-transitions#req:transitions-query-verb). -/
def KindSpec.terminal (k : KindSpec) : List String :=
  k.statuses.filter (k.successorsOf · |>.isEmpty)

/-- Statuses with no legal predecessor: set only by `new` (or never, for a legacy value). -/
def KindSpec.initialOnly (k : KindSpec) : List String :=
  k.statuses.filter (k.predecessorsOf · |>.isEmpty)

/-- The effects every allowed `src → dst` arc performs, before the request-specific
note, successor and field effects. -/
def KindSpec.baseEffects (k : KindSpec) (src dst : String) : List Effect :=
  [Effect.statusRewrite k.surface src dst] ++
  ((k.relocations.find? (·.1 == dst)).map (fun r => Effect.relocate r.2)).toList ++
  k.addFrontmatter.map (fun kv => Effect.setFrontmatter kv.1 kv.2)

def KindSpec.indexEffect (k : KindSpec) : List Effect :=
  match k.indexSync with
  | none => []
  | some i => [Effect.indexSync i]

end SpecscoreLifecycle
