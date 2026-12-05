#!/bin/bash
set -euo pipefail
umask 077
cd "$(dirname "$0")"

repair=false
case "${1:-}" in
    --repair-stock) repair=true ;;
    "") ;;
    *) printf '%s\n' 'Usage: prepare-payload.sh [--repair-stock]' >&2; exit 2 ;;
esac
[ "$#" -le 1 ]
command -v curl >/dev/null
command -v go >/dev/null || { echo 'Install Go 1.26 or newer to build the frame services.' >&2; exit 1; }
mkdir -p payload
tmp=$(mktemp -d "${TMPDIR:-/tmp}/aqua-payload.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT

verify() {
    python3 - "$1" "$2" <<'PY'
import hashlib
import sys

filename, expected = sys.argv[1:3]
digest = hashlib.sha256()
with open(filename, "rb") as file:
    for chunk in iter(lambda: file.read(1024 * 1024), b""):
        digest.update(chunk)
if digest.hexdigest() != expected:
    sys.exit(f"SHA-256 mismatch: {filename}")
PY
}

netbird_sha=e5d5fd19c1ae05d1028b25759abd607754ea0f55377971f80ab9ac1818998ad8
if [ ! -e payload/netbird-linux-arm64.tgz ]; then
    curl --fail --location --silent --show-error --proto '=https' --proto-redir '=https' \
        --retry 2 --max-time 180 \
        https://github.com/netbirdio/netbird/releases/download/v0.84.1/netbird_0.84.1_linux_arm64.tar.gz \
        -o "$tmp/netbird-linux-arm64.tgz"
    verify "$tmp/netbird-linux-arm64.tgz" "$netbird_sha"
    mv "$tmp/netbird-linux-arm64.tgz" payload/netbird-linux-arm64.tgz
fi
verify payload/netbird-linux-arm64.tgz "$netbird_sha"

GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
    go build -trimpath -o "$tmp/dnsloop" device/dnsloop.go
GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
    go -C device/key-ssh build -mod=readonly -trimpath -o "$tmp/aqua-key-sshd" .
mv "$tmp/dnsloop" "$tmp/aqua-key-sshd" payload/

if $repair; then
    command -v unzip >/dev/null
    source_archive=${AQUA_VENDOR_ZIP:-}
    if [ -z "$source_archive" ]; then
        source_archive=$tmp/AppUpdate.zip
        curl --fail --location --silent --show-error --proto '=https' --proto-redir '=https' \
            --retry 2 --max-time 300 https://d19beyfi6z5mit.cloudfront.net/repair/AppUpdate.zip \
            -o "$source_archive"
    fi
    while read -r checksum file; do
        variant=${file%.apk}
        unzip -p "$source_archive" "AppUpdate/CloudPhotoFrame_${variant}_1.1.43.11.apk" >"$tmp/$file"
        verify "$tmp/$file" "$checksum"
    done < payload/vendor-SHA256SUMS
    for variant in AW RK YHK; do mv "$tmp/$variant.apk" "payload/$variant.apk"; done
fi
echo 'USB installer payload is ready.'
