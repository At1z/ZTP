# Toolbox for scripts/toolbox.sh: every tool the Makefile and the pre-commit Go hooks use,
# so the host needs only Docker.
FROM public.ecr.aws/docker/library/golang:1.27-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends make curl jq && rm -rf /var/lib/apt/lists/*

# Docker CLI with Compose and Buildx: talks to the host's Docker through the mounted socket.
COPY --from=public.ecr.aws/docker/library/docker:cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=public.ecr.aws/docker/library/docker:cli /usr/local/libexec/docker/cli-plugins /usr/local/libexec/docker/cli-plugins

# The linter version CI uses.
COPY --from=golangci/golangci-lint:v2.16.0 /usr/bin/golangci-lint /usr/local/bin/golangci-lint

# Runs as the host user (any uid): caches live in /cache (a Docker volume), open to that user.
RUN mkdir -m 0777 /cache && git config --system --add safe.directory '*'
ENV IACSCANNER_TOOLBOX=1 HOME=/cache/home GOMODCACHE=/cache/mod GOCACHE=/cache/build \
    GOLANGCI_LINT_CACHE=/cache/lint
