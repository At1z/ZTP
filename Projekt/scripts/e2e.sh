#!/usr/bin/env bash
# Checks the whole system in Docker the way it is used: a fresh stack on an empty database, a CI user,
# the quality gate on insecure Terraform (FAIL) and on the fix (PASS), then the whole Bruno collection.
#
#   scripts/e2e.sh        (make e2e)
#
# Runs as its own compose project on its own port, so a system started with `make up` is not touched.
# Env: E2E_PORT (default 18080), KEEP=1 leaves the stack running for a look afterwards.
# Needs Docker, curl and jq. Exit code 0 when every step passes.
set -euo pipefail
cd "$(dirname "$0")/.."

export COMPOSE_PROJECT_NAME=iacscanner-e2e
export GATEWAY_PORT=${E2E_PORT:-18080}
export GATEWAY=http://localhost:$GATEWAY_PORT
network=${COMPOSE_PROJECT_NAME}_default
# In the toolbox container (scripts/toolbox.sh) localhost is the container itself: it joins the stack's
# network and talks to the gateway by name, the same on Linux, macOS and Windows.
in_toolbox=${IACSCANNER_TOOLBOX:-}

step() { printf '\n\033[1m== %s\033[0m\n' "$*"; }
cleanup() {
  [ -z "$in_toolbox" ] || docker network disconnect "$network" "$(hostname)" >/dev/null 2>&1 || true
  if [ "${KEEP:-}" = 1 ]; then
    echo "stack left running on $GATEWAY (stop: COMPOSE_PROJECT_NAME=$COMPOSE_PROJECT_NAME docker compose down -v)"
  else
    docker compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

step "Fresh system on $GATEWAY"
docker compose down --volumes --remove-orphans >/dev/null 2>&1 || true
docker compose up --build --detach --wait
if [ -n "$in_toolbox" ]; then
  docker network connect "$network" "$(hostname)"
  GATEWAY=http://gateway:8080
fi

step "CI user with role ci"
scripts/create-user.sh ci-bot ci-bot-password ci
export SCANNER_LOGIN=ci-bot SCANNER_PASSWORD=ci-bot-password

step "Insecure Terraform fails the gate"
code=0
scripts/ci-gate.sh e2e/infra examples/insecure || code=$?
[ "$code" -eq 1 ] || { echo "e2e: want FAIL verdict (exit 1), got exit $code" >&2; exit 1; }

step "Fixed Terraform passes the gate"
scripts/ci-gate.sh e2e/infra examples/secure

step "Bruno collection"
docker run --rm --network "$network" -v "$PWD/bruno":/c -w /c node:22-alpine \
  npx -y @usebruno/cli run --env local --env-var "baseUrl=http://gateway:8080"

step "e2e passed"
