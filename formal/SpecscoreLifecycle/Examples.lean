import SpecscoreLifecycle.Transition

/-!
# Executable acceptance-criteria checks

Each `#guard` evaluates the model on one concrete case when this file compiles;
a failing guard fails `lake build`. Every check names its AC as
`-- <source>#ac:<id>`; `PILOT.md` (Scope) lists the ACs covered and not covered.
The `-- F-nn` checks pin the side the model takes on a Finding, so a later change
of mind is a visible edit.

Part 1 of the pilot: concrete cases only, no propositions or proofs.
-/

namespace SpecscoreLifecycle.Examples
open SpecscoreLifecycle

/-! ## status-vocabulary (specscore/specscore meta-spec) -/

/-- The five governed kinds and their status-vocabulary rows
(status-vocabulary#req:per-artifact-status-sets). -/
def vocabularyRows : List (Kind × List String) := [
  (.idea, ["Draft", "In Review", "Approved", "Specifying", "Specified", "Implementing",
           "Implemented", "Rejected", "Stale"]),
  (.feature, ["Draft", "In Review", "Approved", "Implementing", "Stable", "Amending",
              "Rejected", "Deprecated"]),
  (.plan, ["Draft", "In Review", "Approved", "Executing", "Blocked", "Implemented", "Failed",
           "Rejected", "Withdrawn", "Superseded", "Deprecated"]),
  (.decision, ["Draft", "In Review", "Approved", "Rejected", "Superseded", "Deprecated"]),
  (.seed, ["Queued", "Implemented", "Rejected", "Stale"])]

def statusesOf (k : Kind) : List String := (specOf k).statuses

def isTitleCase (s : String) : Bool :=
  (s.splitOn " ").all fun w => match w.toList with
    | c :: cs => c.isUpper && cs.all Char.isLower
    | [] => false

-- status-vocabulary#ac:review-role-is-in-review
#guard [Kind.idea, .feature, .plan, .decision].all (fun k => (statusesOf k).contains "In Review")
#guard Kind.all.all (fun k => !(statusesOf k).contains "Under Review")
-- status-vocabulary#ac:plan-keeps-executing
#guard (statusesOf .plan).contains "Executing" && !(statusesOf .plan).contains "Implementing"
#guard (statusesOf .idea).contains "Implementing" && (statusesOf .feature).contains "Implementing"
-- status-vocabulary#ac:feature-stable-and-amending
#guard (statusesOf .feature).contains "Stable" && !(statusesOf .feature).contains "Implemented"
#guard verdict { kind := .feature, src := "Approved", to := "Amending" } == "ok:Amending"
#guard verdict { kind := .feature, src := "Stable", to := "Amending" } == "ok:Amending"
#guard verdict { kind := .feature, src := "Amending", to := "Approved", amendedFrom := "Approved" } == "ok:Approved"
#guard verdict { kind := .feature, src := "Amending", to := "Stable", amendedFrom := "Stable" } == "ok:Stable"
#guard verdict { kind := .feature, src := "Amending", to := "Stable", amendedFrom := "Approved" } == "amending-band-mismatch"
-- status-vocabulary#ac:rejected-is-universal
#guard [Kind.idea, .feature, .plan, .decision, .seed].all (fun k => (statusesOf k).contains "Rejected")
#guard verdict { kind := .idea, src := "In Review", to := "Rejected" } == "ok:Rejected"
#guard verdict { kind := .feature, src := "In Review", to := "Rejected" } == "ok:Rejected"
#guard verdict { kind := .plan, src := "In Review", to := "Rejected" } == "ok:Rejected"
#guard verdict { kind := .decision, src := "In Review", to := "Rejected" } == "ok:Rejected"
#guard verdict { kind := .seed, src := "Queued", to := "Rejected", note := "dup" } == "ok:Rejected"
-- status-vocabulary#ac:parked-split-by-kind
#guard (statusesOf .idea).contains "Stale" && (statusesOf .seed).contains "Stale"
#guard (statusesOf .plan).contains "Withdrawn" && !(statusesOf .plan).contains "Stale"
#guard !(statusesOf .idea).contains "Withdrawn" && !(statusesOf .seed).contains "Withdrawn"
-- status-vocabulary#ac:archived-is-not-a-status
#guard Kind.all.all (fun k => !(statusesOf k).contains "Archived")
#guard verdict { kind := .idea, src := "Rejected", to := "archived" } == "unknown-status"
-- status-vocabulary#ac:governed-values-title-case (Task and Issue are lowercase, out of scope)
#guard [Kind.idea, .feature, .plan, .decision, .seed, .lesson].all (fun k => (statusesOf k).all isTitleCase)
#guard !(statusesOf .task).all isTitleCase && !(statusesOf .issue).all isTitleCase
-- status-vocabulary#ac:seed-has-no-prep-band
#guard (specOf .seed).initialOnly == ["Queued"]
#guard !(statusesOf .seed).contains "In Review" && !(statusesOf .seed).contains "Approved"
-- status-vocabulary#ac:decision-uses-shared-band
#guard statusesOf .decision == ["Draft", "In Review", "Approved", "Rejected", "Superseded", "Deprecated"]
#guard !(statusesOf .decision).contains "Proposed" && !(statusesOf .decision).contains "Accepted"
-- status-vocabulary#ac:superseded-requires-successor
#guard verdict { kind := .plan, src := "Approved", to := "Superseded", note := "r" } == "successor-required"
#guard verdict { kind := .decision, src := "Approved", to := "Superseded" } == "successor-required"
#guard verdict { kind := .decision, src := "Approved", to := "Deprecated", successor := "0009-x" } == "successor-not-allowed"
-- status-vocabulary#ac:artifact-specs-conform: every governed kind conforms except
-- Feature's legacy `Planned` (F-05)
#guard vocabularyRows.all fun (k, row) =>
  (statusesOf k).filter (!row.contains ·) == (if k == .feature then ["Planned"] else [])
#guard vocabularyRows.all fun (k, row) => row.all ((statusesOf k).contains ·)

/-! ## cli/feature/change-status -/

-- cli/feature/change-status#ac:draft-to-under-review-happy-path
#guard verdict { kind := .feature, src := "Draft", to := "in review" } == "ok:In Review"
#guard (transition { kind := .feature, src := "Draft", to := "in review" }).effects ==
  [.statusRewrite .body "Draft" "In Review", .indexSync (some "spec/features/README.md")]
-- cli/feature/change-status#ac:draft-direct-to-approved-happy-path
#guard verdict { kind := .feature, src := "Draft", to := "approved" } == "ok:Approved"
-- cli/feature/change-status#ac:under-review-to-approved-happy-path
#guard verdict { kind := .feature, src := "In Review", to := "approved" } == "ok:Approved"
-- cli/feature/change-status#ac:implementing-to-stable-happy-path
#guard verdict { kind := .feature, src := "Implementing", to := "stable" } == "ok:Stable"
-- cli/feature/change-status#ac:stable-to-deprecated-happy-path
#guard verdict { kind := .feature, src := "Stable", to := "deprecated" } == "ok:Deprecated"
-- cli/feature/change-status#ac:draft-to-deprecated-happy-path
#guard verdict { kind := .feature, src := "Draft", to := "deprecated" } == "ok:Deprecated"
-- cli/feature/change-status#ac:implementing-to-deprecated-happy-path
#guard verdict { kind := .feature, src := "Implementing", to := "deprecated" } == "ok:Deprecated"
-- cli/feature/change-status#ac:approved-to-amending-happy-path
#guard verdict { kind := .feature, src := "Approved", to := "amending" } == "ok:Amending"
-- cli/feature/change-status#ac:amending-to-approved-happy-path
#guard verdict { kind := .feature, src := "Amending", to := "approved" } == "ok:Approved"
-- cli/feature/change-status#ac:approved-to-rejected-happy-path
#guard verdict { kind := .feature, src := "Approved", to := "rejected" } == "ok:Rejected"
-- cli/feature/change-status#ac:approved-to-deprecated-happy-path
#guard verdict { kind := .feature, src := "Approved", to := "deprecated" } == "ok:Deprecated"
-- cli/feature/change-status#ac:planned-legacy-status-can-advance
#guard verdict { kind := .feature, src := "Planned", to := "in review" } == "ok:In Review"
#guard verdict { kind := .feature, src := "Planned", to := "approved" } == "ok:Approved"
#guard verdict { kind := .feature, src := "Planned", to := "deprecated" } == "ok:Deprecated"
#guard verdict { kind := .feature, src := "Draft", to := "planned" } == "invalid-transition"
-- cli/feature/change-status#ac:case-insensitive-to-flag
#guard ["STABLE", "Stable", "stable"].all fun t =>
  verdict { kind := .feature, src := "Implementing", to := t } == "ok:Stable"
-- cli/feature/change-status#ac:illegal-transition-rejected
#guard ["implementing", "stable"].all fun t =>
  verdict { kind := .feature, src := "Draft", to := t } == "invalid-transition"
#guard verdict { kind := .feature, src := "Approved", to := "stable" } == "invalid-transition"
#guard verdict { kind := .feature, src := "Stable", to := "approved" } == "invalid-transition"
#guard (transition { kind := .feature, src := "Draft", to := "implementing" }).exitCode == 4
-- F-06: the AC names `In Review`, `Approved` as the legal targets from Draft; the
-- matrix (modelled) also has `Draft → Deprecated`.
#guard (transition { kind := .feature, src := "Draft", to := "implementing" }).legalTargets ==
  ["In Review", "Approved", "Deprecated"]
-- cli/feature/change-status#ac:reverse-transition-rejected
#guard verdict { kind := .feature, src := "Stable", to := "implementing" } == "invalid-transition"
-- cli/feature/change-status#ac:already-at-target-rejected
#guard verdict { kind := .feature, src := "Approved", to := "approved" } == "invalid-transition"
-- cli/feature/change-status#ac:unrecognized-to-value-rejected
#guard verdict { kind := .feature, src := "Draft", to := "banana" } == "unknown-status"
#guard verdict { kind := .feature, src := "Draft", to := "archived" } == "unknown-status"
#guard (transition { kind := .feature, src := "Draft", to := "banana" }).exitCode == 2
-- F-03 (shape): the Feature verb has no --note flag
#guard verdict { kind := .feature, src := "Stable", to := "deprecated", note := "x" } == "flag-not-supported"

/-! ## cli/idea/change-status and the idea meta-spec -/

-- cli/idea/change-status#ac:draft-to-approved-happy-path
#guard verdict { kind := .idea, src := "Draft", to := "approved" } == "ok:Approved"
#guard (transition { kind := .idea, src := "Draft", to := "approved" }).effects ==
  [.statusRewrite .body "Draft" "Approved", .indexSync (some "spec/ideas/README.md")]
-- cli/idea/change-status#ac:draft-to-rejected-happy-path
#guard verdict { kind := .idea, src := "Draft", to := "rejected" } == "ok:Rejected"
-- cli/idea/change-status#ac:terminal-status-written-in-place (no relocation effect)
#guard (transition { kind := .idea, src := "In Review", to := "rejected" }).effects.all fun
  | .relocate _ => false | _ => true
-- cli/idea/change-status#ac:approved-to-rejected-happy-path
#guard verdict { kind := .idea, src := "Approved", to := "rejected" } == "ok:Rejected"
-- cli/idea/change-status#ac:specifying-to-rejected-happy-path
#guard verdict { kind := .idea, src := "Specifying", to := "rejected" } == "ok:Rejected"
-- cli/idea/change-status#ac:specified-to-rejected-happy-path
#guard verdict { kind := .idea, src := "Specified", to := "rejected" } == "ok:Rejected"
-- cli/idea/change-status#ac:implementing-to-rejected-happy-path
#guard verdict { kind := .idea, src := "Implementing", to := "rejected" } == "ok:Rejected"
-- cli/idea/change-status#ac:implementing-to-stale-happy-path
#guard verdict { kind := .idea, src := "Implementing", to := "stale" } == "ok:Stale"
-- cli/idea/change-status#ac:case-insensitive-to-flag
#guard ["APPROVED", "Approved", "approved"].all fun t =>
  verdict { kind := .idea, src := "Draft", to := t } == "ok:Approved"
-- cli/idea/change-status#ac:illegal-target-rejected
#guard verdict { kind := .idea, src := "Draft", to := "implementing" } == "invalid-transition"
#guard (transition { kind := .idea, src := "Draft", to := "implementing" }).legalTargets ==
  ["In Review", "Approved", "Rejected", "Stale"]
-- cli/idea/change-status#ac:already-approved-rejected
#guard verdict { kind := .idea, src := "Approved", to := "approved" } == "invalid-transition"
-- cli/idea/change-status#ac:unrecognized-to-value-rejected
#guard verdict { kind := .idea, src := "Draft", to := "banana" } == "unknown-status"
-- cli/idea/change-status#ac:proposal-happy-path
#guard verdict { kind := .idea, src := "Draft", to := "approved", ideaType := .changeRequest } == "ok:Approved"
-- cli/idea/change-status#ac:derived-band-without-promotion-refused
#guard verdict { kind := .idea, src := "Approved", to := "Specifying" } == "derived-band-unpromoted"
#guard (transition { kind := .idea, src := "Approved", to := "Specifying" }).exitCode == 4
#guard verdict { kind := .idea, src := "Approved", to := "Specifying", promotesTo := .crossRepo } == "ok:Specifying"
-- cli/idea/change-status#ac:index-sync-revert-fails-loudly
#guard verdict { kind := .idea, src := "Specified", to := "Implementing", promotesTo := .local,
                 featureStatuses := ["Approved"] } == "status-not-persisted"
