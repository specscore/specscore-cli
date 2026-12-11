/-!
# SHA-256

FIPS 180-4 SHA-256, used for the approval record's statement fingerprints and
model digests and for the digests that bind the audit to the compiled modules
`lake check` replayed. Core Lean has no SHA-256; this is the one
implementation both phases of the check use.
-/

namespace SpecscoreLeanCheck.Sha256

private def k : Array UInt32 := #[
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2]

private def h0 : Array UInt32 := #[
  0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19]

@[inline] private def rotr (x : UInt32) (n : UInt32) : UInt32 := (x >>> n) ||| (x <<< (32 - n))

/-- Processes the 64-byte block of `data` that starts at `off`. -/
private def compress (h : Array UInt32) (data : ByteArray) (off : Nat) : Array UInt32 := Id.run do
  let mut w : Array UInt32 := Array.replicate 64 0
  for i in [0:16] do
    let b (j : Nat) : UInt32 := (data.get! (off + 4 * i + j)).toUInt32
    w := w.set! i ((b 0 <<< 24) ||| (b 1 <<< 16) ||| (b 2 <<< 8) ||| b 3)
  for i in [16:64] do
    let x := w[i - 15]!
    let y := w[i - 2]!
    let s0 := rotr x 7 ^^^ rotr x 18 ^^^ (x >>> 3)
    let s1 := rotr y 17 ^^^ rotr y 19 ^^^ (y >>> 10)
    w := w.set! i (w[i - 16]! + s0 + w[i - 7]! + s1)
  let mut a := h[0]!
  let mut b := h[1]!
  let mut c := h[2]!
  let mut d := h[3]!
  let mut e := h[4]!
  let mut f := h[5]!
  let mut g := h[6]!
  let mut hh := h[7]!
  for i in [0:64] do
    let s1 := rotr e 6 ^^^ rotr e 11 ^^^ rotr e 25
    let ch := (e &&& f) ^^^ ((~~~e) &&& g)
    let t1 := hh + s1 + ch + k[i]! + w[i]!
    let s0 := rotr a 2 ^^^ rotr a 13 ^^^ rotr a 22
    let maj := (a &&& b) ^^^ (a &&& c) ^^^ (b &&& c)
    let t2 := s0 + maj
    hh := g
    g := f
    f := e
    e := d + t1
    d := c
    c := b
    b := a
    a := t1 + t2
  return #[h[0]! + a, h[1]! + b, h[2]! + c, h[3]! + d, h[4]! + e, h[5]! + f, h[6]! + g, h[7]! + hh]

/-- The SHA-256 digest of `data`, 32 bytes. -/
def hash (data : ByteArray) : ByteArray := Id.run do
  let n := data.size
  let full := n / 64
  let mut h := h0
  for i in [0:full] do
    h := compress h data (64 * i)
  -- The tail, the 0x80 marker, zero padding and the length in bits, big-endian.
  let mut tail := data.extract (64 * full) n
  tail := tail.push 0x80
  while tail.size % 64 != 56 do
    tail := tail.push 0
  let bits := (n * 8).toUInt64
  for i in [0:8] do
    tail := tail.push ((bits >>> (8 * (7 - i)).toUInt64).toUInt8)
  for i in [0:tail.size / 64] do
    h := compress h tail (64 * i)
  let mut out := ByteArray.emptyWithCapacity 32
  for x in h do
    out := out.push (x >>> 24).toUInt8 |>.push (x >>> 16).toUInt8 |>.push (x >>> 8).toUInt8
      |>.push x.toUInt8
  return out

def hexDigit (n : UInt8) : Char :=
  if n < 10 then Char.ofNat (48 + n.toNat) else Char.ofNat (87 + n.toNat)

/-- Lower-case hexadecimal. -/
def hex (data : ByteArray) : String :=
  data.foldl (init := "") fun s b => (s.push (hexDigit (b >>> 4))).push (hexDigit (b &&& 15))

def hexOf (data : ByteArray) : String := hex (hash data)

/-- Whether `s` looks like a SHA-256 digest in `hex`. -/
def isHexDigest (s : String) : Bool :=
  s.length == 64 && s.all fun c => c.isDigit || ('a' ≤ c && c ≤ 'f')

-- FIPS 180-4 vectors, and lengths around the padding boundaries (55, 56, 63,
-- 64, 65, 119, 120 and 128 bytes, and 1024 bytes of every byte value).
#guard hexOf "".toUTF8 == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
#guard hexOf "abc".toUTF8 == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
#guard hexOf "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq".toUTF8 ==
  "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1"
#guard hexOf (String.ofList (List.replicate 55 'a')).toUTF8 ==
  "9f4390f8d30c2dd92ec9f095b65e2b9ae9b0a925a5258e241c9f1e910f734318"
#guard hexOf (String.ofList (List.replicate 56 'a')).toUTF8 ==
  "b35439a4ac6f0948b6d6f9e3c6af0f5f590ce20f1bde7090ef7970686ec6738a"
#guard hexOf (String.ofList (List.replicate 63 'a')).toUTF8 ==
  "7d3e74a05d7db15bce4ad9ec0658ea98e3f06eeecf16b4c6fff2da457ddc2f34"
#guard hexOf (String.ofList (List.replicate 64 'a')).toUTF8 ==
  "ffe054fe7ae0cb6dc65c3af9b61d5209f439851db43d0ba5997337df154668eb"
#guard hexOf (String.ofList (List.replicate 65 'a')).toUTF8 ==
  "635361c48bb9eab14198e76ea8ab7f1a41685d6ad62aa9146d301d4f17eb0ae0"
#guard hexOf (String.ofList (List.replicate 119 'a')).toUTF8 ==
  "31eba51c313a5c08226adf18d4a359cfdfd8d2e816b13f4af952f7ea6584dcfb"
#guard hexOf (String.ofList (List.replicate 120 'a')).toUTF8 ==
  "2f3d335432c70b580af0e8e1b3674a7c020d683aa5f73aaaedfdc55af904c21c"
#guard hexOf (String.ofList (List.replicate 128 'a')).toUTF8 ==
  "6836cf13bac400e9105071cd6af47084dfacad4e5e302c94bfed24e013afb73e"
#guard hexOf (ByteArray.mk ((List.range 1024).map (fun i => (i % 256).toUInt8)).toArray) ==
  "785b0751fc2c53dc14a4ce3d800e69ef9ce1009eb327ccf458afe09c242c26c9"
#guard isHexDigest "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
#guard !isHexDigest "123"

end SpecscoreLeanCheck.Sha256
