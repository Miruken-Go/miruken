# Miruken
Core Miruken

    go get github.com/miruken-go/miruken/v2

## Cancellation

Supply a `context.Context` to a call, and any handler or provider it reaches can
ask for it.  Without one they get `context.Background()`.

```go
h := miruken.BuildUp(handler, provides.With(ctx))
_, err := api.Post(h, order)

func (o *Orders) Place(_ *handles.It, order PlaceOrder, ctx context.Context) error
```

HTTP handlers already receive the request's context.  Cancelling also aborts a
routed HTTP request and stops a sequential batch.  Don't take a context in the
constructor of a singleton, which would keep the first caller's.

## Common tasks

| Task | Where | Command |
|---|---|---|
| Build and test miruken changes | miruken | `make` |
| See every lint issue | miruken | `make lint` |
| Lint only your branch's changes | miruken | `make lint-new` |
| Build and test the demo against local miruken | demo.microservice | `make MIRUKEN=local` |
| Build and test the demo against published miruken | demo.microservice | `make` |
| Release miruken | miruken | push to `main`, then `gh workflow run release --ref main` |
| Move the demo to a miruken release | demo.microservice | `make update-miruken TO=vX.Y.Z` |
| Release the demo | demo.microservice | push to `main`, then `gh workflow run release --ref main` |
| Upgrade all dependencies of every module | either | `make update`, then `make` |
| Note a change for the next release | miruken | add it under `## Unreleased` in `CHANGELOG.md` |
| Print a release's notes | miruken | `make release-notes VERSION=vX.Y.Z` |
| Rehearse a release | either | `make release-dry-run` |

- **Version:** a release is a patch unless a commit since the last one says
  `+semver: minor` or `+semver: major`.  `make version` shows what it will be.
- **`MIRUKEN=local`** uses the `go.work` in the folder holding both
  repositories.  That file is not in git; it lists every module of both.
- **Updating miruken:** within a major version this is an ordinary Go update,
  and Dependabot opens pull requests for it.  A new major version changes every
  import path: `update-miruken` rewrites them, Dependabot does not.
- **`make release-dry-run`** clones the current commit into a temporary folder,
  works out the version, moves module requirements to it, commits and tags
  there, then deletes the folder.  Nothing is pushed.  It needs everything
  committed, and it does not build, test, build images or create a GitHub
  release.
- **After a release**, don't ask for a version before its tag exists: the Go
  proxy remembers "not found" for up to 30 minutes.

## Quality checks

| Command | What it does |
|---|---|
| `make lint` | Static analysis of every module |
| `make vuln` | Known vulnerabilities in what the code uses |
| `make apicheck` | Public API changes since the last release |
| `make fuzz` | Searches for input which makes a decoder panic |
| `make cover` | Statement coverage |

CI runs the first three on every push, and vulnerability checks and fuzzing
weekly.  `make test` also limits the allocations of the main dispatch paths.

Tests and reviews only cover what they try.  Before a release, maintainers who
use [Claude Code](https://claude.com/claude-code) can also hunt for races,
stale caches and late calls with the `bughunt` skill, which reports only what a
new test reproduces:

    /bughunt                      # what changed since the last release
    /bughunt security             # one package
    /bughunt api/route.go, with a reviewer agent

It is a personal skill, installed in `~/.claude/skills/bughunt`, and is not
part of this repository.

## Build

GitHub Actions runs these same targets.  You need Go (see `go.mod`), the .NET 11
SDK for [GitVersion](https://gitversion.net) and git.

    make            # build, vet and test every module
    make lint       # every lint issue in every module
    make lint-new   # only issues added since origin/main (BASE=ref to change)
    make version    # the version the next release would get

## Versioning

All modules share one version.  It is the last `vX.Y.Z` tag raised by the
commits since then: a patch by default, or what a commit message asks for.

    +semver: minor
    +semver: major
    +semver: none

`+semver: major` on a 0.x version gives 1.0.0.  From 2.0.0 Go requires the major
version in every module path, so before such a release:

    make major              # rename paths and imports, e.g. to /v2
    git commit -am "move to v2 +semver: major"

The release refuses to tag a version that doesn't match the module paths.

## Release

Run the `release` workflow on `main` from the GitHub Actions page.  It tags the
root module, moves the nested modules to that version, tags them and publishes a
GitHub release.

    gh workflow run release --ref main    # the same, from the command line
    gh run watch                          # follow it
    make release-dry-run                  # rehearse, nothing is pushed

### Release notes

As you work, add each notable change to `CHANGELOG.md` under this heading, in
the commit that makes it:

    ## Unreleased

If the last release took that heading, start a new one above it.  Releasing
then needs nothing more:

1. The release replaces `Unreleased` with the version and commits it.
2. It publishes that section as the GitHub release notes, followed by the list
   GitHub generates.

Without an `Unreleased` section the release still runs, warns you, and has only
the generated list.  `make release-dry-run` prints the notes it would publish.

To correct published notes, edit `CHANGELOG.md`, commit it, and run:

    make release-notes VERSION=vX.Y.Z | gh release edit vX.Y.Z --notes-file -

This replaces the generated list too.