#guard (transition { kind := .idea, src := "Specified", to := "Implementing", promotesTo := .local,
                     featureStatuses := ["Approved"] }).exitCode == 10
#guard verdict { kind := .idea, src := "Specified", to := "Implementing", promotesTo := .local,
                 featureStatuses := ["Implementing", "Approved"] } == "ok:Implementing"
-- idea#ac:change-request-lifecycle: author-managed, no Feature reference needed
#guard verdict { kind := .idea, src := "Approved", to := "Specifying", ideaType := .changeRequest } == "ok:Specifying"
#guard verdict { kind := .idea, src := "Implementing", to := "Implemented", ideaType := .changeRequest } == "ok:Implemented"
-- idea#ac:promotion-lifecycle (derivation from the referencing Feature's status)
#guard deriveIdea .featureRequest ["Draft"] == .status "Specifying"
#guard deriveIdea .featureRequest ["In Review"] == .status "Specifying"
#guard deriveIdea .featureRequest ["Approved"] == .status "Specified"
#guard deriveIdea .featureRequest ["Implementing"] == .status "Implementing"
#guard deriveIdea .featureRequest ["Stable"] == .status "Implemented"
#guard deriveIdea .changeRequest ["Stable"] == .notApplicable
-- idea#ac:sync-strictness (recomputation is symmetric: no referencing Feature → Approved)
#guard deriveIdea .featureRequest [] == .status "Approved"
-- idea#ac:archival: archival is not a status
#guard verdict { kind := .idea, src := "Stale", to := "Archived" } == "unknown-status"
-- idea#ac:idea-header (status-values): a value outside the set is refused
#guard verdict { kind := .idea, src := "Draft", to := "Under Review" } == "unknown-status"
-- F-10: mixed or unmapped Feature statuses have no derivation rule
#guard deriveIdea .featureRequest ["Draft", "Approved"] == .undetermined
#guard deriveIdea .featureRequest ["Approved", "Stable"] == .undetermined
#guard deriveIdea .featureRequest ["Amending"] == .undetermined
#guard deriveIdea .featureRequest ["Deprecated"] == .undetermined
-- F-03: the idea meta-spec says `→ Rejected` MUST carry a reason; the idea verb has no --note
#guard verdict { kind := .idea, src := "Draft", to := "rejected", note := "no longer needed" } == "flag-not-supported"
-- F-21: `Draft` is a recognized Idea status, so `--to=draft` is an illegal pair (4), not unknown (2)
#guard verdict { kind := .idea, src := "In Review", to := "draft" } == "invalid-transition"

