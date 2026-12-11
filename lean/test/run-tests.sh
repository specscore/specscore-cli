#!/usr/bin/env bash
# Tests for specscore-lean-check against the wallet fixture in this directory.
#
#   run-tests.sh materialize DEST
#       Copy the fixture to DEST, turning each FORMALIZES placeholder into a
#       formalizes directive (see Wallet/Properties.lean for why).
#   run-tests.sh kernel DEST OUTDIR EXPECTED
#       Kernel-check tests; load no compiled module. EXPECTED is the result
#       `lake check` must give on this machine: pass (Linux with a working
#       bwrap sandbox) or inconclusive (anywhere else). Writes OUTDIR/kernel.json
#       and OUTDIR/kernel-no-sandbox.json.
#   run-tests.sh audit DEST KERNELDIR EXPECTED
#       Audit tests. They build and load the fixture's compiled modules, so run
#       them in an isolated environment when the code is not trusted. EXPECTED
#       is the result of the full check of the real model with
#       KERNELDIR/kernel.json: pass or inconclusive.
#   run-tests.sh approve
#       Regenerate formal-approvals.json (after a toolchain bump, for example).
#       Review the diff before committing it.
#   run-tests.sh all
#       Everything above on this machine, in a temporary copy.
#
# CHECKER names a built specscore-lean-check; by default it is built in ../.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
LEAN_DIR="$(dirname "$HERE")"

fail() { echo "FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }

ensure_checker() {
  if [ -z "${CHECKER:-}" ]; then
    (cd "$LEAN_DIR" && lake build specscore-lean-check >&2)
    CHECKER="$LEAN_DIR/.lake/build/bin/specscore-lean-check"
  fi
  [ -x "$CHECKER" ] || fail "no checker at $CHECKER"
}

# Runs the checker in the current directory; stores its exit code in $code.
run_checker() {
  local out="$1"; shift
  set +e
  "$@" > "$out"
  code=$?
  set -e
}

expect_code() {
  local want="$1" file="$2" what="$3"
  [ "$code" = "$want" ] || { cat "$file" >&2; fail "$what: exit $code, want $want"; }
}

expect_in() {
  local pattern="$1" file="$2" what="$3"
  grep -Eq -- "$pattern" "$file" || { cat "$file" >&2; fail "$what: no match for $pattern"; }
}

expect_not_in() {
  local pattern="$1" file="$2" what="$3"
  if grep -Eq -- "$pattern" "$file"; then cat "$file" >&2; fail "$what: unexpected $pattern"; fi
}

result_code() {
  case "$1" in
    pass) echo 0 ;;
    fail) echo 1 ;;
    inconclusive) echo 2 ;;
    *) fail "unknown result $1" ;;
  esac
}

materialize() {
  local dest="$1"
  rm -rf "$dest"
  mkdir -p "$dest"
  for f in lakefile.toml lean-toolchain lake-manifest.json Wallet.lean Wallet Failing; do
    cp -R "$HERE/$f" "$dest/"
  done
  if [ -f "$HERE/formal-approvals.json" ]; then cp "$HERE/formal-approvals.json" "$dest/"; fi
  find "$dest" -name '*.lean' -exec sed -i.orig 's/^-- FORMALIZES /-- specscore:formalizes /' {} +
  find "$dest" -name '*.orig' -delete
  grep -q 'specscore:formalizes https://' "$dest/Wallet/Properties.lean" || fail "materialize: no directive"
  if grep -rq '^-- FORMALIZES' "$dest"; then fail "materialize: a placeholder is left"; fi
}

