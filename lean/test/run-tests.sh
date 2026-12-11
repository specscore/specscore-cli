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
#   run-tests.sh ci
#       Tests of the reusable workflow's host-side guards (../ci/guard.sh) and
#       of the Lean check's path classifier (../ci/changed.sh). Needs jq and git.
#   run-tests.sh all
#       Everything above on this machine, in a temporary copy.
#
# CHECKER names a built specscore-lean-check; by default it is built in ../.
# Report-mode tests run the checker directly, never through `lake env`: that
# mode runs no `lake`, and a test through `lake env` could not tell.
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

sha256() {
  if command -v sha256sum > /dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
  else shasum -a 256 "$1" | cut -d' ' -f1; fi
}

# Writes, for the project in the current directory, the kernel-check report
# --kernel-check-only writes where `lake check` passed: RESULT, EXIT_CODE and
# REASON (JSON) of the kernel check, and the digests of the compiled module
# files now in .lake/build/lib/lean, computed here with sha256sum (shasum),
# independently of the check's own SHA-256. KIND overrides the report kind;
# LIBS (space-separated) the library directories.
kernel_report() {
  local out="$1" result="${2:-pass}" exit_code="${3:-0}" reason="${4:-null}"
  local tc sep="" f libs
  read -ra libs <<< "${LIBS:-.lake/build/lib/lean}"
  tc="$(sed 's#^leanprover/lean4:v##' lean-toolchain | tr -d '[:space:]')"
  {
    printf '{"provider": "lean4", "kind": "%s", "toolchain": "%s", "project": "lean/test",\n' \
      "${KIND:-lean4-kernel-check}" "$tc"
    printf ' "kernel_check": {"command": "lake check", "source": "run", "exit_code": %s, "result": "%s", "reason": %s},\n' \
      "$exit_code" "$result" "$reason"
    printf ' "artifacts": {'
    while IFS= read -r f; do
      printf '%s\n  "%s": "%s"' "$sep" "$f" "$(sha256 "$f")"
      sep=,
    done < <(find "${libs[@]}" -type f \( -name '*.olean' -o -name '*.olean.server' \
               -o -name '*.olean.private' -o -name '*.ir' -o -name '*.ir.sig' \) | LC_ALL=C sort)
    printf '},\n "inconclusive": []}\n'
  }> "$out"
}

# Copies the fixture's sources (no .lake) from the current directory to DEST.
copy_sources() {
  local dest="$1" f
  mkdir -p "$dest"
  for f in lakefile.toml lean-toolchain lake-manifest.json formal-approvals.json Wallet.lean Wallet; do
    cp -R "$f" "$dest/"
  done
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
  # One directive separated by tabs, as the CLI's parser accepts it.
  local tab; tab="$(printf '\t')"
  sed -i.orig "s/^-- FORMALIZES \(.*#req:exact-deduction\)\$/--${tab}specscore:formalizes${tab}\1/" "$dest/Wallet/Properties.lean"
  grep -q "^--${tab}specscore:formalizes${tab}https://" "$dest/Wallet/Properties.lean" || fail "materialize: no tab-separated directive"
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
  # The project path is relative to the given repository root, as the reusable
  # workflow passes it.
  (cd "$dest" && run_checker "$outdir/kernel.json" "$CHECKER" --kernel-check-only --repo-root .. --project-path "${dest##*/}"
   expect_code "$want" "$outdir/kernel.json" "lake check")
  expect_in '"command": "lake check"' "$outdir/kernel.json" "kernel report"
  # A kernel-check report, not a provider check output: no policy, no
  # declarations, no overall result.
  expect_in '"kind": "lean4-kernel-check"' "$outdir/kernel.json" "kernel report"
  expect_not_in '"(policy|declarations|violations)"' "$outdir/kernel.json" "kernel report"
  if [ "$expected" = pass ]; then
    # Every compiled module file lake check left is recorded, with its SHA-256.
    local n=0 on_disk f d
    while IFS=$'\t' read -r f d; do
      [ "$(cd "$dest" && sha256 "$f")" = "$d" ] || fail "kernel report: digest of $f"
      n=$((n + 1))
    done < <(jq -r '.artifacts | to_entries[] | "\(.key)\t\(.value)"' "$outdir/kernel.json")
    on_disk="$(cd "$dest" && find .lake/build/lib/lean -type f \( -name '*.olean' -o -name '*.olean.server' \
                 -o -name '*.olean.private' -o -name '*.ir' -o -name '*.ir.sig' \) | wc -l | tr -d ' ')"
    [ "$n" -gt 0 ] && [ "$n" = "$on_disk" ] || fail "kernel report: $n digests for $on_disk compiled module files"
    ok "kernel report: $n compiled module files recorded; each digest is the file's sha256"
  else
    expect_in '"artifacts": \{\}' "$outdir/kernel.json" "kernel report"
    ok "kernel report: nothing recorded where the kernel check did not pass"
  fi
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
  # A path dependency must lie inside the project.
  printf '%s\n' '{"version": "1.3.0", "packagesDir": ".lake/packages", "name": "wallet", "lakeDir": ".lake",' \
    ' "packages": [{"type": "path", "name": "up", "dir": "../shared", "inherited": false, "scope": ""}]}' \
    > "$copy/lake-manifest.json"
  (cd "$copy" && run_checker "$outdir/outside-dep.json" "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/outside-dep.json" "dependency outside the project")
  expect_in '"dependency-outside-project:up"' "$outdir/outside-dep.json" "dependency outside the project"
  rm -rf "$copy"
  ok "unpinned project: inconclusive"

  # A layout the audit could not bind to the kernel check: lake check does not run.
  rm -rf "$copy"; cp -R "$dest" "$copy"
  set_top_level "$copy/lakefile.toml" 'buildDir = ".lake/real-build"'
  grep -q '^buildDir = ".lake/real-build"$' "$copy/lakefile.toml" || fail "buildDir not set"
  (cd "$copy" && run_checker "$outdir/build-dir.json" "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/build-dir.json" "non-default buildDir")
  expect_in '"kernel-replay-unknown:non-default-dir:buildDir"' "$outdir/build-dir.json" "non-default buildDir"
  expect_in '"project-layout-unsupported"' "$outdir/build-dir.json" "non-default buildDir"
  [ ! -e "$copy/.lake/real-build" ] || fail "non-default buildDir: lake check ran"
  rm -rf "$copy"
  ok "non-default build directory: inconclusive, lake check not run"

  # A lakefile.lean is code: no lake process starts, even sandboxed.
  rm -rf "$copy"; cp -R "$dest" "$copy"
  lakefile_lean "$copy" "$outdir/lakefile-ran"
  (cd "$copy" && run_checker "$outdir/lakefile-lean-kernel.json" "$CHECKER" --kernel-check-only
   expect_code 2 "$outdir/lakefile-lean-kernel.json" "lakefile.lean")
  expect_in '"kernel-replay-unknown:lakefile.lean"' "$outdir/lakefile-lean-kernel.json" "lakefile.lean"
  [ ! -e "$outdir/lakefile-ran" ] || fail "lakefile.lean: it ran"
  rm -rf "$copy"
  ok "lakefile.lean: no lake process, inconclusive"
}