/-! ## cli/sidekick/change-status -/

-- cli/sidekick/change-status#ac:implemented-relocates-and-tags
#guard (transition { kind := .seed, src := "queued", to := "implemented" }) ==
  .ok { src := "Queued", dst := "Implemented",
        effects := [.statusRewrite .frontmatter "Queued" "Implemented",
                    .relocate "spec/ideas/archived/", .setFrontmatter "type" "sidekick-seed",
                    .indexSync none] }
-- cli/sidekick/change-status#ac:unrecognized-target-rejected
#guard verdict { kind := .seed, src := "queued", to := "stable" } == "unknown-status"
-- cli/sidekick/change-status#ac:rejected-requires-note
#guard verdict { kind := .seed, src := "queued", to := "rejected" } == "note-required"
#guard verdict { kind := .seed, src := "queued", to := "rejected", note := "  " } == "note-required"
#guard (transition { kind := .seed, src := "queued", to := "rejected" }).exitCode == 2
-- cli/sidekick/change-status#ac:rejected-with-note-writes-resolution
#guard (transition { kind := .seed, src := "queued", to := "rejected",
                     note := "Superseded by the consolidated close skill" }).hasEffect
  (.resolutionNote "Superseded by the consolidated close skill")
#guard (transition { kind := .seed, src := "queued", to := "rejected", note := "r" }).hasEffect
  (.relocate "spec/ideas/archived/")
