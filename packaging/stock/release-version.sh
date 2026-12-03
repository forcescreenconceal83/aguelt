#!/usr/bin/env bash
# 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
# Run in a full checkout with tags. Print the version used by both the
# ARM64 build and the publisher. "dev" means test without publishing.
set -euo pipefail
series=${1:?expected a release series such as 1.1}
number='(0|[1-9][0-9]*)'
[[ $series =~ ^$number\.$number$ ]] || { echo "Invalid release series" >&2; exit 1; }

tags=$(git tag --list 'v*' --sort=-version:refname)
while read -r tag; do
    [[ $tag =~ ^v$number\.$number\.$number$ ]] || continue
    version=${tag#v}
    if [[ $(git rev-parse "$tag^{commit}") == "$(git rev-parse HEAD)" ]]; then
        # A retry may need to finish publishing a tag that already exists.
        echo "$version"
    elif git merge-base --is-ancestor HEAD "$tag"; then
        # Never turn an old run into a new release after a newer push shipped.
        echo dev
    elif ! git merge-base --is-ancestor "$tag" HEAD; then
        echo "Latest release $tag is outside this branch's history" >&2
        exit 1
    elif [[ ${version%.*} == "$series" ]]; then
        echo "$series.$(( ${version##*.} + 1 ))"
    elif [[ $(printf '%s\n' "${version%.*}" "$series" | sort -V | tail -1) == "$series" ]]; then
        echo "$series.0"
    else
        echo "Release series $series precedes $tag" >&2
        exit 1
    fi
    exit 0
done <<< "$tags"
echo "$series.0"
