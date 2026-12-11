#!/usr/bin/env bash
# Host-side guards of the reusable Lean check
# (.github/workflows/lean-check-reusable.yml). They run on the runner, outside
# any sandbox, around a project that is not trusted, so each one refuses rather
# than repairs. Tested by lean/test/run-tests.sh ci.
#
#   guard.sh inputs
#       Checks the inputs in PROJECT_PATH, APPROVALS, ALLOW_LIST and MODULES and
#       prints them normalized, as key=value lines for GITHUB_OUTPUT. A path is
#       relative, without "..", ":", empty components or control characters,
#       and loses a trailing "/" ("." is the repository root; a file path
#       cannot be "."). MODULES holds Lean module names (ASCII identifiers
#       joined by "."), separated by spaces or newlines.
#   guard.sh trusted BASE APPROVALS ALLOW_LIST DEST
#       Copies the approval record (if there is one) and the toolchain
#       allow-list from the trusted base checkout BASE into DEST, read-only.
#       Each must be a regular file inside BASE, not a symbolic link.
#   guard.sh tree CHANGE PROJECT_PATH
#       Refuses a checkout holding a symbolic link that resolves nowhere,
#       outside CHANGE (into the base checkout or the checker, for example) or
#       into a .lake directory, and a project path that resolves outside CHANGE
#       or into a .lake directory. Then deletes every .lake under the project
#       (a link is removed, never followed), so nothing compiled comes from the
#       checkout or the artifact. Prints the project's real path.
#   guard.sh place CHANGE PROJECT_PATH ARTIFACT
#       Moves the project artifact directory ARTIFACT to PROJECT_PATH in CHANGE,
#       replacing what is there. Refuses first, as tree does, a checkout with a
#       link that leaves it, and any link among PROJECT_PATH's components, so
#       nothing is deleted or written outside CHANGE or through a link.
#   guard.sh kernel REPORT EXIT_CODE
#       Requires the kernel-check report (--kernel-check-only), a single JSON
#       document, to say pass, with exit code 0, no reason and no inconclusive
#       reason, and the checker to have exited 0.
#   guard.sh verdict REPORT EXIT_CODE APPROVALS
#       Requires the final report, a single JSON document, to say pass with exit
#       code 0, a passing kernel check, no violation or inconclusive reason,
#       every declaration pass, and every declaration of the trusted approval
#       record APPROVALS reported once with result pass. Without an approval
#       record, or with one that approves nothing, nothing passes.
set -euo pipefail

die() { echo "::error::$*" >&2; exit 1; }