-- cli/sidekick/change-status#ac:note-optional-on-implemented
#guard (transition { kind := .seed, src := "queued", to := "implemented",
                     note := "Shipped in skills/implement step 4b" }).hasEffect
  (.resolutionNote "Shipped in skills/implement step 4b")
#guard (transition { kind := .seed, src := "queued", to := "implemented" }).effects.all fun
  | .resolutionNote _ => false | _ => true
-- cli/sidekick/change-status#ac:non-queued-source-rejected
#guard verdict { kind := .seed, src := "promoted", to := "implemented" } == "invalid-transition"
#guard (transition { kind := .seed, src := "promoted", to := "implemented" }).exitCode == 4
-- F-14: the seed source status is read case-insensitively (`queued` on disk)
#guard verdict { kind := .seed, src := "QUEUED", to := "stale" } == "ok:Stale"
-- F-18: other kinds read the on-disk status exactly
#guard verdict { kind := .plan, src := "draft", to := "In Review" } == "invalid-transition"

/-! ## cli/plan/change-status and the plan meta-spec -/

-- cli/plan/change-status#ac:draft-to-in-review-happy-path
#guard verdict { kind := .plan, src := "Draft", to := "in review" } == "ok:In Review"
-- cli/plan/change-status#ac:in-review-back-to-draft
#guard verdict { kind := .plan, src := "In Review", to := "draft" } == "ok:Draft"
-- cli/plan/change-status#ac:in-review-to-approved-happy-path
#guard verdict { kind := .plan, src := "In Review", to := "approved" } == "ok:Approved"
-- cli/plan/change-status#ac:draft-to-approved-direct-happy-path
-- (F-04: the meta scenario status-transition-rules.md says this arc is rejected)
#guard verdict { kind := .plan, src := "Draft", to := "approved" } == "ok:Approved"
-- cli/plan/change-status#ac:execution-band-rejected
#guard ["executing", "blocked", "implemented", "failed"].all fun t =>
  verdict { kind := .plan, src := "Approved", to := t } == "not-settable"
