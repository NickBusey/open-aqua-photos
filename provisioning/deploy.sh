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
vnc=false
make_home=false
browser_enrollment=false
install_manager=false
apk=
ssh_key=
serial=
frame_name=
raw_url=${AQUA_MANAGEMENT_URL:-}

die() { printf '%s\n' "$*" >&2; exit 1; }

while [ "$#" -gt 0 ]; do
    case "$1" in
        --help|-h)
            printf '%s\n' 'Usage: deploy.sh [--check] [--serial SERIAL] [--frame-name NAME] [--management-url URL] [--apk FILE] [--repair-stock] [--vnc] [--make-home] [--ssh-key PRIVATE_KEY] [--browser-enrollment] [--install-manager]' \
                '--check reads the attached frame without writing to it.' \
                '--serial selects an attached USB frame.' \
                '--frame-name sets the frame name; --management-url sets the NetBird server.' \
                '--apk selects a signed Aqua Photos APK instead of building one if needed.' \
                '--browser-enrollment skips the interactive setup-key prompt.' \
                '--repair-stock also installs the matching signed CloudPhotoFrame update.' \
                "--vnc enables screen sharing and remote clicks for this computer's NetBird peer." \
                '--make-home starts Aqua Photos at boot and disables CloudPhotoFrame.' \
                '--ssh-key selects the client identity. The installer copies only its public key.' \
                '--install-manager installs the web UI and API and restores uploader credits.'
            exit 0 ;;
        --check) check_only=true ;;
        --repair-stock) repair=true ;;
        --vnc) vnc=true ;;
        --make-home) make_home=true ;;
        --browser-enrollment) browser_enrollment=true ;;
        --install-manager) install_manager=true ;;
        --serial) [ "$#" -ge 2 ] || die '--serial needs a USB serial.'; serial=$2; shift ;;
        --frame-name) [ "$#" -ge 2 ] || die '--frame-name needs a name.'; frame_name=$2; shift ;;
        --management-url) [ "$#" -ge 2 ] || die '--management-url needs a URL.'; raw_url=$2; shift ;;
        --ssh-key) [ "$#" -ge 2 ] || die '--ssh-key needs a private key path.'; ssh_key=$2; shift ;;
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
if [ -z "$serial" ]; then
    serial=$(adb -d get-serialno) || die 'Connect one powered Aqua using a data-capable USB cable.'
fi
[[ "$serial" =~ ^[[:alnum:]_.-]+$ ]] || die 'Unexpected ADB serial number.'
device() { adb -s "$serial" "$@"; }
devpath=$(device get-devpath 2>/dev/null || true)
if [ -z "$devpath" ] && ! $check_only; then
    for ((attempt=0; attempt<10; attempt++)); do
        sleep 1
        devpath=$(device get-devpath 2>/dev/null || true)
        [ -z "$devpath" ] || break
    done
fi
[[ "$devpath" == usb:* ]] || die "ADB device $serial is not attached over USB."
start_photos() {
    if $make_home; then
        device shell input keyevent KEYCODE_HOME
    else
        device shell am start -n org.openaquaphotos.frame/.FrameActivity
    fi
}

[ "$(device shell id -u)" = 0 ] ||
    die "Root ADB is required. On the matching engineering build, run adb -s $serial root and retry."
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
device shell '
    test -x /system/xbin/su || { echo "Android is missing /system/xbin/su." >&2; exit 1; }
    test -x /system/bin/logwrapper || { echo "Android is missing /system/bin/logwrapper." >&2; exit 1; }
    test -c /dev/tun || { echo "Android has no /dev/tun device for NetBird." >&2; exit 1; }
' || die 'Could not verify the Android tools and TUN device.'
printf 'Found %s (%s).\n' "$model" "$serial"
if $check_only; then exit 0; fi

for tool in python3 ssh ssh-keygen; do
    command -v "$tool" >/dev/null || die "Required command is missing ($tool)."
done
netbird_bin=${AQUA_NETBIRD:-netbird}
command -v "$netbird_bin" >/dev/null ||
    die 'Install the NetBird client on this computer and connect it to your network.'
netbird_status() {
    "$netbird_bin" status --json | python3 "$base/netbird-status.py" "$@"
}
if [ -z "$raw_url" ]; then
    raw_url=$(netbird_status current-url _)
fi
management_url=$(python3 "$base/netbird-status.py" url "$raw_url")
netbird_status network "$management_url"
admin_ip=$(netbird_status local-ip _)

if [ -z "$frame_name" ]; then
    read -r -p 'Frame name (for example aqua-living-room): ' frame_name </dev/tty
fi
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
    if [ ! -f "$apk" ]; then python3 "$base/prepare-apk.py"; fi
