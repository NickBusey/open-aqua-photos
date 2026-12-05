#!/bin/bash
set -euo pipefail
umask 077

base=$(cd "$(dirname "$0")" && pwd)
state=/data/misc/aqua-vnc
netbird_state=/data/misc/aqua-netbird
package=net.christianbeier.droidvnc_ng
version=2.22.3
digest=71c752dab6c948c0e1ea06916f2ffd484bbc7c57a48af0ee05a718aca3adab8b

die() { printf '%s\n' "$*" >&2; exit 1; }

if [ "${1:-}" = --help ] || [ "${1:-}" = -h ]; then
    printf '%s\n' 'Usage: enable-vnc.sh [USB_SERIAL]' \
        "Enable screen sharing and remote clicks for this computer's NetBird peer on a provisioned USB frame."
    exit 0
fi
[ "$#" -le 1 ] || die 'Use --help for usage.'

adb_bin=${AQUA_ADB:-adb}
netbird_bin=${AQUA_NETBIRD:-netbird}
for tool in "$adb_bin" "$netbird_bin" python3; do
    command -v "$tool" >/dev/null || die "Required command is missing ($tool)."
done
adb() {
    if [ -n "${AQUA_ADB_PORT:-}" ]; then
        "$adb_bin" -P "$AQUA_ADB_PORT" "$@"
    else
        "$adb_bin" "$@"
    fi
}
serial=${1:-}
if [ -z "$serial" ]; then
    serial=$(adb -d get-serialno) || die 'Connect exactly one frame by USB.'
fi
[[ "$serial" =~ ^[[:alnum:]_.-]+$ ]] || die 'Unexpected USB serial.'
device() { adb -s "$serial" "$@"; }
[[ "$(device get-devpath)" == usb:* ]] || die "ADB device $serial is not attached over USB."
netbird_status() {
    "$netbird_bin" status --json | python3 "$base/netbird-status.py" "$@"
}

[ "$(device shell id -u)" = 0 ] &&
    [ "$(device shell getprop ro.hardware)" = sun50iw3p1 ] &&
    [ "$(device shell getprop ro.build.version.sdk)" = 25 ] &&
    [ "$(device shell getprop ro.product.cpu.abi)" = arm64-v8a ] &&
    [ "$(device shell getenforce)" = Permissive ] ||
        die 'Use USB root ADB on a supported Android 7.1 Aqua frame.'
model=$(device shell getprop ro.product.model)
[ "${model//_/ }" = 'Modern 10 Aqua' ] || die "Unexpected frame model ($model)."
device shell "test -s '$netbird_state/frame-name' && test -c /dev/tun && test -x /system/bin/iptables && test -x /system/bin/ip6tables" ||
    die 'First provision the frame with deploy.sh. Native TUN and Android firewall support are required.'
frame=$(device shell "cat '$netbird_state/frame-name'")
management_url=$(device shell "cat '$netbird_state/management-url'")
netbird_status network "$management_url"
admin=$(netbird_status local-ip _)
peer=$(netbird_status connected "$frame")
[ -n "$peer" ] || die 'Connect this computer to the same NetBird network and bring the frame online.'
read -r fqdn ip <<<"$peer"
[[ "$fqdn" =~ ^[a-z0-9][a-z0-9.-]*$ ]] || die 'Unexpected NetBird DNS name.'
[ "$admin" != "$ip" ] || die 'The administrator and the frame need separate NetBird peers.'

if device shell "pm path '$package' | grep -q '^package:' && ! test -s '$state/config'"; then
    die 'This frame already has a VNC app managed outside this installer.'