#guard (transition { kind := .plan, src := "Approved", to := "executing" }).exitCode == 2
-- cli/plan/change-status#ac:withdrawn-requires-reason
#guard verdict { kind := .plan, src := "Approved", to := "withdrawn" } == "note-required"
-- cli/plan/change-status#ac:withdrawn-with-reason-writes-resolution
#guard (transition { kind := .plan, src := "Approved", to := "withdrawn",
                     note := "abandoned after the v2 pivot" }) ==
  .ok { src := "Approved", dst := "Withdrawn",
        effects := [.statusRewrite .body "Approved" "Withdrawn",
                    .resolutionNote "abandoned after the v2 pivot",
                    .indexSync (some "spec/plans/README.md")] }
-- cli/plan/change-status#ac:superseded-requires-reason-and-successor
#guard verdict { kind := .plan, src := "Approved", to := "superseded" } == "note-required"
#guard verdict { kind := .plan, src := "Approved", to := "superseded", note := "r" } == "successor-required"
#guard verdict { kind := .plan, src := "Approved", to := "superseded", note := "r",
                 successor := "nope", successorExists := false } == "successor-unresolved"
-- cli/plan/change-status#ac:superseded-writes-successor-reference
#guard (transition { kind := .plan, src := "Approved", to := "superseded",
                     note := "replaced by auth-v2", successor := "auth-v2" }).effects ==
  [.statusRewrite .body "Approved" "Superseded", .supersededBy "auth-v2",
   .resolutionNote "replaced by auth-v2", .indexSync (some "spec/plans/README.md")]
-- cli/plan/change-status#ac:successor-rejected-on-non-superseded
#guard verdict { kind := .plan, src := "In Review", to := "approved", successor := "auth-v2" } == "successor-not-allowed"
-- cli/plan/change-status#ac:disposition-reachable-from-execution-band
#guard verdict { kind := .plan, src := "Executing", to := "withdrawn", note := "abandoned mid-flight" } == "ok:Withdrawn"
-- cli/plan/change-status#ac:case-insensitive-to-flag
#guard ["APPROVED", "Approved", "approved"].all fun t =>
  verdict { kind := .plan, src := "In Review", to := t } == "ok:Approved"
-- cli/plan/change-status#ac:illegal-transition-rejected
#guard verdict { kind := .plan, src := "Approved", to := "draft" } == "invalid-transition"
#guard (transition { kind := .plan, src := "Approved", to := "draft" }).legalTargets ==
  ["Withdrawn", "Superseded", "Deprecated"]
-- cli/plan/change-status#ac:already-at-target-rejected
#guard verdict { kind := .plan, src := "Approved", to := "approved" } == "invalid-transition"
-- cli/plan/change-status#ac:unrecognized-to-value-rejected
#guard verdict { kind := .plan, src := "Approved", to := "banana" } == "unknown-status"
-- plan#ac:status-lifecycle: no resurrection from a disposition (scenario status-transition-rules)
#guard verdict { kind := .plan, src := "Withdrawn", to := "approved" } == "invalid-transition"
-- plan#ac:plan-structure-constraints (status-rollup) and scenario status-rollup.md
#guard derivePlan "Approved" ["complete", "complete"] == .status "Implemented"
#guard derivePlan "Approved" ["complete", "in_progress"] == .status "Executing"
#guard derivePlan "Approved" ["blocked", "complete"] == .status "Blocked"
#guard derivePlan "Approved" ["failed", "in_progress"] == .status "Failed"
#guard derivePlan "Approved" ["aborted", "in_progress"] == .status "Failed"
#guard derivePlan "Draft" ["complete"] == .notApplicable
-- unify-task-status-vocabulary#ac:rollup-reaches-implemented
#guard derivePlan "Executing" ["complete", "complete", "complete"] == .status "Implemented"
-- F-12: `Approved` is rollup-eligible; dispositions are never overwritten
#guard derivePlan "Withdrawn" ["in_progress"] == .notApplicable
#guard derivePlan "Rejected" ["in_progress"] == .notApplicable
-- F-13: combinations the rollup does not define
#guard derivePlan "Approved" [] == .undetermined
#guard derivePlan "Approved" ["planning", "queued"] == .undetermined
#guard derivePlan "Approved" ["complete", "queued"] == .undetermined
-- F-17: argument checks run before the matrix (an illegal pair without a required note is 2)
#guard verdict { kind := .plan, src := "Draft", to := "withdrawn" } == "note-required"

