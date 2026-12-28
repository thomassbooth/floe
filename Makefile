# Build, install and check floe from source. Go stamps the version from
# git, so a build here reports the commit it was made from.

PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin

.PHONY: build install uninstall test test-short check bench fmt-check vet licenses licenses-check unit e2e snapshot changelog clean help

build: ## Build ./floe
	go build -trimpath -o floe ./cmd/floe

# install builds only when nothing is built yet, so "make && sudo make
# install" does not build as root.
install: ## Install floe into $(BINDIR), /usr/local/bin by default
	@test -f floe || $(MAKE) build
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 755 floe "$(DESTDIR)$(BINDIR)/floe"

uninstall: ## Remove floe from $(BINDIR)
	rm -f "$(DESTDIR)$(BINDIR)/floe"

test: ## Run every test: unit, architecture and end-to-end
	go test ./internal/... ./cmd/...
	$(MAKE) e2e

test-short: ## Run the tests, skipping the slower end-to-end ones
	go test -short ./...

check: fmt-check vet licenses-check unit e2e ## Run every check there is

# GO_FILES are the project's Go files. Like the go tool, they leave out
# directories whose names start with ".", such as agents' worktrees in
# .claude, which hold copies of the project at other commits.
GO_FILES = $$(find . -path './.*' -prune -o -name '*.go' -print)

fmt-check: ## Fail if any file is not gofmt-ed
	@test -z "$$(gofmt -l $(GO_FILES))" || { gofmt -l $(GO_FILES); exit 1; }

vet: ## Run go vet
	go vet ./...

licenses: ## Write THIRD_PARTY_LICENSES from the modules floe is built from
	go run ./internal/licenses

licenses-check: ## Fail if THIRD_PARTY_LICENSES is out of date
	go run ./internal/licenses -check

unit: ## Run the unit tests with the race detector
	go test -race ./internal/... ./cmd/...

# The end-to-end tests build floe themselves, so Go cannot tell when a cached
# result is out of date: -count=1 always runs them. They run in parallel and
# take about a minute on a fast machine. One with few cores can need more than
# go test's ten, so they get longer: a slow machine is no failure.
e2e: ## Run the end-to-end tests
	go test -count=1 -timeout 30m ./e2e/...

# BASE is what to compare with.
BASE ?= origin/main

bench: ## Compare the speed of this floe with BASE, origin/main by default
	sh scripts/bench.sh "$(BASE)"

snapshot: ## Build a release into dist/ without publishing it
	goreleaser release --snapshot --clean

changelog: ## Write CHANGELOG.md from the GitHub release notes (needs gh and jq)
	sh scripts/changelog.sh

clean: ## Remove build output
	rm -rf floe dist

help: ## List the targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{ printf "  %-14s %s\n", $$1, $$2 }'
