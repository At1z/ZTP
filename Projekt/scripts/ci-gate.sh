#!/usr/bin/env bash
# Scans Terraform files the way a CI pipeline would and waits for the quality gate.
#
#   scripts/ci-gate.sh <repository> <directory with .tf files>
#
# Env: GATEWAY (default http://localhost:8080), SCANNER_LOGIN, SCANNER_PASSWORD (a user with
# scans:create and gates:read, e.g. role ci from scripts/create-user.sh), GATE_TIMEOUT seconds (default 60),
# IDEMPOTENCY_KEY (default: hash of the repository, the files, the commit and the pipeline run, so a retried
# request does not scan twice, but a later commit or a re-run of the pipeline scans again).
# Skips .terraform/ (modules downloaded by terraform init are not the repository's code).
# The request body is limited to 1 MiB of JSON. A gate answer of 502/503/504 or no connection is retried
# like PENDING until GATE_TIMEOUT.
# Exit code: 0 PASS, 1 FAIL, 2 error or timeout. Only a FAIL verdict gives 1.
set -euo pipefail
trap 'exit 2' ERR # any failing command is an error, never a FAIL verdict

repository=${1:?usage: ci-gate.sh <repository> <directory>}
dir=${2:?usage: ci-gate.sh <repository> <directory>}
gateway=${GATEWAY:-http://localhost:8080}
timeout=${GATE_TIMEOUT:-60}
: "${SCANNER_LOGIN:?SCANNER_LOGIN is required}" "${SCANNER_PASSWORD:?SCANNER_PASSWORD is required}"

fail() {
  echo "ci-gate: $*" >&2
  exit 2
}

[ -d "$dir" ] || fail "no directory $dir"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

token=$(curl -fsS "$gateway/auth/login" -H 'Content-Type: application/json' \
  -d "$(jq -n --arg l "$SCANNER_LOGIN" --arg p "$SCANNER_PASSWORD" '{login: $l, password: $p}')" |
  jq -er .access_token) || fail "login failed"

# File contents go through files and stdin, never command-line arguments (128 KiB limit per argument).
(cd "$dir" && find . -name .terraform -prune -o -name '*.tf' -type f -print | sed 's|^\./||' | sort |
  while read -r path; do jq -n --arg p "$path" --rawfile c "$path" '{path: $p, content: $c}'; done) |
  jq -s . >"$work/files.json" || fail "cannot read .tf files in $dir"
[ "$(jq length "$work/files.json")" -gt 0 ] || fail "no .tf files in $dir"
jq -n --arg r "$repository" --slurpfile f "$work/files.json" '{repository: $r, files: $f[0]}' >"$work/body.json"

# A re-run must scan again: replaying an old scan would give a superseded scan, which fails the gate.
run=${GITHUB_SHA:-$(git -C "$dir" rev-parse HEAD 2>/dev/null || echo local)}:${GITHUB_RUN_ID:-$(date +%s%N)}:${GITHUB_RUN_ATTEMPT:-1}
key=${IDEMPOTENCY_KEY:-$({ echo "$run"; cat "$work/body.json"; } | sha256sum | cut -c1-32)}

curl -fsS "$gateway/scans" -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $key" --data-binary "@$work/body.json" >"$work/scan.json" || fail "scan was rejected"
scan_id=$(jq -er .id "$work/scan.json") || fail "scan answer has no id"
echo "scan $scan_id: $(jq '.violations | length' "$work/scan.json") violation(s)"

deadline=$((SECONDS + timeout))
while :; do
  # A temporary error (module starting or restarting) is retried like PENDING; other errors stop at once.
  status=$(curl -sS -o "$work/gate.json" -w '%{http_code}' "$gateway/gates/$scan_id" \
    -H "Authorization: Bearer $token") || status=000
  case $status in
    200) verdict=$(jq -er .verdict "$work/gate.json") || fail "gate answer has no verdict" ;;
    000 | 502 | 503 | 504) verdict=PENDING ;;
    *) fail "gate request failed with status $status: $(cat "$work/gate.json")" ;;
  esac
  [ "$verdict" != PENDING ] && break
  [ $SECONDS -lt $deadline ] || fail "gate still PENDING after ${timeout}s"
  sleep 1
done

echo "gate: $verdict"
jq -r '.reasons[] | "  - " + .' "$work/gate.json"
case $verdict in
  PASS) exit 0 ;;
  FAIL) exit 1 ;;
  *) fail "unknown verdict $verdict" ;;
esac