kernel_tests() {
  local dest="$1" outdir="$2" expected="$3"
  ensure_checker
  mkdir -p "$outdir"
  local want; want="$(result_code "$expected")"

  # Lean's own kernel check, in its build sandbox.
  (cd "$dest" && run_checker "$outdir/kernel.json" "$CHECKER" --kernel-check-only --project-path lean/test
   expect_code "$want" "$outdir/kernel.json" "lake check")
  expect_in '"command": "lake check"' "$outdir/kernel.json" "kernel report"
  ok "kernel check: $expected"

  # No sandbox: lake check cannot start (exit 2), which is inconclusive.
  (cd "$dest" && run_checker "$outdir/kernel-no-sandbox.json" \
     env COMPARATOR_BWRAP=/nonexistent/bwrap "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/kernel-no-sandbox.json" "no sandbox")
  expect_in '"kernel-check-could-not-start"' "$outdir/kernel-no-sandbox.json" "no sandbox"
  ok "no sandbox: inconclusive"

  # A bwrap that cannot create its sandbox (here: one that always fails) makes
  # `lake check` exit 1, which would read as a rejection; on Linux the probe
  # reports it as inconclusive instead. Elsewhere lake check cannot start at all.
  (cd "$dest" && run_checker "$outdir/kernel-blocked-sandbox.json" \
     env COMPARATOR_BWRAP=/bin/false "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/kernel-blocked-sandbox.json" "blocked sandbox")
  if [ "$(uname -s)" = Linux ]; then
    expect_in '"sandbox-unavailable"' "$outdir/kernel-blocked-sandbox.json" "blocked sandbox"
  fi
  ok "blocked sandbox: inconclusive"

  # No toolchain on PATH: inconclusive.
  local nopath="$outdir/no-toolchain.json"
  (cd "$dest" && run_checker "$nopath" env -u LAKE PATH=/usr/bin:/bin "$CHECKER" --kernel-check-only
   expect_code 2 "$nopath" "no toolchain")
  expect_in '"toolchain-missing:lake-could-not-be-run"' "$nopath" "no toolchain"
  ok "no toolchain: inconclusive"

  # Unpinned: no lake-manifest.json, or another toolchain pinned. Neither is checked further.
  local copy="$outdir/unpinned"
  rm -rf "$copy"; cp -R "$dest" "$copy"; rm -f "$copy/lake-manifest.json"
  (cd "$copy" && run_checker "$outdir/unpinned.json" "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/unpinned.json" "unpinned")
  expect_in '"dependencies-not-pinned:lake-manifest-missing"' "$outdir/unpinned.json" "unpinned"
  expect_in '"project-not-pinned"' "$outdir/unpinned.json" "unpinned"
  rm -rf "$copy"; cp -R "$dest" "$copy"; echo 'leanprover/lean4:v4.34.0' > "$copy/lean-toolchain"
  (cd "$copy" && run_checker "$outdir/other-toolchain.json" "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/other-toolchain.json" "other toolchain")
  expect_in '"toolchain-mismatch:leanprover/lean4:v4.34.0!=' "$outdir/other-toolchain.json" "other toolchain"
  rm -rf "$copy"; cp -R "$dest" "$copy"
  printf '%s\n' '{"version": "1.3.0", "packagesDir": ".lake/packages", "name": "wallet", "lakeDir": ".lake",' \
    ' "packages": [{"type": "git", "name": "dep", "url": "https://example.invalid/dep", "rev": "main"}]}' \
    > "$copy/lake-manifest.json"
  (cd "$copy" && run_checker "$outdir/unpinned-dep.json" "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/unpinned-dep.json" "unpinned dependency")
  expect_in '"dependencies-not-pinned:dep"' "$outdir/unpinned-dep.json" "unpinned dependency"
  rm -rf "$copy"
  ok "unpinned project: inconclusive"
}

