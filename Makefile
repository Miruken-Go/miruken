# The same targets run locally and in GitHub Actions.
# Needs Go, the .NET 11 SDK (for GitVersion) and git.

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

# Every module in the repository; testdata fixtures are not modules of it.
MODULES := $(shell find . \( -name testdata -o -name node_modules -o -name '.?*' \) -prune -o -name go.mod -print | xargs -n1 dirname | sed 's|^\./||' | sort)

# Lint only what changed since this ref.
BASE ?= origin/main

# GitVersion sends usage data unless told not to.
export DO_NOT_TRACK := 1

.DEFAULT_GOAL := ci
.PHONY: ci build vet test lint tidy version release release-dry-run

ci: build vet test

build:
	@set -e; for m in $(MODULES); do echo "==> build $$m"; (cd $$m && go build ./...); done

vet:
	@set -e; for m in $(MODULES); do echo "==> vet $$m"; (cd $$m && go vet ./...); done

test:
	@set -e; for m in $(MODULES); do echo "==> test $$m"; (cd $$m && go test -race -count=1 ./...); done

lint:
	@set -e; for m in $(MODULES); do echo "==> lint $$m"; (cd $$m && $(GOLANGCI_LINT) run --new-from-merge-base=$(BASE) ./...); done

tidy:
	@set -e; for m in $(MODULES); do echo "==> tidy $$m"; (cd $$m && go mod tidy); done

version:
	@dotnet tool restore >/dev/null && dotnet gitversion --show-variable MajorMinorPatch

# Root is tagged first; the nested modules then require that version.
NESTED := $(filter-out .,$(MODULES))

release-dry-run:
	@scripts/release.sh . "$(NESTED)"

release:
	@PUSH=1 scripts/release.sh . "$(NESTED)"
