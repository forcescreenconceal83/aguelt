#!/usr/bin/env bash
# 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
# Run from any directory with bash, Go and GNU coreutils (including Git Bash).
set -euo pipefail
cd "$(dirname "$0")/../.."
version=${1:-dev}
if [[ $version != dev && ! $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
    echo 'Expected a version like 1.0.0' >&2
    exit 1
fi

mkdir -p dist
work=$(mktemp -d dist/.build.XXXXXX)
trap 'rm -f "$work/program" "$work/Finambernic.sh"; rmdir "$work"' EXIT
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false \
    -ldflags="-s -w -X main.version=$version" -o "$work/program" ./src/cmd/finambernic

template=packaging/stock/launcher.sh.in
icon=packaging/stock/Finambernic.png
program_sha=$(sha256sum < "$work/program" | cut -c 1-64)
icon_sha=$(sha256sum < "$icon" | cut -c 1-64)
icon_data=$(base64 -w 0 < "$icon")
first_line=$(( $(wc -l < "$template") + 1 ))
{
    sed -e "s/@VERSION@/$version/" \
        -e "s/@BINARY_SHA@/$program_sha/" -e "s/@ICON_SHA@/$icon_sha/" \
        -e "s|@ICON_DATA@|$icon_data|" -e "s/@FIRST_LINE@/$first_line/" "$template"
    gzip -n -9 -c "$work/program" | base64
} > "$work/Finambernic.sh"
chmod 755 "$work/Finambernic.sh"
mv -f "$work/Finambernic.sh" dist/Finambernic.sh
(cd dist && sha256sum Finambernic.sh > SHA256SUMS)
echo "Finambernic $version → dist/Finambernic.sh"