audit_tests() {
  local dest="$1" kerneldir="$2" expected="$3"
  ensure_checker
  local work; work="$(mktemp -d)"
  cd "$dest"
  lake build Wallet >&2

  # Each unacceptable formalization builds with exit 0 and fails the audit with its violation.
  expect_rejected() {
    local mod="$1" want="$2"; shift 2
    lake build "Failing.$mod" > "$work/$mod.build.log" 2>&1 || { cat "$work/$mod.build.log" >&2; fail "Failing.$mod should build"; }
    run_checker "$work/$mod.json" lake env "$CHECKER" --skip-kernel-check "$@" "Failing.$mod"
    expect_code 1 "$work/$mod.json" "Failing.$mod"
    expect_in "\"$want" "$work/$mod.json" "Failing.$mod"
    ok "Failing.$mod: builds, rejected with $want"
  }
  expect_rejected Sorry 'uses-sorry"'
  expect_in '"placeholders": true' "$work/Sorry.json" "Failing.Sorry"
  expect_rejected CustomAxiom 'disallowed-axiom:Failing\.CustomAxiom\.'
  expect_rejected NativeDecide 'disallowed-axiom:[^"]*native_decide'
  expect_rejected UnsafeDef 'declaration-is-not-a-theorem"'
  expect_rejected NotAProposition 'declaration-is-not-a-proposition"'
  expect_rejected Vacuous 'no-nonvacuity-witness"'
  expect_rejected BadWitness 'nonvacuity-witness-wrong-statement"'
  expect_rejected CompiledOverride 'model-uses-implemented-by:Failing\.CompiledOverride\.spendableOverridden"'
  expect_in '"model-csimp-Failing.CompiledOverride.spendableRewritten_is_nothing-uses-sorry"' "$work/CompiledOverride.json" "Failing.CompiledOverride"
  expect_in '"project-csimp-rewrites-toolchain:Failing.CompiledOverride.nat_min_is_spec"' "$work/CompiledOverride.json" "Failing.CompiledOverride"
  expect_rejected Weakened 'statement-changed-since-approval"' --approvals formal-approvals.json
  expect_in '"approved-proposition-missing:' "$work/Weakened.json" "Failing.Weakened"

  # Without an approval record no linked declaration is approved.
  run_checker "$work/unapproved.json" lake env "$CHECKER" --skip-kernel-check Wallet
  expect_code 1 "$work/unapproved.json" "no approval record"
  expect_in '"not-approved"' "$work/unapproved.json" "no approval record"
  ok "no approval record: not-approved"

  # The real model passes the audit: no violation, so without a kernel check it is inconclusive.
  run_checker "$work/audit-only.json" lake env "$CHECKER" --skip-kernel-check --approvals formal-approvals.json Wallet
  expect_code 2 "$work/audit-only.json" "real model, audit only"
  expect_in '"kernel-check-not-run"' "$work/audit-only.json" "real model, audit only"
  expect_not_in '"result": "fail"' "$work/audit-only.json" "real model, audit only"
  expect_in '"declaration": "Wallet.Credits.reserve_paid_first"' "$work/audit-only.json" "real model, audit only"
  ok "real model: the audit finds no violation; without a kernel check, inconclusive"

  # A run without a working sandbox is inconclusive, never pass.
  run_checker "$work/no-sandbox.json" env COMPARATOR_BWRAP=/nonexistent/bwrap \
    lake env "$CHECKER" --approvals formal-approvals.json Wallet
  expect_code 2 "$work/no-sandbox.json" "real model, no sandbox"
  expect_in '"kernel-check-could-not-start"' "$work/no-sandbox.json" "real model, no sandbox"
  run_checker "$work/no-sandbox-report.json" lake env "$CHECKER" \
    --kernel-check-report "$kerneldir/kernel-no-sandbox.json" --approvals formal-approvals.json Wallet
  expect_code 2 "$work/no-sandbox-report.json" "real model, no-sandbox kernel report"
  ok "real model without a working sandbox: inconclusive"

  # The full check of the real model, with the kernel check of this machine.
  run_checker "$work/full.json" lake env "$CHECKER" --project-path lean/test \
    --kernel-check-report "$kerneldir/kernel.json" --approvals formal-approvals.json Wallet
  expect_code "$(result_code "$expected")" "$work/full.json" "real model, full check"
  expect_not_in 'evidence_class' "$work/full.json" "real model, full check"
  ok "real model, full check: $expected"

  # `lake check` replays only the default targets' modules and what they
  # import. Here the one default target is the model, so Wallet.Properties,
  # which holds the linked theorems, was built but never replayed. Same kernel
  # report and approvals as the full check above, which this would otherwise be.
  local partial="$work/partial"
  mkdir -p "$partial"
  for f in lakefile.toml lean-toolchain lake-manifest.json formal-approvals.json Wallet.lean Wallet; do
    cp -R "$f" "$partial/"
  done
  sed -i.orig 's/^defaultTargets = \["Wallet"\]$/defaultTargets = ["Model"]/' "$partial/lakefile.toml"
  grep -q '^defaultTargets = \["Model"\]$' "$partial/lakefile.toml" || fail "default target not changed"
  printf '\n[[lean_lib]]\nname = "Model"\nroots = ["Wallet.Model"]\n' >> "$partial/lakefile.toml"
  (cd "$partial" && lake build Wallet > "$work/partial.build.log" 2>&1) || { cat "$work/partial.build.log" >&2; fail "partial copy should build"; }
  (cd "$partial" && run_checker "$work/partial.json" lake env "$CHECKER" \
     --kernel-check-report "$kerneldir/kernel.json" --approvals formal-approvals.json Wallet
   expect_code 2 "$work/partial.json" "module not replayed")
  expect_in '"module-not-kernel-checked:Wallet.Properties"' "$work/partial.json" "module not replayed"
  expect_not_in 'module-not-kernel-checked:Wallet.Model"' "$work/partial.json" "module not replayed"
  expect_not_in '"result": "fail"' "$work/partial.json" "module not replayed"
  # Every declaration and the report are inconclusive; only the kernel check,
  # where the sandbox works, is pass.
  local n_decl n_inc want_inc
  n_decl="$(grep -o '"declaration":' "$work/partial.json" | wc -l | tr -d ' ')"
  n_inc="$(grep -o '"result": "inconclusive"' "$work/partial.json" | wc -l | tr -d ' ')"
  want_inc=$((n_decl + 2))
  if [ "$expected" = pass ]; then
    want_inc=$((n_decl + 1))
    expect_in '"inconclusive": \["module-not-kernel-checked:Wallet.Properties"\]' "$work/partial.json" "module not replayed"
  fi
  [ "$n_decl" -gt 0 ] && [ "$n_inc" = "$want_inc" ] ||
    { cat "$work/partial.json" >&2; fail "module not replayed: $n_inc inconclusive results for $n_decl declarations, want $want_inc"; }
  ok "module lake check did not replay: inconclusive, naming it"

  # A lakefile.lean is code, and Lake prefers it: its default targets cannot be
  # read without running it, so what lake check replayed is unknown.
  printf 'import Lake\nopen Lake DSL\n\npackage wallet\n\n@[default_target] lean_lib Wallet\n' > "$partial/lakefile.lean"
  (cd "$partial" && run_checker "$work/lakefile-lean.json" lake env "$CHECKER" \
     --kernel-check-report "$kerneldir/kernel.json" --approvals formal-approvals.json Wallet
   expect_code 2 "$work/lakefile-lean.json" "lakefile.lean")
  expect_in '"kernel-replay-unknown:lakefile.lean"' "$work/lakefile-lean.json" "lakefile.lean"
  ok "lakefile.lean: replayed modules unknown, inconclusive"

  # Changes made after approval: a model definition (every proof still passes),
  # a re-pointed link, and a linked theorem nobody approved.
  local changed="$work/changed"
  mkdir -p "$changed"
  for f in lakefile.toml lean-toolchain lake-manifest.json formal-approvals.json Wallet.lean Wallet; do
    cp -R "$f" "$changed/"
  done
  sed -i.orig 's/^def unitCents : Nat := 100$/def unitCents : Nat := 50 + 50/' "$changed/Wallet/Model.lean"
  grep -q '^def unitCents : Nat := 50 + 50$' "$changed/Wallet/Model.lean" || fail "model not changed"
  sed -i.orig 's/#req:cash-out-forfeits-bonus$/#req:paid-first/' "$changed/Wallet/Properties.lean"
  if grep -q '#req:cash-out-forfeits-bonus$' "$changed/Wallet/Properties.lean"; then fail "link not re-pointed"; fi
  {
    echo ''
    echo '/-- Added after approval.'
    echo ''
    printf '%s %s\n' '-- specscore:formalizes' 'https://specscore.org/github.com/specscore/specscore/examples/lean-wallet/spec/features/credit-wallet#req:exact-deduction'
    echo '-/'
    echo 'theorem added_after_approval : True := trivial'
  } >> "$changed/Wallet/Properties.lean"
  # Not built yet: the audit reads no stale or missing .olean as if it were current.
  (cd "$changed" && run_checker "$work/unbuilt.json" lake env "$CHECKER" --skip-kernel-check --approvals formal-approvals.json Wallet
   expect_code 2 "$work/unbuilt.json" "unbuilt copy")
  expect_in '"modules-not-built-or-stale"' "$work/unbuilt.json" "unbuilt copy"
  ok "modules not built: inconclusive"
  (cd "$changed" && lake build Wallet > "$work/changed.build.log" 2>&1) || { cat "$work/changed.build.log" >&2; fail "changed copy should build"; }
  (cd "$changed" && run_checker "$work/changed.json" lake env "$CHECKER" --skip-kernel-check --approvals formal-approvals.json Wallet
   expect_code 1 "$work/changed.json" "changed copy")
  expect_in '"model-changed-since-approval"' "$work/changed.json" "changed copy"
  expect_in '"links-changed-since-approval"' "$work/changed.json" "changed copy"
  expect_in '"not-approved"' "$work/changed.json" "changed copy"
  expect_not_in '"(statement-changed-since-approval|approved-proposition-missing|toolchain-changed-since-approval)' "$work/changed.json" "changed copy"
  ok "changed after approval: model-changed-since-approval, links-changed-since-approval, not-approved"

  # A toolchain other than the approved one needs re-approval.
  sed "s/\"toolchain\": \"[^\"]*\"/\"toolchain\": \"4.35.0\"/" formal-approvals.json > "$work/other-toolchain-approvals.json"
  run_checker "$work/other-toolchain.json" lake env "$CHECKER" --skip-kernel-check --approvals "$work/other-toolchain-approvals.json" Wallet
  expect_code 1 "$work/other-toolchain.json" "approved on another toolchain"
  expect_in '"toolchain-changed-since-approval:4.35.0->' "$work/other-toolchain.json" "approved on another toolchain"
  ok "approved on another toolchain: toolchain-changed-since-approval"

  # A model with a real bug does not build: the proof fails.
  if lake build Failing.BonusFirst > "$work/bonus-first.log" 2>&1; then fail "Failing.BonusFirst must not build"; fi
  grep -q "omega could not prove the goal" "$work/bonus-first.log" || { cat "$work/bonus-first.log" >&2; fail "Failing.BonusFirst: no omega counterexample"; }
  ok "Failing.BonusFirst: build fails, omega reports a counterexample"

  rm -rf "$work"
}

