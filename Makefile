# The same targets run locally and in GitHub Actions.
# Needs Go, the .NET 11 SDK (for GitVersion) and git.

GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

# Every module in the repository; testdata fixtures are not modules of it.
MODULES := $(shell find . \( -name testdata -o -name node_modules -o -name '.?*' \) -prune -o -name go.mod -print | xargs -n1 dirname | sed 's|^\./||' | sort)

# Lint only what changed since this ref.
BASE ?= origin/main
LINT_FLAGS ?= --max-issues-per-linter=0 --max-same-issues=0

# GitVersion sends usage data unless told not to.
export DO_NOT_TRACK := 1

.DEFAULT_GOAL := ci
.PHONY: ci build vet test lint lint-new tidy update version release release-dry-run release-notes major

ci: build vet test

build:
	@set -e; for m in $(MODULES); do echo "==> build $$m"; (cd $$m && go build ./...); done

vet:
	@set -e; for m in $(MODULES); do echo "==> vet $$m"; (cd $$m && go vet ./...); done

test:
	@cd scripts && go test -count=1 major.go major_test.go
	@set -e; for m in $(MODULES); do echo "==> test $$m"; (cd $$m && go test -race -count=1 ./...); done

# Every issue in every module.  golangci-lint otherwise hides repeats and
# stops at 50 per linter.  It fails while any issue remains.
lint:
	@failed=; for m in $(MODULES); do echo "==> lint $$m"; \
		(cd $$m && $(GOLANGCI_LINT) run $(LINT_FLAGS) ./...) || failed="$$failed $$m"; \
	done; if [ -n "$$failed" ]; then echo "lint issues in:$$failed"; exit 1; fi

# Only the issues added since BASE, such as a branch's own.  On main itself
# there is nothing to compare, so it reports nothing.
lint-new:
	@$(MAKE) --no-print-directory lint LINT_FLAGS="--new-from-merge-base=$(BASE)"

# Upgrade every module's dependencies, including test dependencies, to their
# latest minor and patch releases.  Run make afterwards.
update:
	@failed=; for m in $(MODULES); do echo "==> update $$m"; \
		(cd $$m && GOWORK=off go get -u -t ./... && GOWORK=off go mod tidy) || failed="$$failed $$m"; \
	done; if [ -n "$$failed" ]; then echo "update failed in:$$failed"; exit 1; fi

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

# The CHANGELOG.md section of a release, by default the latest one.
release-notes: VERSION ?= $(shell git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null)
release-notes:
	@awk -v want="## $(VERSION:v%=%)" '/^## /{found = ($$0 == want); next} found' CHANGELOG.md

# Rename every module path for the next major version after the last release,
# or for TO=N.  Needed from 2.0.0; review and commit the result.
TO ?= $(shell git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null | sed 's/^v//; s/\..*//' | awk '{print $$1 + 1}')

major:
	@go run scripts/major.go -to $(TO)
