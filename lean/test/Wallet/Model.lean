/-!
# Two-balance credit wallet: behavioural model (test fixture)

A copy of the behavioural model from the reviewed proof of concept
(`examples/lean-wallet/Wallet/Credits/Model.lean` in `specscore/specscore`),
used to test `specscore-lean-check`. Its requirements are the PoC's
`credit-wallet` Feature, which the `formalizes` links in
`Wallet.Properties` point at.

This file holds **behaviour only**. The propositions that constrain it live in
`Wallet.Properties`, so a change to behaviour and a change to what is required
are separate diffs.
-/

namespace Wallet.Credits

/-- Cents in one whole paid unit. A spend is counted in whole units. -/
def unitCents : Nat := 100

/-- Wallet balances. `Nat` makes a negative balance unrepresentable, which also
means subtraction truncates at zero: see `reserve_never_overdraws`. -/
structure Credits where
  paidCents : Nat
  bonus : Nat
  deriving Repr, DecidableEq

/-- What a successful reservation took, so it can be released exactly. -/
structure Hold where
  paid : Nat
  bonus : Nat
  deriving Repr, DecidableEq

/-- The result of a successful cash-out. -/
structure CashOut where
  paidOutCents : Nat
  forfeitedBonus : Nat
  deriving Repr, DecidableEq

inductive Rejection where
  | insufficient
  | exceedsPaidBalance
  deriving Repr, DecidableEq

/-- Whole paid units. A remainder below `unitCents` is not spendable. -/
def Credits.paidUnits (c : Credits) : Nat := c.paidCents / unitCents

/-- Units a spend may draw on. -/
def Credits.spendable (c : Credits) : Nat := c.paidUnits + c.bonus

/-- Reserve `n` units: whole paid units first, then bonus units.
Zero units, or more units than are spendable, are rejected. -/
def reserve (c : Credits) (n : Nat) : Except Rejection (Credits × Hold) :=
  if n = 0 ∨ n > c.spendable then
    .error .insufficient
  else
    let paid := min n c.paidUnits
    .ok ({ paidCents := c.paidCents - paid * unitCents
           bonus := c.bonus - (n - paid) },
         { paid := paid, bonus := n - paid })

/-- Return what a reservation took (an unplayed reservation is given back). -/
def release (c : Credits) (h : Hold) : Credits :=
  { paidCents := c.paidCents + h.paid * unitCents
    bonus := c.bonus + h.bonus }

/-- The amount a cash-out request asks for: `0` means the whole paid balance. -/
def cashOutAmount (c : Credits) (amountCents : Nat) : Nat :=
  if amountCents = 0 then c.paidCents else amountCents

/-- Cash out paid credits. Any successful cash-out, partial or full, forfeits
the whole bonus balance. -/
def cashOut (c : Credits) (amountCents : Nat) : Except Rejection (Credits × CashOut) :=
  let amount := cashOutAmount c amountCents
  if amount = 0 ∨ amount > c.paidCents then
    .error .exceedsPaidBalance
  else
    .ok ({ paidCents := c.paidCents - amount, bonus := 0 },
         { paidOutCents := amount, forfeitedBonus := c.bonus })

end Wallet.Credits