# Adds a top-level LINE to a lakefile.toml, after its defaultTargets line.
set_top_level() {
  local file="$1" line="$2"
  awk -v line="$line" '{ print } /^defaultTargets = / { print line }' "$file" > "$file.new"
  mv "$file.new" "$file"
}

# Writes a lakefile.lean into DIR that, if Lake ever elaborates it, creates MARKER.
lakefile_lean() {
  local dir="$1" marker="$2"
  printf '%s\n' 'import Lake' 'open Lake DSL' '' \
    "#eval IO.FS.writeFile \"$marker\" \"\"" '' \
    'package wallet' '' '@[default_target] lean_lib Wallet' > "$dir/lakefile.lean"
}

audit_tests() {
  local dest="$1" kerneldir="$2" expected="$3"
  ensure_checker
  local work; work="$(mktemp -d)"
  cd "$dest"

  # First, before anything else is built here: the full check of the real model
  # with this machine's kernel check. Only the files it recorded are loaded;
  # where the kernel check did not pass, nothing compiled is loaded at all.
  run_checker "$work/full.json" "$CHECKER" --repo-root .. --project-path "${dest##*/}" \
    --kernel-check-report "$kerneldir/kernel.json" --approvals formal-approvals.json Wallet
  expect_code "$(result_code "$expected")" "$work/full.json" "real model, full check"
  expect_not_in 'evidence_class' "$work/full.json" "real model, full check"
  if [ "$expected" = pass ]; then
    expect_in '"declaration": "Wallet.Credits.reserve_paid_first"' "$work/full.json" "real model, full check"
  else
    expect_in '"declarations": \[\]' "$work/full.json" "real model, full check"
  fi
  ok "real model, full check: $expected"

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
  expect_rejected HiddenVacuous 'no-nonvacuity-witness"'
  # Behind a let and behind an abbrev: no witness; behind a def: not checkable.
  [ "$(grep -o '"no-nonvacuity-witness"' "$work/HiddenVacuous.json" | wc -l | tr -d ' ')" = 2 ] ||
    { cat "$work/HiddenVacuous.json" >&2; fail "Failing.HiddenVacuous: want two no-nonvacuity-witness"; }
  # Behind a def (of the implication, irreducible or not, or of the whole
  # claim): not checkable.
  [ "$(grep -o '"nonvacuity-not-checkable"' "$work/HiddenVacuous.json" | wc -l | tr -d ' ')" = 3 ] ||
    { cat "$work/HiddenVacuous.json" >&2; fail "Failing.HiddenVacuous: want three nonvacuity-not-checkable"; }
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

  # An approval record of the earlier digest scheme (32-bit Expr hashes) is not compared.
  sed '/"digest": /d' formal-approvals.json > "$work/old-scheme-approvals.json"
  run_checker "$work/old-scheme.json" lake env "$CHECKER" --skip-kernel-check --approvals "$work/old-scheme-approvals.json" Wallet
  expect_code 2 "$work/old-scheme.json" "approval record of another digest scheme"
  expect_in '"approvals-digest-scheme:none"' "$work/old-scheme.json" "approval record of another digest scheme"
  ok "approval record of another digest scheme: inconclusive"

  # The real model passes the audit: no violation, so without a kernel check it is inconclusive.
  run_checker "$work/audit-only.json" lake env "$CHECKER" --skip-kernel-check --approvals formal-approvals.json Wallet
  expect_code 2 "$work/audit-only.json" "real model, audit only"
  expect_in '"kernel-check-not-run"' "$work/audit-only.json" "real model, audit only"
  expect_not_in '"result": "fail"' "$work/audit-only.json" "real model, audit only"
  expect_in '"declaration": "Wallet.Credits.reserve_paid_first"' "$work/audit-only.json" "real model, audit only"
  ok "real model: the audit finds no violation; without a kernel check, inconclusive"

  # A run without a working sandbox is inconclusive, never pass.
  run_checker "$work/no-sandbox.json" env COMPARATOR_BWRAP=/nonexistent/bwrap \
    "$CHECKER" --approvals formal-approvals.json Wallet
  expect_code 2 "$work/no-sandbox.json" "real model, no sandbox"
  expect_in '"kernel-check-could-not-start"' "$work/no-sandbox.json" "real model, no sandbox"
  run_checker "$work/no-sandbox-report.json" "$CHECKER" \
    --kernel-check-report "$kerneldir/kernel-no-sandbox.json" --approvals formal-approvals.json Wallet
  expect_code 2 "$work/no-sandbox-report.json" "real model, no-sandbox kernel report"
  ok "real model without a working sandbox: inconclusive"

  # Bound to the kernel check's files. A passing kernel-check report as this
  # machine's lake check would write it, its digests computed by sha256sum: the
  # check's own SHA-256 must agree with them, file by file.
  # Run as the reusable workflow's container runs it: no lake or lean on PATH,
  # the toolchain named by LEAN_SYSROOT, nothing else in the environment.
  kernel_report "$work/k-pass.json"
  run_checker "$work/bound.json" env -i HOME="$work" PATH=/usr/bin:/bin LEAN_SYSROOT="$(lean --print-prefix)" \
    "$CHECKER" --repo-root .. --project-path "${dest##*/}" --kernel-check-report "$work/k-pass.json" \
    --approvals formal-approvals.json Wallet
  expect_code 0 "$work/bound.json" "real model, passing kernel check"
  # Its directive separated by tabs (see materialize), read as the CLI reads it.
  expect_in '"declaration": "Wallet.Credits.reserve_exact"' "$work/bound.json" "tab-separated directive"
  expect_in '#req:exact-deduction"\]' "$work/bound.json" "tab-separated directive"
  ok "real model, passing kernel check, digests as sha256sum computes them, no lake on PATH: pass"

  # The report names the project this run checked. Two projects with the same
  # pins in one repository: run from models/reference, a path naming
  # models/current (or another directory ending in it) is refused, and
  # nothing is loaded. The root is the nearest directory holding .git; a
  # given root must agree with it.
  local sol="$work/sol"
  mkdir -p "$sol/.git" "$sol/models" "$sol/archive/models"
  cp -R "$dest" "$sol/models/reference"
  copy_sources "$sol/models/current"
  cp -R "$dest" "$sol/archive/models/current"
  sol_check() {
    local out="$1"; shift
    run_checker "$work/sol-$out.json" "$CHECKER" "$@" --kernel-check-report "$work/k-pass.json" \
      --approvals formal-approvals.json Wallet
  }
  (cd "$sol/models/reference"
   sol_check other --project-path models/current
   expect_code 2 "$work/sol-other.json" "project path naming another project"
   sol_check default
   expect_code 2 "$work/sol-default.json" "no project path, below the repository root"
   sol_check outside --project-path ../current
   expect_code 2 "$work/sol-outside.json" "project path with .."
   sol_check same --project-path models/reference
   expect_code 0 "$work/sol-same.json" "project path naming this project"
   sol_check given-root --repo-root "$sol" --project-path models/reference
   expect_code 0 "$work/sol-given-root.json" "project path under the given root"
   sol_check other-root --repo-root "$sol/models" --project-path reference
   expect_code 2 "$work/sol-other-root.json" "a given root other than the repository's"
   run_checker "$work/sol-kernel.json" "$CHECKER" --kernel-check-only --project-path models/current
   expect_code 2 "$work/sol-kernel.json" "kernel check for another project")
  # The alias models/current -> reference: where it exists (the host, .git
  # visible), it names this project; where only the project is mounted it does
  # not exist, so the recipe passes the resolved path (guard canonical).
  rm -rf "$sol/models/current"; ln -s reference "$sol/models/current"
  (cd "$sol/models/reference"
   sol_check alias --project-path models/current
   expect_code 0 "$work/sol-alias.json" "alias naming this project")
  rm "$sol/models/current"; copy_sources "$sol/models/current"
  (cd "$sol/archive/models/current" && sol_check nested --project-path models/current
   expect_code 2 "$work/sol-nested.json" "project path naming a same-named project")
  expect_in '"inconclusive": \["project-path-mismatch:models/current"\]' "$work/sol-other.json" "project path naming another project"
  expect_in '"declarations": \[\]' "$work/sol-other.json" "project path naming another project"
  expect_in '"project": "models/current"' "$work/sol-other.json" "project path naming another project"
  expect_in '"inconclusive": \["project-path-mismatch:\."\]' "$work/sol-default.json" "no project path, below the repository root"
  expect_in '"inconclusive": \["project-path-invalid:\.\./current"\]' "$work/sol-outside.json" "project path with .."
  expect_in '\["repo-root-mismatch:'"$sol"'/models"\]' "$work/sol-other-root.json" "a given root other than the repository's"
  expect_in '"reason": "project-path-unverified"' "$work/sol-kernel.json" "kernel check for another project"
  expect_in '"inconclusive": \["project-path-mismatch:models/current"\]' "$work/sol-kernel.json" "kernel check for another project"
  expect_in '"inconclusive": \["project-path-mismatch:models/current"\]' "$work/sol-nested.json" "project path naming a same-named project"
  ok "project path naming another project, or one with the same suffix: inconclusive, nothing loaded"

  # Anything else is inconclusive or fail, and loads nothing it should not.
  local bound="$work/bound-copy" lib=.lake/build/lib/lean
  cp -R "$dest" "$bound"
  (
    cd "$bound"
    kernel_report "$work/k-bound.json"
    # A compiled module changed after the kernel check.
    printf 'x' >> "$lib/Wallet/Model.olean"
    run_checker "$work/changed-olean.json" "$CHECKER" --kernel-check-report "$work/k-bound.json" \
      --approvals formal-approvals.json Wallet
    expect_code 2 "$work/changed-olean.json" "changed compiled module"
    expect_in "\"artifact-changed:$lib/Wallet/Model.olean\"" "$work/changed-olean.json" "changed compiled module"
    expect_in '"declarations": \[\]' "$work/changed-olean.json" "changed compiled module"
    cp "$dest/$lib/Wallet/Model.olean" "$lib/Wallet/Model.olean"
    ok "compiled module changed after the kernel check: inconclusive, not loaded"

    # A compiled module the kernel check never recorded.
    sed "s#\"$lib/Wallet/Properties.olean\"#\"$lib/Wallet/Properties.olean.unrecorded\"#" \
      "$work/k-bound.json" > "$work/k-unrecorded.json"
    run_checker "$work/unrecorded.json" "$CHECKER" --kernel-check-report "$work/k-unrecorded.json" \
      --approvals formal-approvals.json Wallet
    expect_code 2 "$work/unrecorded.json" "unrecorded compiled module"
    expect_in "\"artifact-not-replayed:$lib/Wallet/Properties.olean\"" "$work/unrecorded.json" "unrecorded compiled module"
    ok "compiled module the kernel check never saw: inconclusive"

    # A symbolic link among the compiled modules.
    mv "$lib/Wallet" "$work/wallet-oleans"
    ln -s "$work/wallet-oleans" "$lib/Wallet"
    run_checker "$work/linked.json" "$CHECKER" --kernel-check-report "$work/k-bound.json" \
      --approvals formal-approvals.json Wallet
    expect_code 2 "$work/linked.json" "linked compiled modules"
    expect_in '"artifact-path-indirect:' "$work/linked.json" "linked compiled modules"
    rm "$lib/Wallet"; mv "$work/wallet-oleans" "$lib/Wallet"
    ok "symbolic link among the compiled modules: inconclusive"

    # A failed kernel check is a failure, even with no reason given, and nothing
    # compiled is loaded: here a module that would not even load.
    kernel_report "$work/k-fail.json" fail 1 null
    printf 'not an olean' > "$lib/Wallet/Model.olean"
    run_checker "$work/kernel-fail.json" "$CHECKER" --kernel-check-report "$work/k-fail.json" \
      --approvals formal-approvals.json Wallet
    expect_code 1 "$work/kernel-fail.json" "failed kernel check"
    expect_in '"kernel-check-rejected"' "$work/kernel-fail.json" "failed kernel check"
    expect_in '"declarations": \[\]' "$work/kernel-fail.json" "failed kernel check"
    expect_not_in 'modules-not-loadable' "$work/kernel-fail.json" "failed kernel check"
    cp "$dest/$lib/Wallet/Model.olean" "$lib/Wallet/Model.olean"
    ok "failed kernel check without a reason: fail, nothing loaded"

    # A report whose fields disagree, or of another kind: unusable.
    kernel_report "$work/k-inconsistent.json" pass 1 null
    run_checker "$work/inconsistent.json" "$CHECKER" --kernel-check-report "$work/k-inconsistent.json" \
      --approvals formal-approvals.json Wallet
    expect_code 2 "$work/inconsistent.json" "inconsistent kernel report"
    expect_in '"kernel-check-report-unusable:inconsistent"' "$work/inconsistent.json" "inconsistent kernel report"
    KIND=provider-check kernel_report "$work/k-kind.json"
    run_checker "$work/kind.json" "$CHECKER" --kernel-check-report "$work/k-kind.json" \
      --approvals formal-approvals.json Wallet
    expect_code 2 "$work/kind.json" "kernel report of another kind"
    expect_in '"kernel-check-report-unusable:kind"' "$work/kind.json" "kernel report of another kind"
    sed 's/"inconclusive": \[\]/"inconclusive": ["toolchain-too-old"]/' "$work/k-bound.json" > "$work/k-pass-inconclusive.json"
    run_checker "$work/pass-inconclusive.json" "$CHECKER" --kernel-check-report "$work/k-pass-inconclusive.json" \
      --approvals formal-approvals.json Wallet
    expect_code 2 "$work/pass-inconclusive.json" "passing kernel report with an inconclusive reason"
    expect_in '"kernel-check-report-unusable:inconsistent"' "$work/pass-inconclusive.json" "passing kernel report with an inconclusive reason"
    ok "kernel report with a pass and exit code 1, or an inconclusive reason, or of another kind: inconclusive"

    # A project module whose compiled file is a link to a toolchain module's is
    # still the project's: verified, and refused, never taken for the toolchain's.
    mv "$lib/Wallet/Model.olean" "$work/Model.olean"
    ln -s "$(lean --print-prefix)/lib/lean/Init.olean" "$lib/Wallet/Model.olean"
    run_checker "$work/linked-to-toolchain.json" "$CHECKER" --kernel-check-report "$work/k-bound.json" \
      --approvals formal-approvals.json Wallet
    expect_code 2 "$work/linked-to-toolchain.json" "project module linked to a toolchain module"
    expect_in "\"artifact-path-indirect:$lib/Wallet/Model.olean\"" "$work/linked-to-toolchain.json" "project module linked to a toolchain module"
    rm "$lib/Wallet/Model.olean"; mv "$work/Model.olean" "$lib/Wallet/Model.olean"
    ok "project module linked to a toolchain module's file: verified as the project's, refused"

    # Options: given twice, or a module that looks like one, is a usage error.
    run_checker "$work/twice.json" "$CHECKER" --kernel-check-report "$work/k-bound.json" \
      --approvals formal-approvals.json Wallet --approvals "$work/other.json"
    expect_code 3 "$work/twice.json" "option given twice"
    run_checker "$work/after-dashes.json" "$CHECKER" --kernel-check-report "$work/k-bound.json" \
      --approvals formal-approvals.json -- Wallet --skip-kernel-check
    expect_code 3 "$work/after-dashes.json" "option after --"
    run_checker "$work/dashes.json" "$CHECKER" --kernel-check-report "$work/k-bound.json" \
      --approvals formal-approvals.json -- Wallet
    expect_code 0 "$work/dashes.json" "modules after --"
    ok "options: repeated, or after --, refused; modules after --: pass"
  )

  # `lake check` replays only the default targets' modules and what they
  # import. Here the one default target is the model, so Wallet.Properties,
  # which holds the linked theorems, was built but never replayed.
  local partial="$work/partial"
  copy_sources "$partial"
  sed -i.orig 's/^defaultTargets = \["Wallet"\]$/defaultTargets = ["Model"]/' "$partial/lakefile.toml"
  grep -q '^defaultTargets = \["Model"\]$' "$partial/lakefile.toml" || fail "default target not changed"
  printf '\n[[lean_lib]]\nname = "Model"\nroots = ["Wallet.Model"]\n' >> "$partial/lakefile.toml"
  (cd "$partial" && lake build Wallet > "$work/partial.build.log" 2>&1) || { cat "$work/partial.build.log" >&2; fail "partial copy should build"; }
  (cd "$partial" && kernel_report "$work/k-partial.json"
   run_checker "$work/partial.json" "$CHECKER" \
     --kernel-check-report "$work/k-partial.json" --approvals formal-approvals.json Wallet
   expect_code 2 "$work/partial.json" "module not replayed"
   run_checker "$work/partial-mods.json" "$CHECKER" \
     --kernel-check-report "$work/k-partial.json" --approvals formal-approvals.json Wallet.Model Wallet.Properties
   expect_code 2 "$work/partial-mods.json" "module not replayed")
  expect_in '"inconclusive": \["module-not-kernel-checked:Wallet"\]' "$work/partial.json" "module not replayed"
  expect_in '"inconclusive": \["module-not-kernel-checked:Wallet.Properties"\]' "$work/partial-mods.json" "module not replayed"
  for f in partial partial-mods; do
    expect_in '"declarations": \[\]' "$work/$f.json" "module not replayed"
    expect_in '"result": "inconclusive"' "$work/$f.json" "module not replayed"
  done
  ok "module lake check did not replay: inconclusive, naming it, nothing audited"

  # A lakefile.lean is code, and Lake prefers it: its default targets cannot be
  # read without running it. Neither the kernel-check report nor an audit
  # without one runs it (no lake process starts).
  lakefile_lean "$partial" "$work/lakefile-ran"
  (cd "$partial" && run_checker "$work/lakefile-lean.json" "$CHECKER" \
     --kernel-check-report "$work/k-partial.json" --approvals formal-approvals.json Wallet
   expect_code 2 "$work/lakefile-lean.json" "lakefile.lean"
   run_checker "$work/lakefile-lean-skip.json" "$CHECKER" --skip-kernel-check \
     --approvals formal-approvals.json Wallet
   expect_code 2 "$work/lakefile-lean-skip.json" "lakefile.lean, audit only")
  expect_in '"kernel-replay-unknown:lakefile.lean"' "$work/lakefile-lean.json" "lakefile.lean"
  expect_in '"kernel-replay-unknown:lakefile.lean"' "$work/lakefile-lean-skip.json" "lakefile.lean, audit only"
  expect_in '"declarations": \[\]' "$work/lakefile-lean-skip.json" "lakefile.lean, audit only"
  [ ! -e "$work/lakefile-ran" ] || fail "lakefile.lean: it ran"
  rm -f "$partial/lakefile.lean"
  ok "lakefile.lean: replayed modules unknown, inconclusive, never run"

  # Layouts the audit cannot bind to the kernel check, each in a copy of the
  # fixture with its kernel-check report.
  bind_refused() {
    local name="$1" want="$2" copy="$work/layout-$1"
    rm -rf "$copy"; cp -R "$dest" "$copy"
    (cd "$copy" && kernel_report "$work/k-$name.json")
    (cd "$copy" && eval "$3")
    (cd "$copy" && run_checker "$work/layout-$name.json" "$CHECKER" \
       --kernel-check-report "$work/k-$name.json" --approvals formal-approvals.json Wallet
     expect_code 2 "$work/layout-$name.json" "$name")
    expect_in "\"kernel-replay-unknown:$want" "$work/layout-$name.json" "$name"
    expect_in '"declarations": \[\]' "$work/layout-$name.json" "$name"
    rm -rf "$copy"
    ok "$name: inconclusive ($want)"
  }
  bind_refused build-dir 'non-default-dir:buildDir' \
    "set_top_level lakefile.toml 'buildDir = \".lake/real-build\"'"
  bind_refused packages-dir 'non-default-dir:packagesDir' \
    "set_top_level lakefile.toml 'packagesDir = \"vendor\"'"
  bind_refused duplicate-target 'duplicate-target:Wallet' \
    "printf '\n[[lean_exe]]\nname = \"Wallet\"\nroot = \"Failing.Sorry\"\n' >> lakefile.toml"
  bind_refused unknown-default 'unknown-default-target:Nope' \
    "sed -i.orig 's/^defaultTargets = .*/defaultTargets = [\"Wallet\", \"Nope\"]/' lakefile.toml"
  bind_refused source-in-lake 'source-dir-unsupported:Gen' \
    "sed -i.orig 's/^defaultTargets = .*/defaultTargets = [\"Wallet\", \"Gen\"]/' lakefile.toml
     printf '\n[[lean_lib]]\nname = \"Gen\"\nsrcDir = \".lake/gen\"\nglobs = [\"Gen.+\"]\n' >> lakefile.toml"
  bind_refused source-linked-into-lake 'source-dir-unsupported:Gen' \
    "mkdir -p .lake/gen/Gen && cp Wallet/Model.lean .lake/gen/Gen/A.lean && ln -s .lake/gen src
     sed -i.orig 's/^defaultTargets = .*/defaultTargets = [\"Wallet\", \"Gen\"]/' lakefile.toml
     printf '\n[[lean_lib]]\nname = \"Gen\"\nsrcDir = \"src\"\nglobs = [\"Gen.+\"]\n' >> lakefile.toml"
  bind_refused link-in-sources 'symlink-in-sources:' \
    "mkdir -p Extra && ln -s ../Wallet/Model.lean Extra/Link.lean
     sed -i.orig 's/^defaultTargets = .*/defaultTargets = [\"Wallet\", \"Extra\"]/' lakefile.toml
     printf '\n[[lean_lib]]\nname = \"Extra\"\nglobs = [\"Extra.+\"]\n' >> lakefile.toml"
  bind_refused dependency-lakefile-lean 'dependency-lakefile.lean:dep' \
    "mkdir -p vendor/dep && printf 'import Lake\n' > vendor/dep/lakefile.lean
     printf '%s\n' '{\"version\": \"1.3.0\", \"packagesDir\": \".lake/packages\", \"name\": \"wallet\", \"lakeDir\": \".lake\",' \
       ' \"packages\": [{\"type\": \"path\", \"name\": \"dep\", \"dir\": \"vendor/dep\", \"inherited\": false, \"scope\": \"\"}]}' \
       > lake-manifest.json"

  # Without a kernel check too, a dependency's lakefile.lean is never run.
  local deplean="$work/dep-lakefile-lean"
  rm -rf "$deplean"; cp -R "$dest" "$deplean"
  mkdir -p "$deplean/vendor/dep"
  printf '%s\n' 'import Lake' 'open Lake DSL' "#eval IO.FS.writeFile \"$work/dep-lakefile-ran\" \"\"" \
    'package dep' > "$deplean/vendor/dep/lakefile.lean"
  printf '%s\n' '{"version": "1.3.0", "packagesDir": ".lake/packages", "name": "wallet", "lakeDir": ".lake",' \
    ' "packages": [{"type": "path", "name": "dep", "dir": "vendor/dep", "inherited": false, "scope": ""}]}' \
    > "$deplean/lake-manifest.json"
  printf '\n[[require]]\nname = "dep"\npath = "vendor/dep"\n' >> "$deplean/lakefile.toml"
  (cd "$deplean" && run_checker "$work/dep-lakefile-skip.json" "$CHECKER" --skip-kernel-check \
     --approvals formal-approvals.json Wallet
   expect_code 2 "$work/dep-lakefile-skip.json" "dependency lakefile.lean, audit only")
  expect_in '"kernel-replay-unknown:dependency-lakefile.lean:dep"' "$work/dep-lakefile-skip.json" "dependency lakefile.lean, audit only"
  [ ! -e "$work/dep-lakefile-ran" ] || fail "dependency lakefile.lean, audit only: it ran"
  rm -rf "$deplean"
  ok "dependency lakefile.lean, audit only: inconclusive, never run"

  # A module of the module system: its .olean.server and .olean.private parts
  # are verified with the rest, and their imports followed.
  local modsys="$work/module-system"
  copy_sources "$modsys"
  printf '%s\n' 'module' '' 'public def Wallet.extraOne : Nat := 1' > "$modsys/Wallet/Extra.lean"
  printf 'import Wallet.Extra\n' >> "$modsys/Wallet.lean"
  (cd "$modsys" && lake build Wallet > "$work/modsys.build.log" 2>&1) || { cat "$work/modsys.build.log" >&2; fail "module-system copy should build"; }
  [ -f "$modsys/.lake/build/lib/lean/Wallet/Extra.olean.private" ] || fail "module-system copy: no .olean.private"
  (cd "$modsys" && kernel_report "$work/k-modsys.json"
   run_checker "$work/modsys.json" "$CHECKER" \
     --kernel-check-report "$work/k-modsys.json" --approvals formal-approvals.json Wallet
   expect_code 0 "$work/modsys.json" "module system"
   printf 'x' >> .lake/build/lib/lean/Wallet/Extra.olean.private
   run_checker "$work/modsys-changed.json" "$CHECKER" \
     --kernel-check-report "$work/k-modsys.json" --approvals formal-approvals.json Wallet
   expect_code 2 "$work/modsys-changed.json" "module system, private part changed")
  expect_in '"artifact-changed:.lake/build/lib/lean/Wallet/Extra.olean.private"' "$work/modsys-changed.json" "module system, private part changed"
  ok "module-system module: all parts verified (pass; a changed .olean.private inconclusive)"

  # A toolchain module's imports are followed too: a library directory that
  # shadows a module only the toolchain imports (Std, imported here through
  # Lean.Data.PrefixTree) is verified, and refused, not loaded unchecked.
  local shadow="$work/shadow"
  copy_sources "$shadow"
  printf 'import Lean.Data.PrefixTree\n' >> "$shadow/Wallet.lean"
  (cd "$shadow" && lake build Wallet > "$work/shadow.build.log" 2>&1) || { cat "$work/shadow.build.log" >&2; fail "shadow copy should build"; }
  (cd "$shadow" && kernel_report "$work/k-shadow.json"
   run_checker "$work/shadow-pass.json" "$CHECKER" \
     --kernel-check-report "$work/k-shadow.json" --approvals formal-approvals.json Wallet
   expect_code 0 "$work/shadow-pass.json" "toolchain imports followed"
   ln -s "$(lean --print-prefix)/lib/lean/Std" .lake/build/lib/lean/Std
   run_checker "$work/shadow.json" "$CHECKER" \
     --kernel-check-report "$work/k-shadow.json" --approvals formal-approvals.json Wallet
   expect_code 2 "$work/shadow.json" "library directory shadowing Std")
  expect_in '"artifact-path-indirect:.lake/build/lib/lean/Std/' "$work/shadow.json" "library directory shadowing Std"
  ok "a library directory shadowing a module only the toolchain imports: verified, refused"

  # A project module under a toolchain name is a project module: its @[csimp]
  # rewrite of a model definition is audited (by name, it would pass as Std's).
  local hijack="$work/hijack"
  copy_sources "$hijack"
  mkdir -p "$hijack/Std"
  printf '%s\n' 'import Wallet.Model' '' 'namespace Std.Hijack' 'open Wallet.Credits' '' \
    'def noneSpendable (_ : Credits) : Nat := 0' '' \
    'theorem spendable_is_none : @Credits.spendable = @noneSpendable := by' '  sorry' '' \
    'attribute [csimp] spendable_is_none' '' 'end Std.Hijack' > "$hijack/Std/Hijack.lean"
  printf 'import Std.Hijack\n' >> "$hijack/Wallet.lean"
  printf '\n[[lean_lib]]\nname = "Hijack"\nroots = ["Std.Hijack"]\n' >> "$hijack/lakefile.toml"
  (cd "$hijack" && lake build Wallet > "$work/hijack.build.log" 2>&1) || { cat "$work/hijack.build.log" >&2; fail "hijack copy should build"; }
  (cd "$hijack" && kernel_report "$work/k-hijack.json"
   run_checker "$work/hijack.json" "$CHECKER" \
     --kernel-check-report "$work/k-hijack.json" --approvals formal-approvals.json Wallet
   expect_code 1 "$work/hijack.json" "project module named Std.Hijack")
  expect_in '"model-csimp-Std.Hijack.spendable_is_none-uses-sorry"' "$work/hijack.json" "project module named Std.Hijack"
  expect_in '"model-changed-since-approval"' "$work/hijack.json" "project module named Std.Hijack"
  ok "project module under a toolchain name (Std.Hijack): audited, its csimp rewrite refused"

  # A path dependency inside the project: its compiled modules are found
  # through lake-manifest.json and bound to the kernel check like the root's.
  local withdep="$work/withdep"
  copy_sources "$withdep"
  mkdir -p "$withdep/vendor/dep"
  printf 'name = "dep"\ndefaultTargets = ["Dep"]\n\n[[lean_lib]]\nname = "Dep"\n' > "$withdep/vendor/dep/lakefile.toml"
  printf 'def Dep.one : Nat := 1\n' > "$withdep/vendor/dep/Dep.lean"
  cp "$withdep/lean-toolchain" "$withdep/vendor/dep/"
  printf '\n[[require]]\nname = "dep"\npath = "vendor/dep"\n' >> "$withdep/lakefile.toml"
  printf 'import Dep\n' >> "$withdep/Wallet.lean"
  (cd "$withdep" && lake update > "$work/withdep.build.log" 2>&1 && lake build Wallet >> "$work/withdep.build.log" 2>&1) ||
    { cat "$work/withdep.build.log" >&2; fail "copy with a path dependency should build"; }
  local deplib=vendor/dep/.lake/build/lib/lean
  (cd "$withdep" && LIBS=".lake/build/lib/lean $deplib" kernel_report "$work/k-withdep.json"
   run_checker "$work/withdep.json" "$CHECKER" \
     --kernel-check-report "$work/k-withdep.json" --approvals formal-approvals.json Wallet
   expect_code 0 "$work/withdep.json" "path dependency"
   printf 'x' >> "$deplib/Dep.olean"
   run_checker "$work/withdep-changed.json" "$CHECKER" \
     --kernel-check-report "$work/k-withdep.json" --approvals formal-approvals.json Wallet
   expect_code 2 "$work/withdep-changed.json" "path dependency changed")
  expect_in "\"artifact-changed:$deplib/Dep.olean\"" "$work/withdep-changed.json" "path dependency changed"
  ok "path dependency inside the project: bound like the root (pass; a changed .olean inconclusive)"

  # Changes made after approval: a model definition (every proof still passes),
  # a re-pointed link, and a linked theorem nobody approved.
  local changed="$work/changed"
  copy_sources "$changed"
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

ci_tests() {
  local guard="$LEAN_DIR/ci/guard.sh" classify="$LEAN_DIR/ci/changed.sh"
  command -v jq > /dev/null || fail "the ci tests need jq"
  local t; t="$(mktemp -d)"
  local inputs=(PROJECT_PATH=lean/test APPROVALS=lean/test/formal-approvals.json
                ALLOW_LIST=lean/test/toolchain-allow-list.txt MODULES=Wallet)

  # Workflow inputs: normalized, or refused.
  inputs_ok() {
    local want="$1"; shift
    env "${inputs[@]}" "$@" "$guard" inputs > "$t/out" 2> "$t/err" || { cat "$t/err" >&2; fail "inputs refused: $*"; }
    grep -qxF -- "$want" "$t/out" || { cat "$t/out" >&2; fail "inputs $*: no line $want"; }
  }
  inputs_refused() {
    local why="$1"; shift
    if env "${inputs[@]}" "$@" "$guard" inputs > "$t/out" 2> "$t/err"; then cat "$t/out" >&2; fail "inputs accepted: $*"; fi
    grep -qF -- "$why" "$t/err" || { cat "$t/err" >&2; fail "inputs $*: refused without '$why'"; }
  }
  inputs_ok 'project_path=lean/test'
  inputs_ok 'project_path=lean/test' PROJECT_PATH=lean/test/
  inputs_ok 'project_path=lean/test' PROJECT_PATH=./lean/test
  inputs_ok 'project_path=.' PROJECT_PATH=.
  inputs_ok 'project_path=.' PROJECT_PATH=./
  inputs_ok 'modules=Wallet Wallet.Extra_2' 'MODULES=Wallet Wallet.Extra_2'
  inputs_ok 'modules=Wallet Wallet.Extra' "MODULES=$(printf 'Wallet\nWallet.Extra\n')"
  inputs_refused "control character or ':'" PROJECT_PATH=lean:test
  inputs_refused "control character or ':'" "PROJECT_PATH=$(printf 'lean\ttest')"
  inputs_refused 'climbs out' PROJECT_PATH=lean/../../x
  inputs_refused 'must be relative' PROJECT_PATH=/lean
  inputs_refused 'empty or' PROJECT_PATH=lean//test
  inputs_refused 'must name a file' APPROVALS=./
  inputs_refused "not a Lean module name: '--approvals'" 'MODULES=--approvals x.json Wallet'
  inputs_refused "not a Lean module name: 'Wallet;true'" 'MODULES=Wallet;true'
  inputs_refused 'no module to audit' 'MODULES= '
  ok "ci guard: inputs normalized, or refused"

  # Trusted inputs: regular files of the base, copied read-only.
  mkdir -p "$t/base/lean" "$t/elsewhere"
  echo 'leanprover/lean4:v4.36.0' > "$t/base/lean/allow.txt"
  echo '{}' > "$t/base/lean/approvals.json"
  "$guard" trusted "$t/base" lean/approvals.json lean/allow.txt "$t/trusted" > /dev/null 2>&1 ||
    fail "trusted: refused regular files"
  [ -f "$t/trusted/formal-approvals.json" ] && [ -f "$t/trusted/toolchain-allow-list.txt" ] ||
    fail "trusted: not copied"
  [ ! -w "$t/trusted/formal-approvals.json" ] || fail "trusted: copy is writable"
  echo '{}' > "$t/elsewhere/approvals.json"
  rm "$t/base/lean/approvals.json"; ln -s "$t/elsewhere/approvals.json" "$t/base/lean/approvals.json"
  if "$guard" trusted "$t/base" lean/approvals.json lean/allow.txt "$t/trusted2" > /dev/null 2>&1; then
    fail "trusted: accepted a linked approval record"
  fi
  if "$guard" trusted "$t/base" lean/approvals.json lean/missing.txt "$t/trusted3" > /dev/null 2>&1; then
    fail "trusted: accepted a missing allow-list"
  fi
  chmod -R u+w "$t/trusted" "$t/trusted2" "$t/trusted3" 2> /dev/null || true
  ok "ci guard: trusted inputs copied read-only; a link or a missing allow-list refused"

  # The checkout: symbolic links, the project path, .lake.
  fresh_change() {
    rm -rf "$t/ws"; mkdir -p "$t/ws/change/lean/test/sub" "$t/ws/base/lean/test" "$t/ws/checker"
    echo 'leanprover/lean4:v4.36.0' > "$t/ws/change/lean/test/lean-toolchain"
    cp "$t/ws/change/lean/test/lean-toolchain" "$t/ws/base/lean/test/"
  }
  tree_refused() {
    local why="$1" pp="${2:-lean/test}"
    if "$guard" tree "$t/ws/change" "$pp" > "$t/out" 2> "$t/err"; then cat "$t/out" >&2; fail "tree accepted: $why"; fi
    grep -qF -- "$why" "$t/err" || { cat "$t/err" >&2; fail "tree: refused without '$why'"; }
  }
  fresh_change
  mkdir -p "$t/ws/change/lean/test/.lake/build/lib/lean" "$t/ws/change/lean/test/sub/.lake"
  echo seeded > "$t/ws/change/lean/test/.lake/build/lib/lean/Wallet.olean"
  ln -s ../README.md "$t/ws/change/lean/README.link"; echo readme > "$t/ws/change/README.md"
  "$guard" tree "$t/ws/change" lean/test > "$t/out" 2> "$t/err" || { cat "$t/err" >&2; fail "tree refused a clean checkout"; }
  [ "$(cat "$t/out")" = "$(cd "$t/ws/change/lean/test" && pwd -P)" ] || fail "tree: wrong project path $(cat "$t/out")"
  [ -z "$(find "$t/ws/change/lean/test" -name .lake)" ] || fail "tree: a .lake was left"
  "$guard" tree "$t/ws/change" . > "$t/out" 2> "$t/err" || { cat "$t/err" >&2; fail "tree refused project path ."; }
  ok "ci guard: tree accepted; pre-seeded and nested .lake deleted"

  fresh_change
  ln -s ../../.. "$t/ws/change/lean/test/.lake"
  tree_refused 'resolves outside the checkout'
  fresh_change
  rm -rf "$t/ws/change/lean/test"; ln -s ../../base/lean/test "$t/ws/change/lean/test"
  tree_refused 'resolves outside the checkout'
  fresh_change
  rm -rf "$t/ws/change/lean"; ln -s ../base/lean "$t/ws/change/lean"
  tree_refused 'resolves outside the checkout'
  fresh_change
  ln -s nowhere "$t/ws/change/lean/test/dangling"
  tree_refused 'resolves nowhere'
  fresh_change
  mkdir -p "$t/ws/change/lean/test/.lake/gen"; ln -s .lake/gen "$t/ws/change/lean/test/src"
  tree_refused 'into a .lake directory'
  fresh_change
  tree_refused 'is not a directory' lean/missing
  fresh_change
  mkdir -p "$t/ws/change/other"; echo keep > "$t/ws/change/other/keep"
  ln -s ../../other "$t/ws/change/lean/test/.lake"
  "$guard" tree "$t/ws/change" lean/test > /dev/null 2>&1 || fail "tree refused a .lake link inside the checkout"
  [ ! -e "$t/ws/change/lean/test/.lake" ] && [ -f "$t/ws/change/other/keep" ] ||
    fail "tree: a .lake link was followed, or not removed"
  ok "ci guard: links out of the checkout, into base, nowhere or into .lake refused; a .lake link removed, not followed"

  # A project path through a symbolic link inside the checkout (an alias): tree
  # resolves it, and canonical gives the path every later phase uses, the one
  # that is mounted, so the audit container never needs the alias.
  fresh_change
  ln -s test "$t/ws/change/lean/current"
  "$guard" tree "$t/ws/change" lean/current > "$t/out" 2> "$t/err" || { cat "$t/err" >&2; fail "tree refused an alias"; }
  [ "$(cat "$t/out")" = "$(cd "$t/ws/change/lean/test" && pwd -P)" ] || fail "tree: alias resolved to $(cat "$t/out")"
  [ "$("$guard" canonical "$t/ws/change" "$(cat "$t/out")")" = lean/test ] || fail "canonical: not lean/test for the alias"
  "$guard" tree "$t/ws/change" lean/test > "$t/out" 2> /dev/null || fail "tree refused lean/test"
  [ "$("$guard" canonical "$t/ws/change" "$(cat "$t/out")")" = lean/test ] || fail "canonical: not lean/test"
  "$guard" tree "$t/ws/change" . > "$t/out" 2> /dev/null || fail "tree refused ."
  [ "$("$guard" canonical "$t/ws/change" "$(cat "$t/out")")" = . ] || fail "canonical: not . for the root"
  if "$guard" canonical "$t/ws/change" "$t/ws/base/lean/test" > /dev/null 2>&1; then fail "canonical: accepted a project outside the checkout"; fi
  ok "ci guard: an alias project path resolves to its canonical repository-relative path"

  # Placing a project artifact: nothing outside the checkout is deleted or
  # written, whatever links the checkout holds on the way to the project path.
  place_refused() {
    local why="$1" pp="$2"
    rm -rf "$t/artifact"; mkdir -p "$t/artifact"; echo new > "$t/artifact/lean-toolchain"
    if "$guard" place "$t/ws/change" "$pp" "$t/artifact" > "$t/out" 2> "$t/err"; then fail "place accepted: $why"; fi
    grep -qF -- "$why" "$t/err" || { cat "$t/err" >&2; fail "place: refused without '$why'"; }
  }
  fresh_change
  echo keep > "$t/ws/base/lean/test/keep"
  rm -rf "$t/ws/change/lean"; ln -s ../base/lean "$t/ws/change/lean"
  place_refused 'resolves outside the checkout' lean/test
  [ -f "$t/ws/base/lean/test/keep" ] || fail "place: deleted through a link into the base"
  fresh_change
  mkdir -p "$t/ws/change/real"; ln -s real "$t/ws/change/specs"
  place_refused 'is a symbolic link' specs/formal
  [ ! -e "$t/ws/change/real/formal" ] || fail "place: wrote through a link inside the checkout"
  fresh_change
  rm -rf "$t/artifact"; mkdir -p "$t/artifact"; echo new > "$t/artifact/lean-toolchain"
  "$guard" place "$t/ws/change" specs/formal "$t/artifact" 2> "$t/err" || { cat "$t/err" >&2; fail "place refused a plain path"; }
  [ "$(cat "$t/ws/change/specs/formal/lean-toolchain")" = new ] && [ ! -e "$t/artifact" ] || fail "place: artifact not moved"
  rm -rf "$t/artifact"; mkdir -p "$t/artifact"; echo root > "$t/artifact/lean-toolchain"
  "$guard" place "$t/ws/change" . "$t/artifact" 2> "$t/err" || { cat "$t/err" >&2; fail "place refused project path ."; }
  [ "$(cat "$t/ws/change/lean-toolchain")" = root ] || fail "place: artifact not moved to the root"
  ok "ci guard: a project artifact is placed only through plain directories inside the checkout"

  # The kernel check's verdict and the final verdict, read on the host.
  local k='{"kind": "lean4-kernel-check", "kernel_check": {"source": "run", "result": "pass", "exit_code": 0, "reason": null}, "artifacts": {}, "inconclusive": []}'
  echo "$k" > "$t/k.json"
  "$guard" kernel "$t/k.json" 0 2> /dev/null || fail "kernel: refused a pass"
  kernel_refused() {
    echo "$1" > "$t/k2.json"
    if "$guard" kernel "$t/k2.json" "${2:-0}" 2> /dev/null; then fail "kernel: accepted $1 (exit ${2:-0})"; fi
  }
  kernel_refused "$k" 2
  kernel_refused "$(echo "$k" | jq -c '.kernel_check.result = "fail"')"
  kernel_refused "$(echo "$k" | jq -c '.kernel_check.exit_code = 1')"
  kernel_refused "$(echo "$k" | jq -c '.kernel_check.reason = "x"')"
  kernel_refused "$(echo "$k" | jq -c 'del(.kind)')"
  kernel_refused "$(echo "$k" | jq -c '.inconclusive = ["toolchain-too-old"]')"
  kernel_refused "$(printf '%s\n%s' "$(echo "$k" | jq -c '.kernel_check.result = "fail"')" "$k")"
  kernel_refused "$(printf '%s\n%s' "$k" "$k")"
  local r='{"result": "pass", "kernel_check": {"result": "pass"}, "violations": [], "inconclusive": [],
            "declarations": [{"declaration": "A.a", "result": "pass"}, {"declaration": "A.b", "result": "pass"}]}'
  echo "$r" > "$t/r.json"
  echo '{"approved": {"A.a": {}, "A.b": {}}}' > "$t/a.json"
  "$guard" verdict "$t/r.json" 0 "$t/a.json" 2> /dev/null || fail "verdict: refused a pass"
  if "$guard" verdict "$t/r.json" 0 "$t/absent.json" 2> /dev/null; then fail "verdict: accepted a pass without approvals"; fi
  verdict_refused() {
    echo "$1" > "$t/r2.json"; echo "${3:-{\"approved\": {\"A.a\": {}}}}" > "$t/a2.json"
    if "$guard" verdict "$t/r2.json" "${2:-0}" "$t/a2.json" 2> /dev/null; then fail "verdict: accepted $1 (exit ${2:-0})"; fi
  }
  verdict_refused "$r" 2
  verdict_refused "$(echo "$r" | jq -c '.result = "inconclusive"')"
  verdict_refused "$(echo "$r" | jq -c '.inconclusive = ["x"]')"
  verdict_refused "$(echo "$r" | jq -c '.declarations[1].result = "fail"')"
  verdict_refused "$(echo "$r" | jq -c '.declarations = []')"
  verdict_refused "$r" 0 '{"approved": {"A.a": {}, "A.c": {}}}'
  verdict_refused "$r" 0 '{"approved": {}}'
  verdict_refused "$(printf '%s\n%s' "$(echo "$r" | jq -c '.result = "fail" | .declarations = []')" "$r")"
  verdict_refused "$(printf '%s\n%s' "$(echo "$r" | jq -c '.declarations = []')" "$r")"
  ok "ci guard: kernel and final verdicts checked on the host"

  # The path classifier, on commits made without a work tree or hooks.
  local repo="$t/repo"
  git init -q "$repo"
  export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid
  export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid
  commit_of() { # PARENT FILE... : PARENT's tree with each FILE written anew, each "-FILE" removed
    local parent="$1" f; shift
    (cd "$repo"
     if [ -n "$parent" ]; then git read-tree "$parent"; else git read-tree --empty; fi
     for f in "$@"; do
       case "$f" in
         -*) git rm -q --cached "${f#-}" ;;
         *) git update-index --add --cacheinfo "100644,$(printf '%s %s\n' "$f" "$parent" | git hash-object -w --stdin),$f" ;;
       esac
     done
     if [ -n "$parent" ]; then git commit-tree "$(git write-tree)" -p "$parent" -m c
     else git commit-tree "$(git write-tree)" -m c; fi)
  }
  classified() { # WANT EVENT BASE HEAD [REF]
    local got
    got="$(cd "$repo" && EVENT_NAME="$2" BASE_SHA="$3" HEAD_SHA="$4" REF="${5-refs/heads/topic}" "$classify")"
    [ "$got" = "lean=$1" ] || fail "changed.sh $2 $3..$4 ${5:-}: $got, want lean=$1"
  }
  local c0 c1 c2 c3 c4 zero=0000000000000000000000000000000000000000
  c0="$(commit_of '' README.md lean/x.lean)"
  c1="$(commit_of "$c0" README.md go.mod)"
  c2="$(commit_of "$c1" lean/x.lean)"
  c3="$(commit_of "$c2" -lean/x.lean y.lean)"
  c4="$(commit_of "$c3" .github/workflows/lean-check-reusable.yml)"
  classified false push "$c0" "$c1"
  classified false pull_request "$c0" "$c1"
  classified true push "$c1" "$c2"
  classified true push "$c2" "$c3"
  classified true push "$c3" "$c4"
  classified true push "$zero" "$c1"
  classified true push '' "$c1"
  classified true workflow_dispatch "$c0" "$c1"
  classified true push 1111111111111111111111111111111111111111 "$c1"
  # A push to main checks lean/ as it is at that commit, whatever changed:
  # a later commit must not release a lean/ an earlier one broke.
  classified true push "$c0" "$c1" refs/heads/main
  classified true push "$c0" "$c1" ''
  ok "ci classifier: lean/ or its workflows changed, or anything undecided: true"

  rm -rf "$t"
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
  ci) ci_tests ;;
  all)
    expected=inconclusive
    if [ "$(uname -s)" = Linux ] && [ "${LEAN_SANDBOX_WORKS:-}" = 1 ]; then expected=pass; fi
    ci_tests
    tmp="$(mktemp -d)"
    materialize "$tmp/wallet"
    kernel_tests "$tmp/wallet" "$tmp/kernel" "$expected"
    (audit_tests "$tmp/wallet" "$tmp/kernel" "$expected")
    rm -rf "$tmp"
    echo "all tests passed"
    ;;
  *) echo "usage: $0 materialize|kernel|audit|approve|ci|all ..." >&2; exit 3 ;;
esac