# A normalized relative path, or a refusal naming WHAT.
norm_path() {
  local p="$1" what="$2"
  [ -n "$p" ] || die "$what is empty"
  case "$p" in *[[:cntrl:]]*|*:*) die "$what has a control character or ':': '$p'" ;; esac
  case "$p" in /*) die "$what must be relative to the repository root: '$p'" ;; esac
  while [ "${p%/}" != "$p" ]; do p="${p%/}"; done
  while [ "${p#./}" != "$p" ]; do p="${p#./}"; done
  [ -n "$p" ] || p=.
  [ "$p" = . ] && { printf '.'; return; }
  case "/$p/" in
    */../*) die "$what climbs out of the repository: '$p'" ;;
    *//*|*/./*) die "$what has an empty or '.' component: '$p'" ;;
  esac
  printf '%s' "$p"
}

inputs() {
  local project approvals allow
  project="$(norm_path "${PROJECT_PATH-}" project-path)"
  approvals="$(norm_path "${APPROVALS-}" approvals)"
  allow="$(norm_path "${ALLOW_LIST-}" toolchain-allow-list)"
  [ "$approvals" != . ] || die "approvals must name a file"
  [ "$allow" != . ] || die "toolchain-allow-list must name a file"
  local re="^[A-Za-z_][A-Za-z0-9_']*(\\.[A-Za-z_][A-Za-z0-9_']*)*\$"
  local mods=() tok
  # Word splitting on spaces, tabs and newlines only; globbing off.
  set -f
  local IFS=$' \t\n'
  for tok in ${MODULES-}; do
    [[ "$tok" =~ $re ]] || die "not a Lean module name: '$tok'"
    mods+=("$tok")
  done
  set +f
  [ "${#mods[@]}" -gt 0 ] || die "no module to audit"
  printf 'project_path=%s\napprovals=%s\nallow_list=%s\nmodules=%s\n' \
    "$project" "$approvals" "$allow" "${mods[*]}"
}

# Copies one trusted file; prints nothing.
copy_trusted() {
  local base="$1" rel="$2" dest="$3" what="$4"
  local f="$base/$rel" broot real
  broot="$(cd "$base" && pwd -P)"
  [ ! -L "$f" ] || die "$what at $rel in the trusted base is a symbolic link"
  [ -f "$f" ] || return 1
  real="$(cd "$(dirname "$f")" && pwd -P)/$(basename "$f")"
  case "$real" in "$broot"/?*) ;; *) die "$what at $rel resolves outside the trusted base" ;; esac
  cp "$f" "$dest" || die "cannot copy $what"
  chmod a-w "$dest" || die "cannot make $what read-only"
}

trusted() {
  local base="$1" approvals="$2" allow="$3" dest="$4"
  mkdir -p "$dest"
  copy_trusted "$base" "$allow" "$dest/toolchain-allow-list.txt" "the toolchain allow-list" ||
    die "no toolchain allow-list at $allow in the trusted base"
  if ! copy_trusted "$base" "$approvals" "$dest/formal-approvals.json" "the approval record"; then
    echo "::warning::no approval record at $approvals in the trusted base: no declaration is approved"
  fi
  chmod a-w "$dest"
}

# Refuses a checkout CHANGE holding a link that resolves nowhere, outside it or
# into a .lake directory. Prints the checkout's real path.
check_links() {
  local change="$1" croot link target
  [ -d "$change" ] && [ ! -L "$change" ] || die "no checkout at $change"
  croot="$(cd "$change" && pwd -P)"
  while IFS= read -r -d '' link; do
    [ -e "$link" ] || die "symbolic link ${link#"$change"/} resolves nowhere"
    target="$(realpath "$link")"
    case "$target/" in "$croot"/*) ;; *) die "symbolic link ${link#"$change"/} resolves outside the checkout" ;; esac
    case "$target/" in */.lake/*) die "symbolic link ${link#"$change"/} resolves into a .lake directory" ;; esac
  done < <(find "$change" -type l -print0)
  printf '%s\n' "$croot"
}

place() {
  local change="$1" pp="$2" artifact="$3" target p c
  check_links "$change" > /dev/null
  [ -d "$artifact" ] && [ ! -L "$artifact" ] || die "no project artifact at $artifact"
  target="$change"
  if [ "$pp" != . ]; then
    p="$change"
    local IFS=/
    for c in $pp; do
      p="$p/$c"
      [ ! -L "$p" ] || die "project path component ${p#"$change"/} is a symbolic link"
    done
    target="$change/$pp"
  fi
  rm -rf -- "$target"
  mkdir -p -- "$(dirname "$target")"
  mv -- "$artifact" "$target"
}

tree() {
  local change="$1" pp="$2" croot proj preal link
  croot="$(check_links "$change")"
  if [ "$pp" = . ]; then proj="$change"; else proj="$change/$pp"; fi
  [ -d "$proj" ] || die "project path $pp is not a directory"
  preal="$(cd "$proj" && pwd -P)"
  if [ "$pp" = . ]; then
    [ "$preal" = "$croot" ] || die "project path . does not resolve to the checkout"
  else
    case "$preal" in "$croot"/?*) ;; *) die "project path $pp resolves outside the checkout: $preal" ;; esac
  fi
  case "$preal/" in */.lake/*) die "project path $pp resolves into a .lake directory" ;; esac
  while IFS= read -r -d '' link; do rm -rf -- "$link"; done < <(find "$preal" -name .lake -prune -print0)
  [ -z "$(find "$preal" -name .lake -print -quit)" ] || die "a .lake under $pp could not be deleted"
  printf '%s\n' "$preal"
}

# The repository-relative path of PROJECT, a real path that tree printed: the
# project path with every symbolic link resolved, as the later phases see it
# (the audit container mounts only PROJECT, so an alias does not exist there).
canonical() {
  local change="$1" preal="$2" croot
  croot="$(cd "$change" && pwd -P)"
  if [ "$preal" = "$croot" ]; then printf '.\n'; return; fi
  case "$preal" in
    "$croot"/?*) printf '%s\n' "${preal#"$croot"/}" ;;
    *) die "project $preal is not inside the checkout $croot" ;;
  esac
}

# jq -e over the one JSON document in FILE: a stream of several, or none, is
# refused, so no check can be split across documents.
one_doc() {
  local file="$1" filter="$2"
  jq -e -s "length == 1 and (.[0] | $filter)" "$file" > /dev/null 2>&1
}

kernel() {
  local report="$1" code="$2"
  [ "$code" = 0 ] || die "the kernel check exited $code"
  one_doc "$report" '.kind == "lean4-kernel-check" and .kernel_check.source == "run"
         and .kernel_check.result == "pass" and .kernel_check.exit_code == 0
         and .kernel_check.reason == null
         and .inconclusive == [] and (.artifacts | type) == "object"' ||
    die "the kernel-check report does not say pass"
}

verdict() {
  local report="$1" code="$2" approvals="$3" missing
  [ "$code" = 0 ] || die "the check exited $code"
  one_doc "$report" '.result == "pass" and .kernel_check.result == "pass"
         and .violations == [] and .inconclusive == []
         and (.declarations | length) > 0
         and all(.declarations[]; .result == "pass")' ||
    die "the report does not say pass"
  [ -f "$approvals" ] || die "no approval record: nothing is approved, so nothing passes"
  one_doc "$approvals" '(.approved | type) == "object" and (.approved | length) > 0' ||
    die "the approval record approves nothing"
  missing="$(jq -r --slurpfile r "$report" '.approved | keys[] as $d
    | select([$r[0].declarations[] | select(.declaration == $d and .result == "pass")] | length != 1)
    | $d' "$approvals")" || die "the approval record cannot be read"
  [ -z "$missing" ] || die "approved declarations not reported as pass: $(printf '%s' "$missing" | tr '\n' ' ')"
}

cmd="${1:-}"
case "$cmd" in
  inputs) inputs ;;
  trusted) trusted "${2:?BASE}" "${3:?APPROVALS}" "${4:?ALLOW_LIST}" "${5:?DEST}" ;;
  place) place "${2:?CHANGE}" "${3:?PROJECT_PATH}" "${4:?ARTIFACT}" ;;
  tree) tree "${2:?CHANGE}" "${3:?PROJECT_PATH}" ;;
  canonical) canonical "${2:?CHANGE}" "${3:?PROJECT}" ;;
  kernel) kernel "${2:?REPORT}" "${3:?EXIT_CODE}" ;;
  verdict) verdict "${2:?REPORT}" "${3:?EXIT_CODE}" "${4:?APPROVALS}" ;;
  *) echo "usage: $0 inputs|trusted|place|tree|canonical|kernel|verdict ..." >&2; exit 3 ;;
esac
