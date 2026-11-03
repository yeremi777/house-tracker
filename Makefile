BIN    := tracker
# caffeinate keeps a Mac awake while the tracker runs; other systems run it as is.
AWAKE  := $(if $(shell command -v caffeinate),caffeinate -i,)
LIMITS := $(if $(LIMIT),--limit $(LIMIT),)

.DEFAULT_GOAL := help
.PHONY: help setup build pair run test

help: ## List the commands
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  make %-8s %s\n", $$1, $$2}'

setup: ## Create .env from .env.example when it is missing
	@if [ -f .env ]; then echo ".env exists"; else cp .env.example .env && echo "created .env: fill in the keys"; fi

build: ## Build ./tracker
	go build -o $(BIN) ./cmd/tracker

pair: build ## Link WhatsApp: make pair NUMBER=08xxxxxxxxxx
	@[ -n "$(NUMBER)" ] || { echo "usage: make pair NUMBER=08xxxxxxxxxx"; exit 1; }
	./$(BIN) pair $(NUMBER)

run: build ## Start the tracker until Ctrl+C; a cheaper run: make run LIMIT=facebook=10,threads=10
	@[ -f .env ] || { echo ".env is missing: run make setup and fill in the keys"; exit 1; }
	set -a; . ./.env; set +a; $(AWAKE) ./$(BIN) run $(LIMITS)

test: ## Run vet and the tests
	go vet ./...
	go test ./...