/-! ## cli/decision (no verb spec; decision meta-spec) -/

-- decision#ac:lifecycle (archived-location, superseded-requires-successor)
#guard (transition { kind := .decision, src := "Approved", to := "Superseded",
                     successor := "0012-new" }).effects ==
  [.statusRewrite .body "Approved" "Superseded", .relocate "spec/decisions/archived/",
   .supersededBy "0012-new", .indexSync (some "spec/decisions/README.md")]
#guard (transition { kind := .decision, src := "In Review", to := "Rejected" }).hasEffect
  (.relocate "spec/decisions/archived/")
#guard (transition { kind := .decision, src := "Draft", to := "In Review" }).effects.all fun
  | .relocate _ => false | _ => true
-- F-19: no `Draft → Approved` fast path for Decision
#guard verdict { kind := .decision, src := "Draft", to := "Approved" } == "invalid-transition"

/-! ## cli/task/change-status and the task meta-spec -/

-- cli/task/change-status#ac:complete-with-provenance
#guard (transition { kind := .task, src := "in_progress", to := "complete", repo := "backstage",
                     commit := "a1b2c3d", branch := "feat/auth" }).effects ==
  [.statusRewrite .body "in_progress" "complete",
   .taskField "Implemented-by" "backstage@a1b2c3d (feat/auth)"]
-- cli/task/change-status#ac:complete-without-provenance-is-valid
-- cli/task/change-status#ac:provenance-not-derived-from-head
#guard (transition { kind := .task, src := "in_progress", to := "complete" }).effects ==
  [.statusRewrite .body "in_progress" "complete"]
-- cli/task/change-status#ac:provenance-flag-without-complete-rejected
#guard verdict { kind := .task, src := "queued", to := "in_progress", commit := "a1b2c3d" } == "provenance-requires-complete"
-- cli/task/change-status#ac:provenance-flag-without-commit-rejected
#guard verdict { kind := .task, src := "in_progress", to := "complete", repo := "backstage" } == "provenance-commit-required"
-- cli/task/change-status#ac:to-flag-validation
#guard verdict { kind := .task, src := "in_progress", to := "shipped" } == "unknown-status"
-- cli/task/change-status#ac:bare-sha-same-repo-assembly
#guard (transition { kind := .task, src := "in_progress", to := "complete", commit := "a1b2c3d" }).hasEffect
  (.taskField "Implemented-by" "a1b2c3d")
-- cli/task/change-status#ac:illegal-transition-rejected
#guard verdict { kind := .task, src := "planning", to := "complete" } == "invalid-transition"
-- cli/task/change-status#ac:note-and-evidence-any-transition
#guard (transition { kind := .task, src := "in_progress", to := "blocked",
                     note := "waiting on Firebase console access" }).effects ==
  [.statusRewrite .body "in_progress" "blocked",
   .taskField "Note" "waiting on Firebase console access"]
-- cli/task/change-status#ac:note-and-evidence-with-provenance-ordering
#guard (transition { kind := .task, src := "in_progress", to := "complete", repo := "sneat-co/chess",
                     commit := "cfabf5e", note := "shipped to production, verified live",
                     evidence := "cfabf5e,https://example.com/live" }).effects ==
  [.statusRewrite .body "in_progress" "complete",
   .taskField "Implemented-by" "sneat-co/chess@cfabf5e",
   .taskField "Note" "shipped to production, verified live",
   .taskField "Evidence" "cfabf5e, https://example.com/live"]
-- cli/task/change-status#ac:note-evidence-blank-writes-nothing
#guard (transition { kind := .task, src := "in_progress", to := "complete", note := "   ",
                     evidence := " , ," }).effects == [.statusRewrite .body "in_progress" "complete"]
-- cli/task/change-status#ac:note-evidence-not-written-on-rejected-transition
#guard verdict { kind := .task, src := "planning", to := "complete", note := "should not land" } == "invalid-transition"
-- task#ac:status-lifecycle and scenario task-status-transitions.md
#guard [("planning", "queued"), ("queued", "in_progress"), ("in_progress", "blocked"),
        ("blocked", "in_progress"), ("in_progress", "complete"), ("in_progress", "failed"),
        ("planning", "aborted"), ("queued", "aborted"), ("in_progress", "aborted"),
        ("blocked", "aborted")].all fun (s, t) =>
  verdict { kind := .task, src := s, to := t } == s!"ok:{t}"
