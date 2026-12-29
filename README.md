# Miruken
Core Miruken

    go get github.com/miruken-go/miruken/v2

## Build

GitHub Actions runs these same targets.  You need Go (see `go.mod`), the .NET 11
SDK for [GitVersion](https://gitversion.net) and git.

    make            # build, vet and test every module
    make lint       # lint changes since origin/main (BASE=ref to change)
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

    make release-dry-run    # rehearse in a temporary clone, from main
