---
format: https://specscore.org/scenario-specification
---

# Rehearse: missing-command-inconclusive

**Status:** pending
**Verifies:** cli/rehearse/run#ac:missing-command-inconclusive (REQ: bash-block)

Scenario source: [../README.md](../README.md) → `### AC: missing-command-inconclusive`.

Given a scenario whose bash step calls a command that is not on PATH, and a copy of it that declares `**Expect:** fail`, when I run `specscore rehearse run` on each, then each command exits non-zero and reports the scenario `inconclusive`, with a detail naming the missing command.

```bash
#!/usr/bin/env bash
# Rehearse: cli/rehearse/run#ac:missing-command-inconclusive
# Requires: specscore on PATH (override with $SPECSCORE).
set -euo pipefail

SPECSCORE="${SPECSCORE:-specscore}"
workdir="$(mktemp -d)"
trap 'rm -rf "$workdir"' EXIT
cd "$workdir"

# Given two scenarios whose bash step calls a command that does not exist —
# the second declares **Expect:** fail, which must not turn it into a pass
# (the inner fence is assembled via $fence so this file stays parseable).
fence='```'
for expect in "" "**Expect:** fail"; do
  name="needs-tool${expect:+-expect-fail}.md"
  cat > "$name" <<MD
# Rehearse: needs-tool fixture

**Status:** pending
**Verifies:** demo/fixture#ac:needs-tool
${expect}

${fence}bash
rehearse-no-such-tool --version
${fence}
MD

  # When I run `specscore rehearse run <that-file>`
  set +e
  out="$("$SPECSCORE" rehearse run "$name" 2>&1)"
  exit_code=$?
  set -e

  # Then the command exits non-zero
  [ "$exit_code" -ne 0 ] || { echo "FAIL: $name: exit code 0, want non-zero; output: $out"; exit 1; }

  # And the scenario is reported `inconclusive`
  printf '%s\n' "$out" | grep -qE "^inconclusive[[:space:]]+.*${name//./\\.}" \
    || { echo "FAIL: $name: report does not mark the scenario inconclusive: $out"; exit 1; }

  # And its detail names the missing command
  printf '%s\n' "$out" | grep -q '"rehearse-no-such-tool"' \
    || { echo "FAIL: $name: no detail naming the missing command: $out"; exit 1; }
done

echo "PASS: missing-command-inconclusive"
```

---
*This document follows the https://specscore.org/scenario-specification*
