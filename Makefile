.DEFAULT_GOAL := help

BINARIES  := rhap rhapsode-server
PLATFORMS := darwin/arm64 darwin/amd64 linux/arm64 linux/amd64
SOURCES   := cmd internal scripts
DATA_DIR  := $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/rhapsode
URL       := http://127.0.0.1:7337
LABEL     := dev.rhapsode.server
SERVICE   := gui/$(shell id -u)/$(LABEL)
PLIST     := $(HOME)/Library/LaunchAgents/$(LABEL).plist

##@ General

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "; print "Usage: make <target>"} \
		/^##@ / {printf "\n%s\n", substr($$0, 5)} \
		/^[a-zA-Z0-9_-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

##@ Development

.PHONY: build
build: ## Build both binaries into the repository root
	go build -o . $(addprefix ./cmd/,$(BINARIES))

.PHONY: fmt
fmt: ## Format the Go source
	gofmt -w $(SOURCES)

.PHONY: clean
clean: ## Remove built binaries and keep the ledger
	rm -f $(BINARIES)

##@ Verification

.PHONY: check
check: lint test cross ## Run every check except the live agent test

.PHONY: lint
lint: ## Check formatting and run go vet
	@files=$$(gofmt -l $(SOURCES)); test -z "$$files" || { echo "Run make fmt:"; echo "$$files"; exit 1; }
	go vet ./...

.PHONY: test
test: ## Run the tests with the race detector
	go test -race ./...

.PHONY: test-live
test-live: ## Run the live agent handoff, which uses Claude and Codex accounts
	RHAP_LIVE_AGENTS=1 go test -v ./internal/cli -run '^TestLiveAgentHandoff$$' -count=1

.PHONY: cross
cross: $(addprefix cross-,$(subst /,-,$(PLATFORMS))) ## Check that macOS and Linux builds compile

.PHONY: $(addprefix cross-,$(subst /,-,$(PLATFORMS)))
$(addprefix cross-,$(subst /,-,$(PLATFORMS))): cross-%:
	CGO_ENABLED=0 GOOS=$(word 1,$(subst -, ,$*)) GOARCH=$(word 2,$(subst -, ,$*)) go build -o /dev/null ./cmd/rhap
	CGO_ENABLED=0 GOOS=$(word 1,$(subst -, ,$*)) GOARCH=$(word 2,$(subst -, ,$*)) go build -o /dev/null ./cmd/rhapsode-server

##@ Agent integrations

.PHONY: integrations
integrations: ## Connect Claude Code and Codex, keeping existing settings
	./scripts/install-integrations.sh

.PHONY: integrations-plan
integrations-plan: ## Show what integrations would change without writing
	./scripts/install-integrations.sh --dry-run

##@ Background server (macOS)

.PHONY: install
install: ## Install both binaries and start or restart the server
	./scripts/install-macos.sh

.PHONY: uninstall
uninstall: ## Stop the server and disable it at login, keeping the ledger
	-launchctl bootout $(SERVICE)
	rm -f "$(PLIST)"

.PHONY: status
status: ## Show the server process and connection
	@launchctl print $(SERVICE) 2>/dev/null | grep -E '^	(state|pid) =' || echo "$(LABEL) is not loaded"
	@rhap doctor

.PHONY: logs
logs: ## Follow the server log
	tail -f "$(DATA_DIR)/rhapsode.log"

.PHONY: score
score: ## Open the score view in a browser
	open $(URL)/
