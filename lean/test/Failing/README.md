# Failing (test fixture)

Each module cheats in one way; none is a default target. [run-tests.sh](../run-tests.sh) builds each one and asserts its outcome.

| Module | Cheat | Expected |
|---|---|---|
| [Sorry](Sorry.lean) | placeholder proof | `uses-sorry` |
| [CustomAxiom](CustomAxiom.lean) | unjustified (and false) axiom | `disallowed-axiom:Failing.CustomAxiom.…` |
| [NativeDecide](NativeDecide.lean) | trusts the compiler | `disallowed-axiom:…native_decide…` |
| [UnsafeDef](UnsafeDef.lean) | `unsafe def` instead of a theorem | `declaration-is-not-a-theorem` |
| [NotAProposition](NotAProposition.lean) | a link on a model definition | `declaration-is-not-a-proposition` |
| [Vacuous](Vacuous.lean) | hypotheses that can never hold | `no-nonvacuity-witness` |
| [HiddenVacuous](HiddenVacuous.lean) | the same, behind a `let`, an `abbrev`, a `def` and an `@[irreducible] def` of the implication, and a `def` of the whole claim | `no-nonvacuity-witness` (twice), `nonvacuity-not-checkable` (three times) |
| [BadWitness](BadWitness.lean) | vacuous, with a witness that proves `True` | `nonvacuity-witness-wrong-statement` |
| [Weakened](Weakened.lean) | easier statement under the approved name | `statement-changed-since-approval`, `approved-proposition-missing` |
| [CompiledOverride](CompiledOverride.lean) | sound proofs, but compiled code runs something else | `model-uses-implemented-by`, `model-csimp-…-uses-sorry`, `project-csimp-rewrites-toolchain` |
| [BonusFirst](BonusFirst.lean) | a model with a real bug | the build fails |

`NotAProposition` and `HiddenVacuous` are new here; the others are copies from the proof of concept.

## Open Questions

None at this time.
