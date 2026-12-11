import Wallet.Model

/-! Unacceptable: a `formalizes` link on a model definition. The source of a
`formalizes` link is a proposition; a definition is reached only through the
propositions about it, and covered by their approval. `specscore-lean-check`
reports `declaration-is-not-a-proposition` (and, as for any linked declaration
that is not a theorem, `declaration-is-not-a-theorem`). -/

namespace Failing.NotAProposition
open Wallet.Credits

/-- Spendable units, linked as if it stated the requirement.

-- FORMALIZES https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:exact-deduction
-/
def spendableUnits (c : Credits) : Nat := c.spendable

end Failing.NotAProposition
