#!/bin/bash
set -euo pipefail
umask 077

base=$(cd "$(dirname "$0")" && pwd)
project=$(dirname "$base")
payload=$base/payload
state=/data/misc/aqua-netbird
stage=$state/staging
check_only=false
repair=false
apk=

die() { printf '%s\n' "$*" >&2; exit 1; }

while [ "$#" -gt 0 ]; do
    case "$1" in
        --help|-h)
            printf '%s\n' 'Usage: deploy.sh [--check] [--apk FILE] [--repair-stock]' \
                '--check reads the attached frame without writing to it.' \
                '--apk selects a signed Aqua Photos APK instead of build/aqua-photos.apk.' \
                '--repair-stock also installs the matching signed CloudPhotoFrame update.'
            exit 0 ;;
        --check) check_only=true ;;
        --repair-stock) repair=true ;;
        --apk) [ "$#" -ge 2 ] || die '--apk needs a path.'; apk=$2; shift ;;
        *) die 'Use --help for usage.' ;;
    esac
    shift
done

adb_bin=${AQUA_ADB:-adb}
command -v "$adb_bin" >/dev/null || die 'Install Android Platform Tools or set AQUA_ADB.'
adb() {
    if [ -n "${AQUA_ADB_PORT:-}" ]; then
        "$adb_bin" -P "$AQUA_ADB_PORT" "$@"
    else
        "$adb_bin" "$@"
    fi
}
serial=$(adb -d get-serialno) || die 'Connect one powered Aqua using a data-capable USB cable.'
[[ "$serial" =~ ^[[:alnum:]_.-]+$ ]] || die 'Unexpected ADB serial number.'
device() { adb -s "$serial" "$@"; }

[ "$(device shell id -u)" = 0 ] ||
    die 'Root ADB is required. On the matching engineering build, run adb -d root and retry.'
[ "$(device shell getprop ro.hardware)" = sun50iw3p1 ] &&
    [ "$(device shell getprop ro.build.version.sdk)" = 25 ] &&
    [ "$(device shell getprop ro.product.cpu.abi)" = arm64-v8a ] ||
        die 'This installer targets the Android 7.1 ARM64 Allwinner Aqua board.'
model=$(device shell getprop ro.product.model)
case "${model//_/ }" in
    'Modern 10 Aqua') ;;
    *) die "Unexpected frame model: $model" ;;
esac
[ "$(device shell getenforce)" = Permissive ] ||
    die 'The verified startup service requires the stock permissive engineering build.'
device shell 'test -x /system/xbin/su && test -x /system/bin/logwrapper' ||
    die 'This firmware lacks the expected su or logwrapper binary.'
printf 'Found %s (%s).\n' "$model" "$serial"
if $check_only; then exit 0; fi

command -v python3 >/dev/null || die 'Install Python 3 and retry.'
netbird_bin=${AQUA_NETBIRD:-netbird}
command -v "$netbird_bin" >/dev/null ||
    die 'Install the NetBird client on this computer and connect it to your network.'
netbird_status() {
    "$netbird_bin" status --json | python3 "$base/netbird-status.py" "$@"
}
raw_url=${AQUA_MANAGEMENT_URL:-}
if [ -z "$raw_url" ]; then
    read -r -p 'NetBird HTTPS management URL (for example https://netbird.example.org): ' raw_url </dev/tty
fi
management_url=$(python3 "$base/netbird-status.py" url "$raw_url")
netbird_status network "$management_url"

read -r -p 'Frame name (for example aqua-living-room): ' frame_name </dev/tty
[[ "$frame_name" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]] ||
    die 'Use 1 to 63 lowercase letters, digits, or hyphens, with a letter or digit at each end.'

existing=$(device shell "if [ -r '$state/frame-name' ]; then cat '$state/frame-name'; fi")
existing_url=$(device shell "if [ -r '$state/management-url' ]; then cat '$state/management-url'; fi")
if [ -n "$existing" ]; then
    [ "$existing" = "$frame_name" ] || die "This frame is already provisioned as $existing."
    [ "$existing_url" = "$management_url" ] || die 'This frame is provisioned on a different network.'
else
    if device shell "test -e '$state' || test -e /system/etc/init/aqua-netbird.rc"; then
        die 'This frame already has a NetBird installation outside this installer.'
    fi
    known=$(netbird_status known "$frame_name")
    [ -z "$known" ] || die "The name is already used by $known. Choose a unique name."
fi

if [ -z "$apk" ]; then
    apk=$project/build/aqua-photos.apk
    if [ ! -f "$apk" ]; then "$project/build.sh"; fi
fi
[ -f "$apk" ] || die "Signed Aqua Photos APK not found: $apk"
if [ ! -e "$payload/netbird-linux-arm64.tgz" ] || [ ! -e "$payload/dnsloop" ]; then
    "$base/prepare-payload.sh"
