#!/bin/bash
set -euo pipefail

usage() {
    printf '%s\n' 'Usage: remote-update.sh [--ssh | --netbird | --no-browser] FRAME_SSH_ALIAS SIGNED_APK' \
        'OpenSSH keys and a pinned host key are the default. Use --netbird for the older NetBird SSH server.' \
        'Provide Android SDK Build-Tools on PATH or set ANDROID_BUILD_TOOLS.'
}
transport=ssh
case "${1:-}" in
    --help|-h) usage; exit 0 ;;
    --ssh) shift ;;
    --netbird) transport=netbird; shift ;;
    --no-browser) transport=netbird_no_browser; shift ;;
esac
if [ "$#" -ne 2 ]; then usage >&2; exit 2; fi
peer=$1
apk=$2
[[ "$peer" =~ ^[[:alnum:]][[:alnum:].-]*$ ]] ||
    { echo 'Enter a NetBird peer DNS name or IPv4 address.' >&2; exit 2; }
[ -r "$apk" ] || { echo 'The signed APK must be readable.' >&2; exit 2; }
base=$(cd "$(dirname "$0")" && pwd)
netbird_bin=${AQUA_NETBIRD:-netbird}
tools=${ANDROID_BUILD_TOOLS:+${ANDROID_BUILD_TOOLS%/}/}

"${tools}apksigner" verify --min-sdk-version 25 "$apk"
badging=$("${tools}aapt2" dump badging "$apk")
version=$(printf '%s\n' "$badging" |
    sed -n "s/^package: name='org\.openaquaphotos\.frame' versionCode='\([0-9][0-9]*\)'.*/\1/p")
[ -n "$version" ] || { echo 'Choose a signed Open Aqua Photos APK.' >&2; exit 1; }

command=$(python3 - "$apk" "$version" "$base/device/update-apk.sh" <<'PY'
import hashlib
import pathlib
import shlex
import sys

apk, version, helper_path = sys.argv[1:]
digest = hashlib.sha256()
with open(apk, "rb") as source:
    for block in iter(lambda: source.read(1024 * 1024), b""):
        digest.update(block)
helper = pathlib.Path(helper_path).read_text()
parts = ["/system/xbin/su", "0", "/system/bin/sh", "-c", helper,
         "open-aqua-update", digest.hexdigest(), version]
print(" ".join(shlex.quote(part) for part in parts))
PY
)
# Binary stdin requires a session without a pseudo-terminal.
if [ "$transport" = ssh ]; then
    set -- -T -o BatchMode=yes -o StrictHostKeyChecking=yes -o PreferredAuthentications=publickey
    config=${AQUA_SSH_CONFIG:-}
    if [ -z "$config" ] && [ -r "$HOME/.ssh/$peer.conf" ]; then config=$HOME/.ssh/$peer.conf; fi
    if [ -n "$config" ]; then set -- "$@" -F "$config"; fi
    # shellcheck disable=SC2029 # The serialized command is intentionally expanded on the Mac.

    ssh "$@" "shell@$peer" "$command" <"$apk"
else
    set -- ssh
    if [ "$transport" = netbird_no_browser ]; then set -- "$@" --no-browser; fi
    "$netbird_bin" "$@" "shell@$peer" "$command" <"$apk"
fi
