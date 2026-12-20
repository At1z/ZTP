#!/usr/bin/env bash
# Runs a command with the project's tools (Go, golangci-lint, make, curl, jq, Docker CLI with Compose)
# from a container, so the host needs only Docker. The Makefile and the pre-commit Go hooks use it.
#
#   scripts/toolbox.sh                 make check: lint, unit and integration tests, e2e
#   scripts/toolbox.sh go test ./...   any command, run in Projekt/
#   LOCAL=1 make test                  the tools installed on this computer instead
#
# The container uses the host's Docker through its socket, so test and e2e containers run next to it.
# It needs no host networking, so it works the same on Linux, macOS and Windows (Docker Desktop, WSL2):
# testcontainers reaches its containers through host.docker.internal, and e2e joins the stack's network.
# It mounts the repository at its host path, because paths in `docker run -v` of the e2e script are
# resolved by the host's Docker. On Linux it runs as the host user, so files it writes are yours (Docker
# Desktop maps file ownership itself). Go caches stay in the Docker volume iacscanner-toolbox-cache.
set -euo pipefail
project=$(cd "$(dirname "$0")/.." && pwd)
[ $# -gt 0 ] || set -- make check

if [ -n "${IACSCANNER_TOOLBOX:-}" ] || [ -n "${LOCAL:-}" ]; then
  cd "$project" && exec "$@"
fi

repo=$(git -C "$project" rev-parse --show-toplevel 2>/dev/null || echo "$project")
socket=${DOCKER_SOCKET:-/var/run/docker.sock}
docker build --quiet --tag iacscanner-toolbox --file "$project/scripts/toolbox.Dockerfile" "$project/scripts" >/dev/null

opts=()
[ -t 0 ] && [ -t 1 ] && opts+=(--interactive --tty)
if [ "$(uname -s)" = Linux ]; then
  opts+=(--user "$(id -u):$(id -g)" --group-add "$(stat -c %g "$socket")")
fi
exec docker run --rm "${opts[@]}" \
  --add-host host.docker.internal:host-gateway --env TESTCONTAINERS_HOST_OVERRIDE=host.docker.internal \
  --volume "$socket:/var/run/docker.sock" \
  --volume "$repo:$repo" --workdir "$project" \
  --volume iacscanner-toolbox-cache:/cache \
  --env E2E_PORT --env KEEP --env GATEWAY --env SCANNER_LOGIN --env SCANNER_PASSWORD \
  iacscanner-toolbox "$@"