fi
tmp=$(mktemp -d "${TMPDIR:-/tmp}/aqua-vnc.XXXXXXXX")
remounted=false
cleanup() {
    result=$?
    if $remounted; then device reboot || true; fi
    rm -rf "$tmp"
    exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

apk=${AQUA_VNC_APK:-$tmp/droidvnc-ng.apk}
if [ -z "${AQUA_VNC_APK:-}" ]; then
    curl -fLsS --retry 2 -o "$apk" \
        "https://github.com/bk138/droidVNC-NG/releases/download/v$version/droidvnc-ng-$version.apk"
fi
python3 - "$apk" "$digest" <<'PY'
import hashlib
import sys
from pathlib import Path

if hashlib.sha256(Path(sys.argv[1]).read_bytes()).hexdigest() != sys.argv[2]:
    sys.exit("The droidVNC-NG APK failed its SHA-256 check.")
PY

profile=${XDG_STATE_HOME:-$HOME/.local/state}/open-aqua-photos/$fqdn
python3 - "$profile" "$tmp/config" "$admin" <<'PY'
import re
import secrets
import string
import sys
from pathlib import Path

profile, staged_config = map(Path, sys.argv[1:3])
profile.mkdir(parents=True, exist_ok=True, mode=0o700)
profile.chmod(0o700)
for filename, proposed, pattern in (
    ("vnc-password", "".join(secrets.choice(string.ascii_letters + string.digits) for _ in range(8)), r"[A-Za-z0-9]{8}"),
    ("vnc-access-key", secrets.token_hex(32), r"[0-9a-f]{64}"),
):
    target = profile / filename
    try:
        with target.open("x", encoding="ascii") as target_file:
            target_file.write(proposed + "\n")
    except FileExistsError:
        pass
    if not re.fullmatch(pattern, target.read_text(encoding="ascii").strip()):
        sys.exit(f"Invalid VNC credential file {target}.")
    target.chmod(0o600)
password = (profile / "vnc-password").read_text(encoding="ascii").strip()
key = (profile / "vnc-access-key").read_text(encoding="ascii").strip()
staged_config.write_text(f"{sys.argv[3]}\n{key}\n{password}\n", encoding="ascii")
PY

result=$(device install --no-streaming -r "$apk" 2>&1) || die "$result"
printf '%s\n' "$result" | grep -x Success >/dev/null || die "$result"
device shell "umask 077; mkdir -p '$state'; chmod 0700 '$state'"
device shell -T "set -e; umask 077; cat >'$state/config.tmp'; mv -f '$state/config.tmp' '$state/config'" <"$tmp/config"
device push "$base/device/aqua-vnc-start" "$base/device/aqua-vnc.rc" \
    "$base/device/aqua-netbird-start" "$state/"
device shell "/system/bin/sh '$state/aqua-vnc-start' prepare"

remounted=true
device remount
device shell -T '/system/bin/sh -s' <<'DEVICE'
set -eu
cd /data/misc/aqua-vnc
install_file() {
    cp "$1" "$2.aqua-tmp"
    chown 0:0 "$2.aqua-tmp"
    chmod "$3" "$2.aqua-tmp"
    chcon u:object_r:system_file:s0 "$2.aqua-tmp"
    cmp "$1" "$2.aqua-tmp"
    mv -f "$2.aqua-tmp" "$2"
}
/system/bin/sh -n aqua-netbird-start
/system/bin/sh -n aqua-vnc-start
install_file aqua-vnc-start /system/bin/aqua-vnc-start 0755
install_file aqua-vnc.rc /system/etc/init/aqua-vnc.rc 0644
install_file aqua-netbird-start /system/bin/aqua-netbird-start 0755
umask 077
touch /data/misc/aqua-netbird/native-tun
sync
DEVICE
device reboot
remounted=false

printf 'Waiting for VNC on %s. USB can stay connected during this check.\n' "$fqdn"
python3 - "$ip" <<'PY'
import socket
import sys
import time

deadline = time.monotonic() + 300
while time.monotonic() < deadline:
    try:
        with socket.create_connection((sys.argv[1], 5900), timeout=4) as client:
            with client.makefile("rb") as stream:
                if stream.read(12).startswith(b"RFB "):
                    break
    except OSError:
        pass
    time.sleep(2)
else:
    sys.exit("VNC did not respond over NetBird. Check Wi-Fi, TCP 5900 policy, and the frame's screen capture and accessibility permissions.")
PY
device shell '/system/bin/sh /system/bin/aqua-vnc-start check' ||
    die 'VNC accepted a connection, but Android did not confirm remote input and the configured stream scale.'
[ "$(device shell 'grep " /system " /proc/mounts' | awk '{print $4}' | cut -d, -f1)" = ro ] ||
    die 'Android has not restored the read-only system mount.'
printf 'VNC with remote input is reachable at %s:5900.\nPassword file: %s/vnc-password\n' "$fqdn" "$profile"