fi
if $repair; then
    device shell 'pm path com.idwell.cloudframe' | grep '^package:' >/dev/null ||
        die 'The factory CloudPhotoFrame package is missing.'
    "$base/prepare-payload.sh" --repair-stock
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/aqua-deploy.XXXXXXXX")
system_remounted=false
key_staged=false
tty_state=
cleanup() {
    result=$?
    trap - EXIT
    if [ -n "$tty_state" ]; then stty "$tty_state" </dev/tty || true; fi
    if $key_staged; then
        device shell "rm -f '$state/setup-key' '$state/setup-key.tmp'" >/dev/null 2>&1 ||
            echo 'Could not remove the temporary key. Revoke it with your NetBird administrator.' >&2
    fi
    if $system_remounted; then
        device reboot || echo 'Reboot the frame to restore the read-only system mount.' >&2
    fi
    rm -rf "$tmp"
    exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

python3 - "$payload/netbird-linux-arm64.tgz" <<'PY'
import hashlib
import sys

digest = hashlib.sha256()
with open(sys.argv[1], "rb") as archive:
    for chunk in iter(lambda: archive.read(1024 * 1024), b""):
        digest.update(chunk)
if digest.hexdigest() != "e5d5fd19c1ae05d1028b25759abd607754ea0f55377971f80ab9ac1818998ad8":
    sys.exit("The NetBird release failed its SHA-256 check.")
PY
tar -xf "$payload/netbird-linux-arm64.tgz" -O netbird >"$tmp/netbird"

if $repair; then
    installed=false
    for variant in YHK AW RK; do
        if result=$(device install --no-streaming -r "$payload/$variant.apk" 2>&1) &&
            printf '%s\n' "$result" | grep -x Success >/dev/null; then
            installed=true
            break
        fi
        case "$result" in
            *INSTALL_FAILED_UPDATE_INCOMPATIBLE*) ;;
            *) die "Stock app update failed: $result" ;;
        esac
    done
    $installed || die 'None of the vendor APKs matches the installed app signature.'
    version=$(device shell dumpsys package com.idwell.cloudframe |
        awk '/versionName=/ && !seen { sub(/^.*versionName=/, ""); print; seen=1 }')
    [ "$version" = 1.1.43.11 ] || die 'Could not verify CloudPhotoFrame 1.1.43.11.'
fi
result=$(device install --no-streaming -r -g "$apk" 2>&1) || die "Aqua Photos install failed: $result"
printf '%s\n' "$result" | grep -x Success >/dev/null || die "Aqua Photos install failed: $result"
device shell 'pm path org.openaquaphotos.frame' | grep '^package:' >/dev/null ||
    die 'The APK does not match the public Aqua Photos package.'
device shell am start -n org.openaquaphotos.frame/.FrameActivity

if [ -z "$existing" ]; then
    printf '%s\n' "$frame_name" >"$tmp/frame-name"
    printf '%s\n' "$management_url" >"$tmp/management-url"
    device shell "set -e; umask 077; mkdir -m 0700 '$state'"
    device push "$tmp/frame-name" "$tmp/management-url" "$state/"
    device shell "chmod 0600 '$state/frame-name' '$state/management-url'"
fi
device shell "set -e; umask 077; if [ ! -d '$stage' ]; then mkdir -m 0700 '$stage'; fi"
device push "$tmp/netbird" "$payload/dnsloop" \
    "$base/device/android-ssh-launch" "$base/device/aqua-netbird-start" \
    "$base/device/aqua-netbird.rc" "$base/device/passwd" \
    "$base/device/install-data.sh" "$base/device/install-system.sh" "$stage/"
device shell "/system/bin/sh '$stage/install-data.sh'"

peer=$(netbird_status connected "$frame_name")
if [ -z "$peer" ]; then
    echo 'Enter a one-off setup key, or press Return to use browser enrollment or the saved identity.'
    tty_state=$(stty -g </dev/tty)
    stty -echo </dev/tty
    printf 'Setup key (optional): ' >&2
    read -r setup_key </dev/tty
    stty "$tty_state" </dev/tty
    tty_state=
    printf '\n'
    if [ -n "$setup_key" ]; then
        [[ "$setup_key" =~ ^[[:alnum:]_-]{20,128}$ ]] || die 'Unexpected setup-key format.'
        key_staged=true
        printf '%s\n' "$setup_key" | device shell -T \
            "set -e; umask 077; cat >'$state/setup-key.tmp'; mv -f '$state/setup-key.tmp' '$state/setup-key'"
        unset setup_key
    fi
fi

printf '\nInstalling the startup service and rebooting.\n'
system_remounted=true
device remount
device shell "/system/bin/sh '$stage/install-system.sh'"
device reboot
system_remounted=false

echo 'Waiting for Android and NetBird. Leave USB connected while monitoring enrollment.'
auth_shown=
peer=
for ((attempt=0; attempt<60; attempt++)); do
    running=$(device shell getprop init.svc.aqua_netbird 2>/dev/null || true)
    if [ "$running" = running ]; then
        peer=$(netbird_status connected "$frame_name")
        if [ -n "$peer" ]; then break; fi
        auth=$(device shell 'logcat -d -s sh' 2>/dev/null |
            awk '/Use this URL to log in/{waiting=1; next}
                waiting && match($0,/https:\/\//){link=substr($0,RSTART); waiting=0}
                END{if(link!="") print link}' || true)
        if [ -n "$auth" ] && [ "$auth" != "$auth_shown" ]; then
            printf '\nFinish enrolling %s in your browser:\n%s\n' "$frame_name" "$auth"
            auth_shown=$auth
        fi
    fi
    sleep 4
done
[ -n "$peer" ] || die 'The peer is not visible from this computer. Check Wi-Fi, enrollment, the dashboard peer name, and your policy.'
[ "$(device shell 'grep " /system " /proc/mounts' | awk '{print $4}' | cut -d, -f1)" = ro ] ||
    die 'Android has not restored the read-only system mount.'
device shell "rm -f '$state/setup-key' '$state/setup-key.tmp'"
key_staged=false
device shell am start -n org.openaquaphotos.frame/.FrameActivity
read -r fqdn ip <<<"$peer"
printf '\n%s is online at %s. Aqua Photos and NetBird startup are installed.\n' "$fqdn" "$ip"
printf 'After applying the SSH policy and doing a USB-free power cycle, verify with:\n  netbird ssh shell@%s '\''id; su 0 id'\''\n' "$fqdn"
