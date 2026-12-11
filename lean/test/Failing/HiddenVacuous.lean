import Wallet.Model

/-! Unacceptable: the vacuous proposition of [Vacuous](Vacuous.lean), with its
hypotheses moved where a check that reads only the leading `∀` binders does not
look. Behind a `let` and behind an `abbrev` they are found, and no witness can
be written: `no-nonvacuity-witness`. Behind an ordinary or irreducible
definition, of the implication or of the whole claim, they cannot be read as
hypotheses:
`nonvacuity-not-checkable`. -/

namespace Failing.HiddenVacuous
open Wallet.Credits

/-- Cash-out forfeits bonus, stated about reservations by mistake, after a `let`.

-- FORMALIZES https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:cash-out-forfeits-bonus
-/
theorem behind_let :
    let n := 0
    ∀ (c c' : Credits) (h : Hold), reserve c n = .ok (c', h) → c'.bonus = 0 := by
  intro n c c' h hr
  simp [n, reserve] at hr

/-- An implication under another name, reducible. -/
abbrev Implies (p q : Prop) : Prop := p → q

/-- The same, through a reducible alias for the implication.

-- FORMALIZES https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:cash-out-forfeits-bonus
-/
theorem behind_abbrev (c c' : Credits) (h : Hold) :
    Implies (reserve c 0 = .ok (c', h)) (c'.bonus = 0) := by
  intro hr
  simp [reserve] at hr

/-- An implication under another name. -/
def Given (p q : Prop) : Prop := p → q

/-- The same, through an ordinary definition of the implication.

-- FORMALIZES https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:cash-out-forfeits-bonus
-/
theorem behind_def (c c' : Credits) (h : Hold) :
    Given (reserve c 0 = .ok (c', h)) (c'.bonus = 0) := by
  intro hr
  simp [reserve] at hr

/-- The whole claim under another name, its data binders first. -/
def Claim : Prop :=
  ∀ (c c' : Credits) (h : Hold), reserve c 0 = .ok (c', h) → c'.bonus = 0

/-- The same, the whole statement behind an ordinary definition.

-- FORMALIZES https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:cash-out-forfeits-bonus
-/
theorem behind_def_claim : Claim := by
  intro c c' h hr
  simp [reserve] at hr

/-- An implication under another name that elaboration may not unfold; the
kernel unfolds it all the same. -/
@[irreducible] def Hidden (p q : Prop) : Prop := p → q

/-- The same, through an irreducible definition of the implication.

-- FORMALIZES https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:cash-out-forfeits-bonus
-/
theorem behind_irreducible (c c' : Credits) (h : Hold) :
    Hidden (reserve c 0 = .ok (c', h)) (c'.bonus = 0) := by
  unfold Hidden
  intro hr
  simp [reserve] at hr

end Failing.HiddenVacuous
