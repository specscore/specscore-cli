import SpecscoreLifecycle.Types

/-!
# SpecsCore lifecycle model: derived statuses

Two statuses are computed rather than authored:

* a feature-request Idea's forward band, from the statuses of the Features that
  list it in `**Source Ideas:**` (idea#req:specifying-derivation,
  specified-derivation, implementing-derivation, implemented-derivation,
  sync-lint-strict);
* a Plan's execution band, from its task statuses (plan#req:status-rollup,
  unify-task-status-vocabulary#req:rollup-unaffected-and-canonical).

Where the specs leave a combination undefined the result is `undetermined`
rather than an invented rule (Findings F-10, F-13).
-/

namespace SpecscoreLifecycle

inductive Derivation where
  /-- the derivation yields this status -/
  | status (s : String)
  /-- the rules match no case for these inputs (a spec gap, not a model choice) -/
  | undetermined
  /-- the derivation does not apply (change-request Idea; Plan in a human-owned status) -/
  | notApplicable
  deriving DecidableEq, Repr, Inhabited, BEq

/-- Derived status of a feature-request Idea from the statuses of the Features
in this tree that reference it.

* none referencing it: `Approved` ("Recomputation is symmetric ... `Status` drops
  back to `Approved`", idea#req:sync-lint-strict);
* any at `Implementing`: `Implementing` (REQ implementing-derivation, "at least one");
* every one in {`Draft`, `In Review`}: `Specifying`;
* every one at `Approved`: `Specified`;
* every one at `Stable`: `Implemented`;
* otherwise (e.g. {`Draft`, `Approved`}, or any `Amending`, `Rejected`,
  `Deprecated`): `undetermined` (F-10).

Change-request Ideas are author-managed (REQ change-request-status-author-managed). -/
def deriveIdea (t : IdeaType) (featureStatuses : List String) : Derivation :=
  match t with
  | .changeRequest => .notApplicable
  | .featureRequest =>
    if featureStatuses.isEmpty then .status "Approved"
    else if featureStatuses.any (· == "Implementing") then .status "Implementing"
    else if featureStatuses.all (fun s => s == "Draft" || s == "In Review") then .status "Specifying"
    else if featureStatuses.all (· == "Approved") then .status "Specified"
    else if featureStatuses.all (· == "Stable") then .status "Implemented"
    else .undetermined

/-- Plan statuses from which `lint --fix` derives the execution band: `Approved`
onward (plan#req:status-rollup, REQ execution-status-derived). Prep (`Draft`,
`In Review`) and dispositions are human-owned and never overwritten (F-12). -/
def rollupEligible : List String :=
  ["Approved", "Executing", "Blocked", "Implemented", "Failed"]

/-- Execution-band rollup of a Plan from its task statuses, precedence
`Failed` > `Executing` > `Blocked` > `Implemented` (plan#status-rollup):

* any `failed` or `aborted` task: `Failed` (the "cannot complete" qualifier is not
  observable from statuses, F-13; the scenario status-rollup.md reads
  "a failed/aborted task");
* any `in_progress`: `Executing`;
* any `blocked`: `Blocked` (none in progress, none failed by precedence);
* at least one task and every task `complete`: `Implemented`;
* otherwise (no tasks, or only `planning`/`queued`/`complete` mixes): `undetermined` (F-13). -/
def derivePlan (current : String) (taskStatuses : List String) : Derivation :=
  if !rollupEligible.contains current then .notApplicable
  else if taskStatuses.any (fun s => s == "failed" || s == "aborted") then .status "Failed"
  else if taskStatuses.any (· == "in_progress") then .status "Executing"
  else if taskStatuses.any (· == "blocked") then .status "Blocked"
  else if !taskStatuses.isEmpty && taskStatuses.all (· == "complete") then .status "Implemented"
  else .undetermined

end SpecscoreLifecycle
