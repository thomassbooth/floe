# Build, install and check floe from source. Go stamps the version from
# git, so a build here reports the commit it was made from.

PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin

.PHONY: build install uninstall test test-short check checks specs bench drive fmt-check vet licenses licenses-check diagram tests unit e2e snapshot changelog clean help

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
	@$(MAKE) tests RACE=

test-short: ## Run the tests, skipping the slower end-to-end ones
	go test -short ./...

# HALF is half the cores. A check keeps to about that many, and gives way to
# whatever else the machine does, so that work can go on beside it. Go runs as
# many programs at once as -p says, and each uses up to GOMAXPROCS cores.
HALF := $(shell n=$$(getconf _NPROCESSORS_ONLN); echo $$(((n + 1) / 2)))

check: ## Run every check there is, on about half the cores
	@GOFLAGS="$$GOFLAGS -p=$$((($(HALF) + 1) / 2))" GOMAXPROCS=2 nice -n 15 $(MAKE) checks

checks: fmt-check vet licenses-check tests

specs: ## Check the TLA+ models in specs/ (needs Java and tla2tools.jar)
	sh scripts/specs.sh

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

diagram: ## Write the layers into ARCHITECTURE.md from the rules in internal/archtest
	FLOE_WRITE_DIAGRAM=1 go test -count=1 -run TestTheDiagramShowsTheRules ./internal/archtest

# tests runs the unit and the end-to-end tests side by side. The end-to-end
# tests that measure a delay or watch an animation run before the others, with
# nothing beside them: the unit tests wait for the file ALONE, which says that
# those are over.
tests:
	@alone=$$(mktemp -u "$${TMPDIR:-/tmp}/floe-alone.XXXXXX"); \
	$(MAKE) -j2 unit e2e ALONE="$$alone"; code=$$?; rm -f "$$alone"; exit $$code

# RACE is empty for a run without the race detector.
RACE ?= -race

unit: ## Run the unit tests with the race detector
	@while [ -n "$(ALONE)" ] && [ ! -e "$(ALONE)" ]; do sleep 0.1; done
	go test $(RACE) ./internal/... ./cmd/...

# E2E_PARALLEL is how many end-to-end tests run at once. More are faster on a
# machine that does nothing else, as in make check E2E_PARALLEL=36 with 18
# cores, but with other work beside them more tests run into their time limits.
E2E_PARALLEL ?= $(HALF)

# The end-to-end tests build floe themselves, so Go cannot tell when a cached
# result is out of date: -count=1 always runs them. They take well under a
# minute on a fast machine. One with few cores can need more than go test's
# ten, so they get longer: a slow machine is no failure.
e2e: ## Run the end-to-end tests
	@code=0; FLOE_E2E_ALONE_OVER="$(ALONE)" go test -count=1 -timeout 30m -parallel $(E2E_PARALLEL) ./e2e/... || code=$$?; \
	[ -z "$(ALONE)" ] || : > "$(ALONE)"; exit $$code

# BASE is what to compare with.
BASE ?= origin/main

bench: ## Compare the speed of this floe with BASE, origin/main by default
	sh scripts/bench.sh "$(BASE)"

# ARGS are the steps, as in make drive ARGS="ctrl+b %". Without any it lists them.
drive: ## Press keys in a floe built from here, apart from yours, and print its screen
	@go run ./internal/drive/cmd $(or $(ARGS),-h)

snapshot: ## Build a release into dist/ without publishing it
	goreleaser release --snapshot --clean

changelog: ## Write CHANGELOG.md from the GitHub release notes (needs gh and jq)
	sh scripts/changelog.sh

clean: ## Remove build output
	rm -rf floe dist

help: ## List the targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{ printf "  %-14s %s\n", $$1, $$2 }'