fi
[ -f "$apk" ] || die "Signed Aqua Photos APK not found: $apk"
if $install_manager; then
    manager_source=$project/frame-manager
    if [ ! -s "$manager_source/bin/aqua-frame-manager" ] ||
        ! python3 - "$manager_source" <<'PY'
import hashlib
import json
from pathlib import Path
import sys

source = Path(sys.argv[1])
try:
    release = json.loads((source / "bin/release.json").read_text())
    version = json.loads((source / "frontend/package.json").read_text())["version"]
    checksum = hashlib.sha256((source / "bin/aqua-frame-manager").read_bytes()).hexdigest()
    sys.exit(0 if release["version"] == version and release["sha256"] == checksum else 1)
except (OSError, ValueError, KeyError):
    sys.exit(1)
PY
    then
        if [ ! -x "$manager_source/frontend/node_modules/.bin/vite" ]; then
            npm --prefix "$manager_source/frontend" ci
        fi
        python3 "$base/build-frame-manager.py"
    fi
fi
setup_key=
if [ -n "${AQUA_NETBIRD_SETUP_KEY_FILE:-}" ]; then
    setup_key=$(cat "$AQUA_NETBIRD_SETUP_KEY_FILE") || die 'Could not read the NetBird setup key file.'
    [[ "$setup_key" =~ ^[[:alnum:]_-]{20,128}$ ]] || die 'Unexpected setup-key format.'
fi
if $repair; then
    device shell 'pm path com.idwell.cloudframe' | grep '^package:' >/dev/null ||
        die 'The factory CloudPhotoFrame package is missing.'
    "$base/prepare-payload.sh" --repair-stock
else
    "$base/prepare-payload.sh"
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

ssh_alias=$frame_name
case "$frame_name" in
    aqua-frame-?*) ssh_alias=aqua-${frame_name#aqua-frame-} ;;
esac
mkdir -p "$HOME/.ssh"
ssh_config=$HOME/.ssh/$ssh_alias.conf
known_hosts=$HOME/.ssh/$ssh_alias-known-hosts
if [ -z "$ssh_key" ]; then
    ssh_key=$HOME/.ssh/$ssh_alias-ed25519
    if [ ! -e "$ssh_key" ]; then
        ssh-keygen -q -t ed25519 -N '' -C "$ssh_alias" -f "$ssh_key"
    fi
fi
[ -f "$ssh_key" ] || die 'The selected SSH private key file does not exist.'
ssh_key=$(python3 -c 'from pathlib import Path; import sys; print(Path(sys.argv[1]).resolve())' "$ssh_key")
ssh-keygen -y -f "$ssh_key" >"$tmp/authorized-key"
printf '%s\n' "$admin_ip" >"$tmp/admin-ip"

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
{ cat "$base/device/wifi-return-permission.sh"; printf '\nenable_wifi_return_button\n'; } |
    device shell -T /system/bin/sh -s || die 'Could not enable the Wi-Fi return button.'
device shell -T /system/bin/sh -s <"$base/device/import-stock-photos.sh" ||
    die 'Could not import the CloudPhotoFrame photos.'
if $make_home; then
    device shell -T /system/bin/sh -s <"$base/device/make-home.sh"
fi
start_photos

if [ -z "$existing" ]; then
    printf '%s\n' "$frame_name" >"$tmp/frame-name"
    printf '%s\n' "$management_url" >"$tmp/management-url"
    device shell "set -e; umask 077; mkdir -m 0700 '$state'"
    device push "$tmp/frame-name" "$tmp/management-url" "$state/"
    device shell "chmod 0600 '$state/frame-name' '$state/management-url'"
fi
device shell "set -e; umask 077; if [ ! -d '$stage' ]; then mkdir -m 0700 '$stage'; fi"
device push "$tmp/netbird" "$payload/dnsloop" \
    "$payload/aqua-key-sshd" "$tmp/authorized-key" "$tmp/admin-ip" \
    "$base/device/aqua-netbird-start" "$base/device/aqua-netbird.rc" \
    "$base/device/aqua-key-ssh-start" "$base/device/aqua-key-ssh.rc" \
    "$base/device/aqua-bootanimation.zip" \
    "$base/device/install-data.sh" "$base/device/install-system.sh" "$stage/"
device shell "/system/bin/sh '$stage/install-data.sh'"

peer=$(netbird_status connected "$frame_name")
if [ -z "$peer" ]; then
    if [ -z "$setup_key" ] && ! $browser_enrollment; then
        echo 'Enter a one-off setup key, or press Return to use browser enrollment or the saved identity.'
        tty_state=$(stty -g </dev/tty)
        stty -echo </dev/tty
        printf 'Setup key (optional): ' >&2
        read -r setup_key </dev/tty
        stty "$tty_state" </dev/tty
        tty_state=
        printf '\n'
    fi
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
        if device shell 'test "$(getprop sys.boot_completed)" = 1 && ip -4 addr show dev wt0 | grep -q " inet "' >/dev/null 2>&1; then
            peer=$(netbird_status connected "$frame_name")
            if [ -n "$peer" ]; then break; fi
        fi
        auth=$(device shell 'logcat -d -s sh' 2>/dev/null |
            awk 'tolower($0) ~ /use this url to log in/ {waiting=3}
                waiting && match($0,/https:\/\/[^[:space:]]+/){link=substr($0,RSTART,RLENGTH); waiting=0}
                waiting {waiting--}
                END{if(link!="") print link}' || true)
        if [ -n "$auth" ] && [ "$auth" != "$auth_shown" ]; then
            printf '\nFinish enrolling %s in your browser:\n%s\n' "$frame_name" "$auth"
            auth_shown=$auth
        fi
    fi
    sleep 4
done
if [ -z "$peer" ]; then
    printf 'Frame NetBird service: %s\n' "${running:-unavailable}" >&2
    device shell 'logcat -d -s sh' 2>/dev/null |
        awk 'tolower($0) ~ /error|failed|timeout|timed out/ {
            gsub(/https:\/\/[^[:space:]]+/, "[URL]");
            print
        }' | tail -n 5 >&2 || true
    die 'The peer is not visible from this computer. Check Wi-Fi, enrollment, the dashboard peer name, and your policy.'
fi
device shell '
    while read -r device mountpoint filesystem options rest; do
        if [ "$mountpoint" = /system ]; then
            case ",$options," in *,ro,*) exit 0 ;; *) exit 1 ;; esac
        fi
    done </proc/mounts
    exit 1
