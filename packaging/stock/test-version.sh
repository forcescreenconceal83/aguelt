#!/usr/bin/env bash
set -euo pipefail
script=$(cd "$(dirname "$0")" && pwd)/release-version.sh
repo=$(mktemp -d)
trap 'rm -rf -- "$repo"' EXIT
cd "$repo"
git init -q -b master
git config user.name 'Release test'
git config user.email 'test@example.invalid'

expect() {
    local got
    got=$(bash "$script" "$1")
    [[ $got == "$2" ]] || { echo "Expected $2, got $got" >&2; exit 1; }
}

git commit -qm initial --allow-empty
expect 1.1 1.1.0
git tag -a v1.0.0 -m initial
git commit -qm update --allow-empty
git tag v1.1.5-rc.1
git tag v2.0.0-beta
expect 1.1 1.1.0
git tag v1.1.0
expect 1.1 1.1.0
git commit -qm patch --allow-empty
expect 1.1 1.1.1
expect 1.2 1.2.0
git tag v1.1.9
git commit -qm tenth --allow-empty
git tag -a v1.1.10 -m tenth
expect 1.1 1.1.10
git commit -qm next --allow-empty
expect 1.1 1.1.11
if bash "$script" 1.0 2>/dev/null; then exit 1; fi
git checkout -q --detach v1.1.0
expect 1.1 dev
echo 'Release version checks passed.'