#guard ["planning", "queued", "in_progress", "blocked", "failed", "aborted"].all fun t =>
  verdict { kind := .task, src := "complete", to := t } == "invalid-transition"
#guard ["planning", "queued", "in_progress", "blocked", "complete", "failed"].all fun t =>
  verdict { kind := .task, src := "aborted", to := t } == "invalid-transition"
#guard verdict { kind := .task, src := "planning", to := "in_progress" } == "invalid-transition"
#guard verdict { kind := .task, src := "queued", to := "complete" } == "invalid-transition"
#guard verdict { kind := .task, src := "planning", to := "invalid_status" } == "unknown-status"
-- unify-task-status-vocabulary#ac:enum-is-sole-vocabulary (legacy tokens are not statuses)
#guard ["pending", "done", "in-progress", "shipped"].all fun t =>
  verdict { kind := .task, src := "in_progress", to := t } == "unknown-status"
-- F-01: the verb matrix makes `failed` terminal; the meta-spec allows a retry to `queued`
#guard verdict { kind := .task, src := "failed", to := "queued" } == "invalid-transition"
#guard (specOf .task).terminal == ["complete", "failed", "aborted"]

/-! ## cli/issue/change-status -/

-- cli/issue/change-status#ac:open-to-investigating-happy-path
#guard (transition { kind := .issue, src := "open", to := "investigating", severity := "high" }).effects ==
  [.statusRewrite .frontmatter "open" "investigating", .setFrontmatter "severity" "high",
   .indexSync none]
-- cli/issue/change-status#ac:severity-already-set-no-flag-needed
#guard verdict { kind := .issue, src := "open", to := "investigating", currentSeverity := "medium" } == "ok:investigating"
-- cli/issue/change-status#ac:missing-severity-rejected
#guard verdict { kind := .issue, src := "open", to := "investigating" } == "severity-required"
#guard verdict { kind := .issue, src := "open", to := "investigating", currentSeverity := "unset" } == "severity-required"
-- cli/issue/change-status#ac:rejected-requires-reason
#guard verdict { kind := .issue, src := "open", to := "rejected", currentSeverity := "low" } == "rejection-reason-required"
-- cli/issue/change-status#ac:rejected-happy-path-with-notes
#guard (transition { kind := .issue, src := "investigating", to := "rejected", currentSeverity := "high",
                     reason := "duplicate", notes := "duplicate of bar" }).effects ==
  [.statusRewrite .frontmatter "investigating" "rejected",
   .setFrontmatter "rejection_reason" "duplicate", .setFrontmatter "rejection_notes" "duplicate of bar",
   .indexSync none]
-- cli/issue/change-status#ac:reason-flag-rejected-when-not-rejecting
#guard verdict { kind := .issue, src := "open", to := "investigating", currentSeverity := "low",
                 reason := "wont-fix" } == "rejection-flag-not-allowed"
-- cli/issue/change-status#ac:illegal-transition-rejected
-- (severity is set here: the AC's Given leaves it open, and with it unset the
-- model's check order answers severity-required (2) before the matrix, F-17)
#guard verdict { kind := .issue, src := "resolved", to := "investigating" } == "severity-required"
#guard verdict { kind := .issue, src := "resolved", to := "investigating", currentSeverity := "low" } == "invalid-transition"
#guard (specOf .issue).successorsOf "resolved" == []
-- cli/issue/change-status#ac:unrecognized-to-value-rejected
#guard verdict { kind := .issue, src := "open", to := "banana" } == "unknown-status"
-- `--to=open` is not a recognized target value (REQ target-status-flag)
#guard verdict { kind := .issue, src := "investigating", to := "open", currentSeverity := "low" } == "unknown-status"
-- F-15: severity is required on every target when unset, including from `investigating`
#guard verdict { kind := .issue, src := "investigating", to := "resolved" } == "severity-required"

/-! ## cli/lesson/change-status -/

-- cli/lesson/change-status#ac:recorded-to-stated-happy-path
#guard verdict { kind := .lesson, src := "Recorded", to := "stated" } == "ok:Stated"
-- cli/lesson/change-status#ac:recorded-to-enforced-skip-ahead
#guard verdict { kind := .lesson, src := "Recorded", to := "enforced" } == "ok:Enforced"
-- cli/lesson/change-status#ac:withdrawn-requires-reason
#guard verdict { kind := .lesson, src := "Stated", to := "withdrawn" } == "note-required"
-- cli/lesson/change-status#ac:withdrawn-with-reason-writes-resolution
#guard (transition { kind := .lesson, src := "Stated", to := "withdrawn",
                     note := "turned out to be a one-off" }).hasEffect
  (.resolutionNote "turned out to be a one-off")
