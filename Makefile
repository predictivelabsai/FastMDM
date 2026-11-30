# FastMDM developer commands. Run `make help` to list them.

VERSION  ?= $(shell awk '/^[[:space:]]*#/ || /^[[:space:]]*$$/ { next } { print; exit }' core/VERSION)
GOBIN    := $(shell go env GOPATH)/bin

.PHONY: help tools generate build test test-web vet fmt run-web docker-web smoke-web clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

tools: ## Install the templ CLI
	go install github.com/a-h/templ/cmd/templ@v0.3.1100

generate: ## Regenerate templ components (*.templ -> *_templ.go)
	cd web && $(GOBIN)/templ generate

build: generate ## Compile every module
	go build ./core/... ./web/...

test: ## Run all tests (memory store; no Postgres required)
	go test ./core/... ./web/...

test-web: ## HTTP tests for the web app
	go test ./web/...

vet: ## Static checks
	go vet ./core/... ./web/...

fmt: ## Format Go and templ files
	gofmt -w core web
	cd web && $(GOBIN)/templ fmt .

run-web: generate ## Run the web app on http://localhost:8080
	go run ./web

docker-web: ## Build the web Docker image
	docker build -f deploy/web.Dockerfile -t fastmdm:$(VERSION) .

smoke-web: ## Headless-Chrome walkthrough (needs Chrome). SHOTS=dir writes PNGs.
	cd web && FASTMDM_BROWSER_SMOKE=1 FASTMDM_SHOTS_DIR=$(SHOTS) go test -count=1 -run TestBrowserSmoke -v .

clean: ## Remove build output
	rm -rf dist shots
