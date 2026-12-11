#!/usr/bin/env bash
# Whether a push or pull request touches the Lean check: lean/ or its
# workflows. Prints lean=true or lean=false, for GITHUB_OUTPUT.
#
# Lean check runs on every push, so that release.yml can require it for each
# commit it releases (a path filter would leave most commits with no run, which
# the release guard refuses); this decides whether the expensive jobs apply.
# A push to main is always true: release.yml releases a commit only if Lean
# check passed for it, so lean/ must be checked as it is at every main commit,
# not only where that push changed it (a later docs commit would otherwise
# release a lean/ an earlier commit broke).
# Whatever it cannot decide (an event other than push or pull_request, an
# unknown ref, a new branch, a commit that is not in the checkout, a failed
# diff) is true: the check runs rather than reporting green without evidence.
#
# Env: EVENT_NAME, REF (github.ref), BASE_SHA (the pull request's base, or the
# commit before the push), HEAD_SHA. Run in a checkout with both commits
# (fetch-depth: 0).
set -euo pipefail

decide() { printf 'lean=%s\n' "$1"; exit 0; }

case "${EVENT_NAME:-}" in
  push|pull_request) ;;
  *) decide true ;;
esac
case "${REF:-}" in
  ''|refs/heads/main) decide true ;;
esac
base="${BASE_SHA:-}"
head="${HEAD_SHA:-}"
[[ "$base" =~ ^[0-9a-f]{40}$ && ! "$base" =~ ^0+$ && "$head" =~ ^[0-9a-f]{40}$ ]] || decide true
git cat-file -e "$base^{commit}" 2> /dev/null || decide true
git cat-file -e "$head^{commit}" 2> /dev/null || decide true

changed="$(mktemp)"
trap 'rm -f "$changed"' EXIT
git diff --name-only --no-renames -z "$base" "$head" > "$changed" || decide true
while IFS= read -r -d '' path; do
  case "$path" in
    lean/*|.github/workflows/lean-check.yml|.github/workflows/lean-check-reusable.yml) decide true ;;
  esac
done < "$changed"
decide false
