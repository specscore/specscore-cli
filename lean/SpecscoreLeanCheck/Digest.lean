import Lean
import SpecscoreLeanCheck.Sha256

/-!
# Structural digests of statements and model definitions

The approval record pins each linked statement and the model definitions behind
it. Lean's own `Expr.hash` is a 32-bit structural hash, cheap to collide on
purpose, so the record uses SHA-256 over a full structural encoding instead:

* every node of a term is encoded with a tag, its fields (names, levels,
  literals, binder names and binder kinds), and the SHA-256 digests of its
  children: a Merkle digest, computed once per distinct subterm, so shared
  subterms cost nothing extra;
* every field is tagged or length-prefixed, so the encoding is injective;
* metadata nodes (`mdata`) are skipped: the kernel ignores them;
* a definition is encoded with its kind, name, universe parameters, type, value
  and safety; an inductive type with its parameters, indices and constructors;
  a theorem without its proof (proofs are irrelevant to what a model computes).

The scheme is named in the approval record (`digestScheme`); a record written
with another scheme is not read.
-/

open Lean

namespace SpecscoreLeanCheck.Digest

def digestScheme : String := "sha256-structural-1"

private def u8 (b : ByteArray) (x : UInt8) : ByteArray := b.push x

private def u64 (b : ByteArray) (n : Nat) : ByteArray := Id.run do
  let mut b := b
  for i in [0:8] do
    b := b.push (n >>> (8 * (7 - i))).toUInt8
  return b

private def bytes (b : ByteArray) (s : ByteArray) : ByteArray := u64 b s.size ++ s

private def str (b : ByteArray) (s : String) : ByteArray := bytes b s.toUTF8

private def nat (b : ByteArray) (n : Nat) : ByteArray := str b (toString n)

private def bool (b : ByteArray) (x : Bool) : ByteArray := u8 b (if x then 1 else 0)

private def nameParts : Name → List (Sum String Nat) → List (Sum String Nat)
  | .anonymous, acc => acc
  | .str p s, acc => nameParts p (.inl s :: acc)
  | .num p n, acc => nameParts p (.inr n :: acc)

/-- A name: its number of components, then each one tagged. -/
private def name (b : ByteArray) (n : Name) : ByteArray :=
  let parts := nameParts n []
  parts.foldl (init := u64 b parts.length) fun b p =>
    match p with
    | .inl s => str (u8 b 1) s
    | .inr k => nat (u8 b 2) k

private def names (b : ByteArray) (ns : List Name) : ByteArray :=
  ns.foldl name (u64 b ns.length)

private def level (b : ByteArray) : Level → ByteArray
  | .zero => u8 b 0
  | .succ l => level (u8 b 1) l
  | .max l₁ l₂ => level (level (u8 b 2) l₁) l₂
  | .imax l₁ l₂ => level (level (u8 b 3) l₁) l₂
  | .param n => name (u8 b 4) n
  | .mvar m => name (u8 b 5) m.name

private def binderInfo (b : ByteArray) : BinderInfo → ByteArray
  | .default => u8 b 0
  | .implicit => u8 b 1
  | .strictImplicit => u8 b 2
  | .instImplicit => u8 b 3

/-- A cache key compared with `Expr.equal`, which, unlike `Expr`'s `BEq`
(alpha equivalence), counts binder names and binder kinds: two keys equal by
it always have the same encoding below, so the cache never hands one term
another's digest. (`letE`'s `nonDep` flag, an elaboration hint the kernel
ignores and `Expr.equal` may not compare, is left out of the encoding.) -/
structure Key where
  e : Expr

instance : BEq Key := ⟨fun a b => a.e.equal b.e⟩
instance : Hashable Key := ⟨fun k => k.e.hash⟩

abbrev M := StateM (Std.HashMap Key ByteArray)

/-- The Merkle digest of a term (32 bytes). -/
partial def expr (e : Expr) : M ByteArray := do
  -- Metadata is not part of the term.
  if let .mdata _ inner := e then return ← expr inner
  if let some d := (← get).get? ⟨e⟩ then return d
  -- Every arm yields the node's encoding (`pure`, never `return`, which would
  -- leave `expr` with the unhashed encoding).
  let enc : ByteArray ← match e with
    | .bvar i => pure (nat (u8 .empty 0) i)
    | .fvar id => pure (name (u8 .empty 1) id.name)
    | .mvar id => pure (name (u8 .empty 2) id.name)
    | .sort l => pure (level (u8 .empty 3) l)
    | .const n ls => pure (ls.foldl level (u64 (name (u8 .empty 4) n) ls.length))
    | .app f a => pure (u8 .empty 5 ++ (← expr f) ++ (← expr a))
    | .lam n t body bi =>
      pure (binderInfo (name (u8 .empty 6) n) bi ++ (← expr t) ++ (← expr body))
    | .forallE n t body bi =>
      pure (binderInfo (name (u8 .empty 7) n) bi ++ (← expr t) ++ (← expr body))
    | .letE n t v body _ =>
      pure (name (u8 .empty 8) n ++ (← expr t) ++ (← expr v) ++ (← expr body))
    | .lit (.natVal n) => pure (nat (u8 .empty 9) n)
    | .lit (.strVal s) => pure (str (u8 .empty 10) s)
    | .mdata _ _ => pure .empty
    | .proj s i inner => pure (nat (name (u8 .empty 11) s) i ++ (← expr inner))
  let d := Sha256.hash enc
  modify (·.insert ⟨e⟩ d)
  return d

