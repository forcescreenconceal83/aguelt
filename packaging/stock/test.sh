#!/usr/bin/env bash
# 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
# Exercise the exact release file in a disposable card layout, without SDL or login.
set -euo pipefail
cd "$(dirname "$0")/../.."
(cd dist && sha256sum -c SHA256SUMS)
card=$(mktemp -d)
trap 'rm -rf -- "$card"' EXIT
apps="$card/SD 1/Roms/APPS"
launcher="$apps/Finambernic.sh"
data="$apps/finambernic"
program="$data/finambernic"
mkdir -p "$apps"
cp dist/Finambernic.sh "$launcher"
sh "$launcher" --install-only
test -s "$program"
# Git Bash cannot query the Linux executable bit on NTFS.
if [[ $(uname -s) == Linux ]]; then
    test -x "$program"
fi
cmp packaging/stock/Finambernic.png "$apps/Imgs/Finambernic.png"
if [[ $(uname -s) == Linux && $(uname -m) == aarch64 ]]; then
    test "$(sh "$launcher" --version)" = "Finambernic ${1:-dev}"
fi

# No writes on subsequent launches, including to a user's custom icon.
touch -t 202001011200 "$program"
stamp=$(stat -c %Y "$program")
echo custom > "$apps/Imgs/Finambernic.png"
sh "$launcher" --install-only
test "$(stat -c %Y "$program")" = "$stamp"
test "$(cat "$apps/Imgs/Finambernic.png")" = custom

# A partial download must not clobber the installed program or account data.
mkdir "$data/watchlists" "$data/pending-orders"
for path in accounts.json sound.json security.json watchlists/example pending-orders/example; do
    echo keep > "$data/$path"
done
cp "$program" "$card/expected"
echo old > "$program"
head -c 10000 dist/Finambernic.sh > "$launcher"
if sh "$launcher" --install-only 2>"$card/errors"; then
    echo 'Truncated update succeeded' >&2
    exit 1
fi
test "$(cat "$program")" = old
cp dist/Finambernic.sh "$launcher"
sh "$launcher" --install-only
cmp "$card/expected" "$program"
for path in accounts.json sound.json security.json watchlists/example pending-orders/example; do
    test "$(cat "$data/$path")" = keep
done
test -z "$(find "$apps" -name '.program.*' -o -name '.icon.*')"
echo 'Clean install, repeat launch, interrupted update and upgrade passed.'
