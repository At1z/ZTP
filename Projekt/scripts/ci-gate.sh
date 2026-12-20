#!/usr/bin/env bash
# Scans Terraform files the way a CI pipeline would and waits for the quality gate.
#
#   scripts/ci-gate.sh <repository> <directory with .tf files>
#
# Env: GATEWAY (default http://localhost:8080), SCANNER_LOGIN, SCANNER_PASSWORD (a user with
# scans:create and gates:read, e.g. any registered analyst), IDEMPOTENCY_KEY (default: hash of the files,
# so a retried pipeline step does not scan twice), GATE_TIMEOUT seconds (default 60).
# Exit code: 0 PASS, 1 FAIL, 2 error or timeout.
set -euo pipefail

repository=${1:?usage: ci-gate.sh <repository> <directory>}
dir=${2:?usage: ci-gate.sh <repository> <directory>}
gateway=${GATEWAY:-http://localhost:8080}
timeout=${GATE_TIMEOUT:-60}
: "${SCANNER_LOGIN:?SCANNER_LOGIN is required}" "${SCANNER_PASSWORD:?SCANNER_PASSWORD is required}"

fail() { echo "ci-gate: $*" >&2; exit 2; }

token=$(curl -fsS "$gateway/auth/login" -H 'Content-Type: application/json' \
  -d "$(jq -n --arg l "$SCANNER_LOGIN" --arg p "$SCANNER_PASSWORD" '{login: $l, password: $p}')" |
  jq -er .access_token) || fail "login failed"

files=$(cd "$dir" && find . -name '*.tf' -type f | sed 's|^\./||' | sort |
  while read -r path; do jq -n --arg p "$path" --rawfile c "$path" '{path: $p, content: $c}'; done | jq -s .)
[ "$(jq length <<<"$files")" -gt 0 ] || fail "no .tf files in $dir"
key=${IDEMPOTENCY_KEY:-$(sha256sum <<<"$repository$files" | cut -c1-32)}

scan=$(curl -fsS "$gateway/scans" -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $key" -d "$(jq -n --arg r "$repository" --argjson f "$files" '{repository: $r, files: $f}')") ||
  fail "scan was rejected"
scan_id=$(jq -er .id <<<"$scan")
echo "scan $scan_id: $(jq '.violations | length' <<<"$scan") violation(s)"

deadline=$((SECONDS + timeout))
while :; do
  gate=$(curl -fsS "$gateway/gates/$scan_id" -H "Authorization: Bearer $token") || fail "gate request failed"
  verdict=$(jq -er .verdict <<<"$gate")
  [ "$verdict" != PENDING ] && break
  [ $SECONDS -ge $deadline ] && fail "gate still PENDING after ${timeout}s"
  sleep 1
done

echo "gate: $verdict"
jq -r '.reasons[] | "  - " + .' <<<"$gate"
[ "$verdict" = PASS ]
