# Run `make` to list targets.
.DEFAULT_GOAL := help

SERVICES := auth findings gateway policy scanning
GO_TEST  := go test -race -count=1

.PHONY: help up down logs build test test-unit test-integration lint fmt tidy

help: ## List targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  \033[36m%-17s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

up: ## Build and start the whole system in Docker, wait until the gateway answers
	docker compose up --build --detach --wait
	@echo "Gateway: http://localhost:8080"

down: ## Stop the system (keeps the database volume)
	docker compose down

logs: ## Follow logs of all services
	docker compose logs --follow

build: ## Build service binaries into bin/
	@for s in $(SERVICES); do go build -o bin/$$s ./cmd/$$s || exit 1; done

test: test-unit test-integration ## Run all tests

test-unit: ## Run unit tests
	$(GO_TEST) ./test/unit/...

test-integration: ## Run integration tests (needs Docker)
	$(GO_TEST) ./test/integration/...

lint: ## Check formatting and run linters
	golangci-lint fmt --diff
	golangci-lint run

fmt: ## Format Go code
	golangci-lint fmt

tidy: ## Tidy go.mod and go.sum
	go mod tidy