' ||
    die 'Android has not restored the read-only system mount.'
device shell "rm -f '$state/setup-key' '$state/setup-key.tmp'"
key_staged=false
start_photos
read -r fqdn ip <<<"$peer"
printf '\n%s is online at %s. Aqua Photos and NetBird startup are installed.\n' "$fqdn" "$ip"
[[ "$fqdn" =~ ^[a-z0-9][a-z0-9.-]*$ ]] || die 'Unexpected NetBird DNS name.'
device shell 'cat /data/misc/aqua-key-ssh/host-key.pub' >"$tmp/host-key.pub"
ssh-keygen -l -f "$tmp/host-key.pub" >/dev/null
python3 "$base/write-ssh-profile.py" "$ssh_alias" "$fqdn" "$ssh_key" "$tmp/host-key.pub" "$ssh_config" "$known_hosts"

printf '\nSSH profile saved to %s.\n' "$ssh_config"
ssh_ready=false
for ((attempt=0; attempt<5; attempt++)); do
    if uptime=$(ssh -F "$ssh_config" -o BatchMode=yes -o ConnectTimeout=4 "$ssh_alias" 'cat /proc/uptime' 2>"$tmp/ssh-error"); then
        printf 'Frame uptime in seconds: %s\n' "${uptime%% *}"
        ssh_ready=true
        break
    fi
    if grep -Eq 'Permission denied|Host key verification failed' "$tmp/ssh-error"; then break; fi
    sleep 2
done
if ! $ssh_ready; then
    cat "$tmp/ssh-error" >&2
    die 'The frame was provisioned, but its SSH check failed. Check the TCP 2222 NetBird policy and the SSH profile.'
fi

wifi_ip=
if $install_manager; then
    echo 'Installing the management web app and restoring uploader credits.'
    if device shell 'test -x /data/misc/aqua-manager/aqua-frame-manager'; then
        manager_checksum=$(python3 -c 'import hashlib, pathlib, sys; print(hashlib.sha256(pathlib.Path(sys.argv[1]).read_bytes()).hexdigest())' \
            "$manager_source/bin/aqua-frame-manager")
        python3 "$base/install-frame-manager.py" "$ssh_alias" --update-checksum "$manager_checksum"
        if ! device shell 'test -f /system/etc/init/aqua-manager.rc'; then
            python3 "$base/install-frame-manager.py" "$ssh_alias" --persist-existing
        fi
    else
        python3 "$base/install-frame-manager.py" "$ssh_alias" --name "$frame_name" --persist
    fi
    manager_config=$HOME/.config/open-aqua-photos/$ssh_alias
    if [ -s "$manager_config/manager-token" ] && [ -s "$manager_config/manager-ca.crt" ]; then
        wifi_ip=$(device shell 'ip -4 addr show dev wlan0' | awk '/ inet / {split($2, address, "/"); print address[1]; exit}')
    fi
fi
if [ -n "${AQUA_DEPLOY_INVENTORY:-}" ]; then
    python3 "$base/write-ssh-profile.py" --register "$AQUA_DEPLOY_INVENTORY" "$frame_name" "$ssh_alias" "$ssh_config" "$fqdn" "$wifi_ip"
fi

if $vnc; then
    bash "$base/enable-vnc.sh" "$serial"
    start_photos
fi
