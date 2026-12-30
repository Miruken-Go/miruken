#!/usr/bin/env bash
# Releases every module of this repository under one version.
#
#   scripts/release.sh LAYER...
#
# Each LAYER is a space separated list of module directories that may require
# modules of earlier layers.  A layer's requirements are moved to the new
# version before it is tagged.  Without PUSH=1 the release is rehearsed in a
# temporary clone and nothing changes.
set -euo pipefail

root=$(git rev-parse --show-toplevel)
cd "$root"

[[ -z "$(git status --porcelain)" ]] || { echo "release: commit or stash your changes first" >&2; exit 1; }

if [[ "${PUSH:-}" != 1 && -z "${REHEARSAL:-}" ]]; then
    clone=$(mktemp -d)
    trap 'rm -rf "$clone"' EXIT
    git clone -q "$root" "$clone/repo"
    git -C "$clone/repo" checkout -q -B main "$(git rev-parse HEAD)"
    echo "release: rehearsal, nothing will be pushed"
    (cd "$clone/repo" && REHEARSAL=1 scripts/release.sh "$@")
    exit
fi

branch=$(git branch --show-current)
[[ "$branch" == main ]] || { echo "release: run from main, not '$branch'" >&2; exit 1; }

last=$(git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null || true)
if [[ -n "$last" ]] && [[ -z "$(git log --format=%s "$last..HEAD" | grep -v '^release v' || true)" ]]; then
    echo "release: nothing to release since $last" >&2
    exit 1
fi

export DO_NOT_TRACK=1
dotnet tool restore >/dev/null
version="v$(dotnet gitversion --show-variable MajorMinorPatch)"
! git rev-parse -q --verify "refs/tags/$version" >/dev/null || { echo "release: $version already exists" >&2; exit 1; }
echo "release: $version"

# From 2.0.0 Go requires the major version at the end of every module path, and
# forbids it before then.
major=${version#v}
major=${major%%.*}
suffix=""
(( major < 2 )) || suffix="/v$major"
while IFS= read -r mod; do
    path=$(sed -n 's/^module[[:space:]]*//p' "$mod")
    actual=$(grep -oE '/v([2-9]|[1-9][0-9]+)$' <<<"$path" || true)
    if [[ "$actual" != "$suffix" ]]; then
        echo "release: $version does not match module path $path in $mod" >&2
        if [[ -n "$suffix" ]]; then
            echo "release: run 'make major', review and commit, then release" >&2
        else
            echo "release: the paths are ahead; commit with '+semver: major'" >&2
        fi
        exit 1
    fi
done < <(find . -name go.mod -not -path '*/testdata/*' -not -path '*/node_modules/*' -not -path '*/.*')

# Give the changes listed since the last release their version.
if grep -qx '## Unreleased' CHANGELOG.md 2>/dev/null; then
    sed "s/^## Unreleased$/## ${version#v}/" CHANGELOG.md >CHANGELOG.tmp
    mv CHANGELOG.tmp CHANGELOG.md
    git commit -qm "release $version: title its changelog" CHANGELOG.md
    echo "release: notes"
    make -s release-notes VERSION="$version"
else
    echo "release: CHANGELOG.md has no 'Unreleased' section" >&2
fi

# Resolve modules of this repository from the local tags, which are not pushed
# yet.  A throwaway module cache keeps them out of the real one.
repo=$(sed -n 's/^module \(github\.com\/[^/]*\/[^/]*\).*/\1/p' "$(find . -name go.mod -not -path '*/testdata/*' | sort | head -1)")
cache=$(mktemp -d)
trap 'GOMODCACHE="$cache" go clean -modcache; rm -rf "$cache"' EXIT
fetch() {
    GOWORK=off GOMODCACHE="$cache" GOPROXY=https://proxy.golang.org,direct \
    GONOPROXY="$repo" GONOSUMDB="$repo" GOFLAGS=-mod=mod \
    GIT_ALLOW_PROTOCOL=file:https:ssh \
    GIT_CONFIG_COUNT=1 \
    GIT_CONFIG_KEY_0="url.file://$root/.git.insteadOf" \
    GIT_CONFIG_VALUE_0="https://$repo" \
    "$@"
}

tags=()
for layer in "$@"; do
    for dir in $layer; do
        requires=$(cd "$dir" && go mod edit -json | grep -o "\"Path\": \"$repo[^\"]*\"" | cut -d'"' -f4 | tail -n +2 || true)
        [[ -n "$requires" && "${#tags[@]}" -gt 0 ]] || continue
        for path in $requires; do
            (cd "$dir" && fetch go mod edit -require="$path@$version")
        done
        echo "release: $dir requires $version"
        (cd "$dir" && fetch go mod tidy)
    done
    if [[ -n "$(git status --porcelain)" ]]; then
        git commit -qam "release $version: require it in dependent modules"
    fi
    for dir in $layer; do
        tag="$version"
        [[ "$dir" == . ]] || tag="$dir/$version"
        git tag "$tag"
        tags+=("$tag")
    done
done

printf 'release: tagged %s\n' "${tags[@]}"

if [[ "${PUSH:-}" == 1 ]]; then
    git push --atomic origin HEAD:main "${tags[@]}"
fi
