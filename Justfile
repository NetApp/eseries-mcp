#!/usr/bin/env just --justfile
# © 2026 NetApp Inc., and its contributors


VERSION      := `date +%Y.%m.%d | cut -c 3-`
COMMIT       := if env_var_or_default("BUILD_COMMIT", "") != "" { env_var("BUILD_COMMIT") } else { `git rev-parse --short HEAD 2>/dev/null || echo HEAD` }
BUILD_DATE   := `date +%FT%T%z`
GOARCH       := "amd64"
GOOS         := `go env GOOS`
BINARY_NAME  := "eseries-mcp"
DOCKER_TAG   := "eseries-mcp:latest"

# Automatically loads .env if it exists; no error if missing
set dotenv-load := true
# Specify a custom path (like your GO_ENV)
set dotenv-path := ".go.env"

license-check:
    @go run github.com/frapposelli/wwhrd@latest check -q -t

@_lint-impl target:
    cd {{target}} && go mod tidy -diff || { echo "ERROR: {{target}}/go.mod is not tidy (see diff above) -- run 'just tidy'"; exit 1; }
    cd {{target}} && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0 run ./...
    cd {{target}} && go run golang.org/x/tools/go/analysis/passes/modernize/cmd/modernize@latest $(go list ./... | grep -v /third_party/)
    cd {{target}} && go run golang.org/x/vuln/cmd/govulncheck@latest -test ./...

@lint:
    just _lint-impl .
    just _lint-impl integration

@tidy:
    go mod tidy
    cd integration && go mod tidy

@test:
    go test ./...
    cd integration && CHECK_TOOLS=0 ESERIES_RUN_E2E=0 ESERIES_RUN_EXAMPLES=0 ESERIES_RUN_HARDWARE_EXAMPLES=0 go test ./...

docs:
    mkdocs serve

checks: license-check lint test

build: lint ## Build the E-Series MCP server binary with development checks
	@echo "Building E-Series MCP server..."
	@GOOS={{GOOS}} GOARCH={{GOARCH}} CGO_ENABLED=0 go build -trimpath -ldflags="-X 'github.com/netapp/eseries-mcp/version.VERSION={{VERSION}}' -X 'github.com/netapp/eseries-mcp/version.Commit={{COMMIT}}' -X 'github.com/netapp/eseries-mcp/version.BuildDate={{BUILD_DATE}}'" -o {{BINARY_NAME}} .
	@echo "✅ Build complete: {{BINARY_NAME}}"

docker-build: ## Build Docker image (use DOCKER_TAG to customize tag, e.g., just docker-build DOCKER_TAG=eseries-mcp:dev)
	@echo "Building Docker image..."
	@docker build --platform linux/amd64 --build-arg GO_VERSION="${GO_VERSION}" --build-arg VERSION={{quote(VERSION)}} --build-arg COMMIT={{quote(COMMIT)}} -t {{quote(DOCKER_TAG)}} .
	@echo "✅ Docker image built: {{DOCKER_TAG}}"

ci-preflight: ## Validate live-test configuration without connecting to anything
    cd integration && CHECK_TOOLS=1 go test -count=1 -run='^$' ./test

ci: ## Run the explicitly configured live integration tests
    #!/usr/bin/env bash
    set -euo pipefail
    export CHECK_TOOLS=1
    cd integration
    go test -count=1 -v -timeout 15m ./test

e2e: ## Run the opt-in read-only targeting scenario against a local candidate
    #!/usr/bin/env bash
    set -euo pipefail
    config="${ESERIES_E2E_CONFIG-$PWD/eseries-e2e.local.json}"
    if [[ -z "$config" ]]; then
      echo "Set ESERIES_E2E_CONFIG to your private E2E configuration." >&2
      exit 1
    fi
    if [[ "$config" != /* ]]; then
      config="$PWD/$config"
    fi
    cd integration
    ESERIES_RUN_E2E=1 ESERIES_E2E_CONFIG="$config" GOPROXY=off \
      go test -mod=readonly -count=1 -v -timeout 4m -run '^TestLiveTargetingE2E$' ./e2e

e2e-examples example="": ## Run the published prompts against a real model and disposable simulated arrays
    #!/usr/bin/env bash
    set -euo pipefail
    config="${ESERIES_E2E_CONFIG-$PWD/eseries-e2e.local.json}"
    if [[ -z "$config" ]]; then
      echo "Set ESERIES_E2E_CONFIG to your private model settings." >&2
      exit 1
    fi
    if [[ "$config" != /* ]]; then
      config="$PWD/$config"
    fi
    cd integration
    ESERIES_RUN_EXAMPLES=1 ESERIES_E2E_CONFIG="$config" ESERIES_EXAMPLE_CASE={{quote(example)}} GOPROXY=off \
      go test -mod=readonly -count=1 -v -timeout 22m -run '^TestLivePublishedExamplesE2E$' ./e2e

e2e-examples-hardware example="": ## Run published prompts against one explicitly configured test array
    #!/usr/bin/env bash
    set -euo pipefail
    config="${ESERIES_HARDWARE_E2E_CONFIG:-}"
    if [[ -z "$config" ]]; then
      echo "Set ESERIES_HARDWARE_E2E_CONFIG to private hardware example settings." >&2
      exit 1
    fi
    if [[ "$config" != /* ]]; then
      config="$PWD/$config"
    fi
    cd integration
    ESERIES_RUN_HARDWARE_EXAMPLES=1 ESERIES_HARDWARE_E2E_CONFIG="$config" ESERIES_EXAMPLE_CASE={{quote(example)}} GOPROXY=off \
      go test -mod=readonly -count=1 -v -timeout 16m -run '^TestLiveHardwarePublishedExamplesE2E$' ./e2e