-- cli/lesson/change-status#ac:superseded-writes-successor-reference
#guard (transition { kind := .lesson, src := "Enforced", to := "superseded", note := "generalized",
                     successor := "kinder-fake-v2" }).hasEffect (.supersededBy "kinder-fake-v2")
-- cli/lesson/change-status#ac:stated-to-recorded-requires-reason
#guard verdict { kind := .lesson, src := "Stated", to := "recorded" } == "note-required"
-- cli/lesson/change-status#ac:stated-to-recorded-with-reason-demotes
#guard verdict { kind := .lesson, src := "Stated", to := "recorded",
                 note := "Enforcement section named no binding control" } == "ok:Recorded"
-- cli/lesson/change-status#ac:enforced-to-recorded-requires-reason
#guard verdict { kind := .lesson, src := "Enforced", to := "recorded" } == "note-required"
-- cli/lesson/change-status#ac:enforced-to-recorded-with-reason-demotes
#guard (transition { kind := .lesson, src := "Enforced", to := "recorded",
                     note := "claimed control does not bind" }).hasEffect
  (.indexSync (some "spec/lessons/README.md"))
-- cli/lesson/change-status#ac:re-enforce-unchanged-receipt-refused
#guard verdict { kind := .lesson, src := "Recorded", to := "enforced", receiptDisproved := true } == "receipt-disproved"
#guard (transition { kind := .lesson, src := "Recorded", to := "enforced", receiptDisproved := true }).exitCode == 4
-- cli/lesson/change-status#ac:re-enforce-with-fresh-receipt-allowed
#guard verdict { kind := .lesson, src := "Recorded", to := "enforced", receiptDisproved := false } == "ok:Enforced"
-- cli/lesson/change-status#ac:stated-correction-also-requires-fresh-receipt
#guard verdict { kind := .lesson, src := "Recorded", to := "stated", receiptDisproved := true } == "ok:Stated"
#guard verdict { kind := .lesson, src := "Stated", to := "enforced", receiptDisproved := true } == "receipt-disproved"
-- cli/lesson/change-status#ac:illegal-transition-rejected
#guard verdict { kind := .lesson, src := "Enforced", to := "stated" } == "invalid-transition"
-- cli/lesson/change-status#ac:enforced-to-recorded-requires-mechanism-control
#guard verdict { kind := .lesson, src := "Enforced", to := "recorded", note := "claimed control does not bind",
                 controlNamesMechanism := false } == "control-not-mechanism"
-- F-16: `--to=recorded` is a recognized target (REQ), though the flags table omits it
#guard verdict { kind := .lesson, src := "Withdrawn", to := "recorded", note := "reopen" } == "invalid-transition"

/-! ## lifecycle-transitions (shared contract) -/

-- lifecycle-transitions#req:state-machine-strictness: an illegal pair leaves the status
-- unchanged and names the legal targets
#guard (transition { kind := .idea, src := "Stale", to := "approved" }) ==
  .error { reason := .invalidTransition, status := "Stale", legalTargets := [] }
-- lifecycle-transitions#req:reason-required-transitions: blank counts as absent
#guard verdict { kind := .plan, src := "Approved", to := "withdrawn", note := "  \n" } == "note-required"
-- lifecycle-transitions#req:optional-transition-note: a blank optional note writes nothing
#guard (transition { kind := .plan, src := "Approved", to := "deprecated", note := "   " }).effects ==
  [.statusRewrite .body "Approved" "Deprecated", .indexSync (some "spec/plans/README.md")]
#guard (transition { kind := .lesson, src := "Recorded", to := "stated", note := "seen twice" }).hasEffect
  (.resolutionNote "seen twice")
-- lifecycle-transitions#req:success-output-format: from/to are the canonical spellings
#guard (transition { kind := .task, src := "queued", to := "IN_PROGRESS" }) ==
  .ok { src := "queued", dst := "in_progress",
        effects := [.statusRewrite .body "queued" "in_progress"] }

-- lifecycle-transitions#req:not-idempotent: no kind lists a self-loop
#guard Kind.all.all fun k => (specOf k).arcs.all fun (s, t) => s != t
-- lifecycle-transitions#req:transitions-query-verb: initial-only and terminal statuses
#guard (specOf .feature).initialOnly == ["Draft", "Planned"]
#guard (specOf .idea).terminal == ["Implemented", "Rejected", "Stale"]
#guard (specOf .plan).terminal == ["Rejected", "Withdrawn", "Superseded", "Deprecated"]

end SpecscoreLifecycle.Examples
