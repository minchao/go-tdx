# The oapi-codegen version determines the generated code, so it is pinned.
# The linters run at whatever version is installed (actionlint: the latest).
OAPI_CODEGEN_VERSION := v2.9.0

.DEFAULT_GOAL := help

.PHONY: help spec generate lint lint-actions test test-integration

## help: print this help message
help:
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | column -t -s ':'

## spec: download and fix the TDX OpenAPI specifications
spec:
	go run ./spec

## generate: generate the client packages from the specifications
generate:
	OAPI_CODEGEN_VERSION=$(OAPI_CODEGEN_VERSION) go generate ./...

## lint: run golangci-lint
lint:
	golangci-lint run ./...

## lint-actions: lint the GitHub Actions workflows
lint-actions:
	go run github.com/rhysd/actionlint/cmd/actionlint@latest
	zizmor .github/workflows

## test: run unit tests
test:
	go test ./...

## test-integration: run integration tests against the TDX API
test-integration:
	go test -v -tags integration ./test/integration/...