private def safety (b : ByteArray) : DefinitionSafety → ByteArray
  | .safe => u8 b 0
  | .unsafe => u8 b 1
  | .partial => u8 b 2

private def quotKind (b : ByteArray) : QuotKind → ByteArray
  | .type => u8 b 0
  | .ctor => u8 b 1
  | .lift => u8 b 2
  | .ind => u8 b 3

/-- The digest of a declaration (32 bytes). -/
def constant (ci : ConstantInfo) : M ByteArray := do
  let head (tag : UInt8) : ByteArray := names (name (u8 .empty tag) ci.name) ci.levelParams
  let ty ← expr ci.type
  let enc : ByteArray ← match ci with
    | .axiomInfo v => pure (bool (head 0 ++ ty) v.isUnsafe)
    | .defnInfo v => pure (safety (head 1 ++ ty ++ (← expr v.value)) v.safety)
    | .thmInfo _ => pure (head 2 ++ ty)
    | .opaqueInfo v => pure (bool (head 3 ++ ty ++ (← expr v.value)) v.isUnsafe)
    | .quotInfo v => pure (quotKind (head 4 ++ ty) v.kind)
    | .inductInfo v =>
      pure <| bool (bool (bool (nat (names (names (nat (nat (head 5 ++ ty) v.numParams)
        v.numIndices) v.all) v.ctors) v.numNested) v.isRec) v.isUnsafe) v.isReflexive
    | .ctorInfo v =>
      pure <| bool (nat (nat (nat (name (head 6 ++ ty) v.induct) v.cidx) v.numParams)
        v.numFields) v.isUnsafe
    | .recInfo v => do
      let mut b := nat (nat (nat (nat (names (head 7 ++ ty) v.all) v.numParams) v.numIndices)
        v.numMotives) v.numMinors
      b := u64 b v.rules.length
      for r in v.rules do
        b := nat (name b r.ctor) r.nfields ++ (← expr r.rhs)
      pure (bool (bool b v.k) v.isUnsafe)
  return Sha256.hash enc

/-- The fingerprint of a statement: its universe parameters and type. -/
def statement (levelParams : List Name) (type : Expr) : String :=
  let (d, _) := (expr type).run {}
  Sha256.hex (Sha256.hash (names .empty levelParams ++ d))

/-- The digest of the definitions behind a statement, in the order given. A name
the environment does not have is recorded as missing. -/
def model (env : Environment) (deps : Array Name) : String := Id.run do
  let mut acc := u64 .empty deps.size
  let mut cache : Std.HashMap Key ByteArray := {}
  for n in deps do
    acc := name acc n
    match env.find? n with
    | some ci =>
      let (d, c) := (constant ci).run cache
      cache := c
      acc := u8 acc 1 ++ d
    | none => acc := u8 acc 0
  return Sha256.hex (Sha256.hash acc)

-- Injectivity spot checks: names that print alike, terms that `Expr.hash`
-- treats alike (binder names), and a distinct literal.
#guard statement [] (.const `a.b []) != statement [] (.const (Name.mkSimple "a.b") [])
#guard statement [] (.lam `x (.sort .zero) (.bvar 0) .default) !=
  statement [] (.lam `y (.sort .zero) (.bvar 0) .default)
#guard statement [] (.lit (.natVal 1)) != statement [] (.lit (.natVal 2))
#guard statement [] (.lit (.natVal 1)) != statement [] (.lit (.strVal "1"))
#guard statement [`u] (.sort (.param `u)) != statement [] (.sort (.param `u))
#guard Sha256.isHexDigest (statement [] (.sort .zero))
-- Within one statement, a subterm equal to an earlier one up to binder names
-- or binder kinds is digested on its own, not taken from the cache.
#guard
  let nat := Expr.const `Nat []
  let p (n : Name) (bi : BinderInfo) := Expr.forallE n nat (.app (.const `P []) (.bvar 0)) bi
  let imp (a b : Expr) := Expr.forallE `h a b .default
  statement [] (imp (p `x .default) (p `x .default)) != statement [] (imp (p `x .default) (p `y .default)) &&
  statement [] (imp (p `x .default) (p `x .default)) != statement [] (imp (p `x .default) (p `x .implicit))
-- Every node digest is a hash, including applications and binders.
#guard ((expr (.app (.const `f []) (.const `a []))).run' {} |>.run).size == 32
#guard ((expr (.lam `x (.sort .zero) (.bvar 0) .default)).run' {} |>.run).size == 32
#guard ((expr (.mdata {} (.const `a []))).run' {} |>.run) == ((expr (.const `a [])).run' {} |>.run)

end SpecscoreLeanCheck.Digest