approve() {
  ensure_checker
  local tmp; tmp="$(mktemp -d)"
  materialize "$tmp/wallet"
  rm -f "$tmp/wallet/formal-approvals.json"
  (cd "$tmp/wallet" && lake build Wallet >&2 &&
   { lake env "$CHECKER" --skip-kernel-check --write-approvals "$HERE/formal-approvals.json" Wallet > /dev/null || true; })
  rm -rf "$tmp"
  echo "wrote $HERE/formal-approvals.json; review the diff before committing it"
}

cmd="${1:-}"
case "$cmd" in
  materialize) materialize "${2:?DEST}" ;;
  kernel) kernel_tests "${2:?DEST}" "${3:?OUTDIR}" "${4:?EXPECTED}" ;;
  audit) audit_tests "${2:?DEST}" "${3:?KERNELDIR}" "${4:?EXPECTED}" ;;
  approve) approve ;;
  all)
    expected=inconclusive
    if [ "$(uname -s)" = Linux ] && [ "${LEAN_SANDBOX_WORKS:-}" = 1 ]; then expected=pass; fi
    tmp="$(mktemp -d)"
    materialize "$tmp/wallet"
    kernel_tests "$tmp/wallet" "$tmp/kernel" "$expected"
    (audit_tests "$tmp/wallet" "$tmp/kernel" "$expected")
    rm -rf "$tmp"
    echo "all tests passed"
    ;;
  *) echo "usage: $0 materialize|kernel|audit|approve|all ..." >&2; exit 3 ;;
esac
