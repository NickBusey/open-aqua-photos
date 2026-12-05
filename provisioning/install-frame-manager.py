#!/usr/bin/env python3
"""Install a built Aqua Frame Manager on an already provisioned NetBird frame."""

import argparse
from contextlib import contextmanager
import gzip
import hashlib
import io
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import ipaddress
import os
from pathlib import Path
import re
import secrets
import shlex
import subprocess
import tarfile
import tempfile
import threading


def batch_ssh(alias, profile):
    command = [
        "ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
        "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2",
    ]
    if profile.is_file():
        command.extend(["-F", str(profile)])
    return command


def device_paths(alias, config):
    base = batch_ssh(alias, config)
    planned = subprocess.check_output([*base, "-G", f"shell@{alias}"], text=True)
    host = next((line.split()[1] for line in planned.splitlines() if line.startswith("hostname ")), "")
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]*", host):
        raise SystemExit("Could not determine the frame’s NetBird hostname from OpenSSH.")
    return [*base, f"shell@{alias}"], host


SERVICE = r"""
service=$(getprop init.svc.aqua_manager)
pidfile=$state/switchboard.pid

stop_manager() {
    if [ -n "$service" ]; then
        setprop ctl.stop aqua_manager
        for attempt in 1 2 3 4 5; do
            [ "$(getprop init.svc.aqua_manager)" = stopped ] && break
            sleep 1
        done
        [ "$(getprop init.svc.aqua_manager)" = stopped ] || return 1
    fi
    if [ -r "$pidfile" ]; then
        IFS= read -r pid <"$pidfile"
        case "$pid" in
            ''|*[!0-9]*) ;;
            *)
                if grep -aq "$state/aqua-frame-manager" "/proc/$pid/cmdline" 2>/dev/null; then
                    kill "$pid" 2>/dev/null || true
                    sleep 1
                fi
                ;;
        esac
    fi
}

start_manager() {
    rm -f "$pidfile"
    if [ -n "$service" ]; then
        setprop ctl.start aqua_manager || return 1
    else
        /system/bin/setsid /system/bin/sh "$state/start" < /dev/null >"$state/manager.log" 2>&1 &
    fi
    sleep 2
    IFS= read -r pid <"$pidfile" || return 1
    kill -0 "$pid" || return 1
    [ -z "$service" ] || [ "$(getprop init.svc.aqua_manager)" = running ]
}
"""

IMPORT_UPLOADERS = r"""
import_uploaders() (
    umask 022
    export ANDROID_ROOT=/system ANDROID_DATA=/data
    album=$(sed -n '3p' "$state/frame.conf")
    /system/xbin/su 2000,2000,3003,1015 "$state/aqua-frame-manager" \
        -recover-stock-uploaders -album "$album"
)
"""


DOWNLOAD = r"""
part_matches() {
    [ -f "$1" ] || return 1
    part_digest=$(/sbin/busybox sha256sum "$1") || return 1
    [ "${part_digest%% *}" = "$2" ]
}

download_manager() {
    source=$1
    count=$2
    shift 2
    mkdir -p "$cache"
    i=0
    while [ "$i" -lt "$count" ]; do
        pids=''
        end=$((i + 6))
        while [ "$i" -lt "$count" ] && [ "$i" -lt "$end" ]; do
            part=$(printf '%04d' "$i")
            expected=$1
            shift
            (
                if part_matches "$cache/part.$part" "$expected"; then
                    cp "$cache/part.$part" "$stage/part.$part"
                    exit 0
                fi
                for attempt in 1 2 3 4; do
                    if /sbin/busybox wget -c -T 25 -q -O "$stage/part.$part" "$source/$part"; then
                        if part_matches "$stage/part.$part" "$expected"; then
                            cp "$stage/part.$part" "$cache/.$part.${stage##*.}"
                            mv -f "$cache/.$part.${stage##*.}" "$cache/part.$part"
                            exit 0
                        fi
                        rm -f "$stage/part.$part"
                    fi
                done
                exit 1
            ) &
            pids="$pids $!"
            i=$((i + 1))
        done
        failed=0
        for pid in $pids; do wait "$pid" || failed=1; done
        [ "$failed" = 0 ] || { echo 'The frame lost the Wi-Fi transfer.' >&2; return 1; }
    done
    cat "$stage"/part.* >"$stage/update.gz"
}

unpack_manager() {
    compressed=$(/sbin/busybox sha256sum "$stage/update.gz")
    if [ "${compressed%% *}" != "$1" ]; then
        rm -rf "$cache"
        echo 'The compressed manager did not match its checksum.' >&2
        return 1
    fi
    /sbin/busybox gzip -dc "$stage/update.gz" >"$stage/$2"
}
"""


BOOT = r"""
system_writable() {
    while read -r device mountpoint filesystem options _; do
        if [ "$mountpoint" = /system ]; then
            case ",$options," in *,rw,*) return 0 ;; *) return 1 ;; esac
        fi
    done </proc/mounts
    return 1
}

persist_system_file() (
    set -eu
    source=$1
    target=$2
    backup=${3:-}
    device=/dev/block/by-name/system
    block_was_readonly=0
    mount_was_writable=0
    if system_writable; then mount_was_writable=1; fi
    if [ -x /system/bin/blockdev ]; then
        block_was_readonly=$(/system/bin/blockdev --getro "$device" 2>/dev/null || echo 0)
    fi
    restore_system() {
        result=$?
        if system_writable; then rm -f "$target.aqua-tmp"; fi
        if [ "$mount_was_writable" = 0 ] && system_writable; then
            /sbin/busybox mount -o remount,ro "$device" /system || true
            if system_writable; then /system/bin/mount -o remount,ro "$device" /system || result=1; fi
            if system_writable; then result=1; fi
        fi
        if [ "$block_was_readonly" = 1 ]; then
            /system/bin/blockdev --setro "$device" || result=1
        fi
        exit "$result"
    }
    trap restore_system EXIT
    trap 'exit 1' HUP INT TERM
    if [ "$block_was_readonly" = 1 ]; then /system/bin/blockdev --setrw "$device"; fi
    if ! system_writable; then /sbin/busybox mount -o remount,rw "$device" /system || true; fi
    if ! system_writable; then /system/bin/mount -o remount,rw "$device" /system || true; fi
    if ! system_writable; then
        echo 'System remount failed.' >&2
        exit 1
    fi
    if [ -n "$backup" ] && [ -f "$target" ] && [ ! -e "$backup" ]; then
        cp "$target" "$backup.aqua-tmp"
        cmp "$target" "$backup.aqua-tmp"
        chmod 0600 "$backup.aqua-tmp"
        mv "$backup.aqua-tmp" "$backup"
    fi
    cp "$source" "$target.aqua-tmp"
    cmp "$source" "$target.aqua-tmp"
    chown 0:0 "$target.aqua-tmp"
    chmod 0644 "$target.aqua-tmp"
    chcon u:object_r:system_file:s0 "$target.aqua-tmp"
    mv -f "$target.aqua-tmp" "$target"
    sync
)

persist_manager() {
    persist_system_file "$1" /system/etc/init/aqua-manager.rc &&
        echo 'Installed the manager boot service.'
}
"""

INSTALL_BOOT_SCREEN = BOOT + r"""
set -eu
umask 077
state=/data/misc/aqua-netbird
[ -d "$state" ] || { echo 'Provision this frame first.' >&2; exit 1; }
[ ! -f /oem/media/bootanimation.zip ] || { echo 'The OEM partition supplies this frame’s boot animation.' >&2; exit 1; }
stage=$(mktemp -d "$state/.boot-screen.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
cat >"$stage/bootanimation.zip"
digest=$(/sbin/busybox sha256sum "$stage/bootanimation.zip")
[ "${digest%% *}" = "$1" ] || { echo 'Boot animation did not match its checksum.' >&2; exit 1; }
persist_system_file "$stage/bootanimation.zip" /system/media/bootanimation.zip "$state/stock-bootanimation.zip"
echo 'Installed the Open Aqua Photos boot screen.'
"""


INSTALL = DOWNLOAD + BOOT + r"""
set -eu
umask 077
state=/data/misc/aqua-manager
mkdir -p "$state"
chown 0:2000 "$state"
chmod 0750 "$state"
stage=$(mktemp -d "$state/.stage.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
checksum=$1
mode=$2
source=$3
count=$4
compressed_hash=$5
shift 5
cache=$state/.download-$checksum
if [ -n "$source" ]; then
    /sbin/busybox tar -xf - -C "$stage"
    download_manager "$source" "$count" "$@"
    unpack_manager "$compressed_hash" aqua-frame-manager
else
    /sbin/busybox gzip -dc | /sbin/busybox tar -xf - -C "$stage"
fi
digest=$(/sbin/busybox sha256sum "$stage/aqua-frame-manager")
[ "${digest%% *}" = "$checksum" ] || { echo 'Manager binary did not match its checksum.' >&2; exit 1; }
touch "$stage/aqua-frame-manager"
/system/bin/sh -n "$stage/start"
chown 0:2000 "$stage/aqua-frame-manager" "$stage/start" "$stage/frame.conf" "$stage/token.sha256"
chmod 0750 "$stage/aqua-frame-manager" "$stage/start"
chmod 0640 "$stage/frame.conf" "$stage/token.sha256"
for file in aqua-frame-manager start frame.conf token.sha256; do
    mv -f "$stage/$file" "$state/$file"
done
chown 0:2000 "$stage/server.crt" "$stage/server.key"
chmod 0640 "$stage/server.crt" "$stage/server.key"
mv -f "$stage/server.crt" "$stage/server.key" "$state/"

""" + SERVICE + IMPORT_UPLOADERS + r"""
stop_manager
start_manager || { cat "$state/manager.log" >&2; exit 1; }

if [ "$mode" = persist ]; then
    persist_manager "$stage/aqua-manager.rc"
fi
import_uploaders
if [ -n "$service" ]; then
    [ "$(getprop init.svc.aqua_manager)" = running ]
else
    cat "$state/manager.log"
fi
rm -rf "$cache"
"""


PERSIST_EXISTING = BOOT + r"""
set -eu
umask 077
state=/data/misc/aqua-manager
[ -x "$state/aqua-frame-manager" ] && [ -x "$state/start" ] || { echo 'Install the frame manager first.' >&2; exit 1; }
boot=$(mktemp "$state/.boot.XXXXXXXX")
trap 'rm -f "$boot"' EXIT
cat >"$boot"
persist_manager "$boot"
"""


UPDATE = r"""
set -eu
umask 077
state=/data/misc/aqua-manager
binary=$state/aqua-frame-manager
[ -x "$binary" ] && [ -x "$state/start" ] || { echo 'Install the frame manager first.' >&2; exit 1; }
""" + SERVICE + DOWNLOAD + IMPORT_UPLOADERS + r"""
stage=$(mktemp -d "$state/.update.XXXXXXXX")
checksum=$1
source=$2
count=$3
compressed_hash=$4
shift 4
cache=$state/.download-$checksum
activation=0
rollback=0
cleanup() {
    status=$?
    if [ "$rollback" = 1 ]; then
        stop_manager || true
        mv -f "$stage/previous" "$binary"
        start_manager || echo 'Could not restart the previous manager.' >&2
    fi
    if [ "$activation" = 1 ]; then rmdir "$state/.activate-update"; fi
    rm -rf "$stage"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
if [ -n "$source" ]; then
    download_manager "$source" "$count" "$@"
else
    cat >"$stage/update.gz"
fi
unpack_manager "$compressed_hash" new
digest=$(/sbin/busybox sha256sum "$stage/new")
[ "${digest%% *}" = "$checksum" ] || { echo 'Manager binary did not match its checksum.' >&2; exit 1; }

mkdir "$state/.activate-update" || { echo 'Another manager update is activating.' >&2; exit 1; }
activation=1
current=$(/sbin/busybox sha256sum "$binary")
if [ "${current%% *}" = "$checksum" ]; then
    rm -rf "$cache"
    import_uploaders
    exit 0
fi
cp -p "$binary" "$stage/previous"
chown 0:2000 "$stage/previous" "$stage/new"
chmod 0750 "$stage/previous" "$stage/new"
rollback=1
stop_manager
mv -f "$stage/new" "$binary"
start_manager
rollback=0
rm -rf "$cache"
echo 'Started the verified frame manager update.'
import_uploaders
"""


def add_data(archive, name, data):
    entry = tarfile.TarInfo(name)
    entry.size = len(data)
    archive.addfile(entry, io.BytesIO(data))


def frame_ips(remote):
    addresses = {}
    command = 'ip -4 addr show dev wlan0; ip -4 addr show dev wt0'
    output = subprocess.check_output([*remote, command], text=True, timeout=25)
    interface = None
    for line in output.splitlines():
        match = re.match(r"^\d+: (wlan0|wt0):", line)
        if match:
            interface = match[1]
        elif interface and " inet " in line:
            address = line.strip().split()[1]
            addresses[interface] = str(ipaddress.IPv4Interface(address).ip)
    return addresses


def openssl(*args):
    result = subprocess.run(["openssl", *args], capture_output=True, text=True)
    if result.returncode:
        raise SystemExit(result.stderr.strip())


def frame_certificate(directory, host, ips):
    ca_key, ca = directory/"manager-ca.key", directory/"manager-ca.crt"
    key, cert = directory/"manager-tls.key", directory/"manager-tls.crt"
    os.umask(0o077)
    if not ca.is_file() or not ca_key.is_file():
        openssl("req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1",
                "-nodes", "-sha256", "-days", "1825", "-subj", f"/CN=Aqua Manager CA {host}",
                "-addext", "basicConstraints=critical,CA:TRUE,pathlen:0",
                "-addext", "keyUsage=critical,keyCertSign,cRLSign", "-keyout", ca_key, "-out", ca)

    with tempfile.TemporaryDirectory() as temp:
        request = Path(temp)/"manager.csr"
        extensions = Path(temp)/"extensions"
        domains = ",".join([f"DNS:{host}", *(f"IP:{value}" for value in ips.values())])
        extensions.write_text(
            "basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\n"
            f"extendedKeyUsage=serverAuth\nsubjectAltName={domains}\n"
        )
        openssl("req", "-new", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1",
                "-nodes", "-subj", f"/CN={host}", "-keyout", key, "-out", request)
        openssl("x509", "-req", "-in", request, "-CA", ca, "-CAkey", ca_key, "-CAcreateserial",
                "-days", "365", "-sha256", "-extfile", extensions, "-out", cert)
    return cert, key, ca


@contextmanager
def serve_binary(address, peer, compressed, chunk_size):
    if not address:
        yield "", []
        return
    local = ipaddress.IPv4Address(address)
    if not local.is_private or not peer:
        raise SystemExit("Local transfer requires a private Wi-Fi address and an active frame Wi-Fi IP.")
    resource = "/" + secrets.token_urlsafe(24)
    chunks = {f"{index:04}": compressed[offset:offset + chunk_size]
              for index, offset in enumerate(range(0, len(compressed), chunk_size))}

    class BinaryHandler(BaseHTTPRequestHandler):
        def do_GET(self):
            data = chunks.get(self.path.removeprefix(resource + "/")) if self.path.startswith(resource + "/") else None
            if self.client_address[0] != peer or data is None:
                self.send_error(404)
                return
            requested = self.headers.get("Range")
            if requested:
                match = re.fullmatch(r"bytes=(\d+)-", requested)
                if not match or int(match[1]) >= len(data):
                    self.send_error(416)
                    return
                start = int(match[1])
                self.send_response(206)
                self.send_header("Content-Range", f"bytes {start}-{len(data) - 1}/{len(data)}")
                data = data[start:]
            else:
                self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            try:
                self.wfile.write(data)
            except (BrokenPipeError, ConnectionResetError):
                pass

        def log_message(self, _format, *_args):
            pass

    with ThreadingHTTPServer((address, 0), BinaryHandler) as server:
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield f"http://{address}:{server.server_port}{resource}", [hashlib.sha256(chunk).hexdigest() for chunk in chunks.values()]
        finally:
            server.shutdown()
            worker.join()


def main():
    repo = Path(__file__).resolve().parent.parent
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("alias", help="OpenSSH alias from USB provisioning")
    parser.add_argument("--name", metavar="NAME")
    parser.add_argument("--album", default="/storage/emulated/0/Pictures/AquaFrame")
    parser.add_argument("--port", default=8787, type=int)
    parser.add_argument("--ssh-config", type=Path)
    parser.add_argument("--cert", type=Path, help="existing TLS certificate for the frame hostname")
    parser.add_argument("--key", type=Path, help="key for the TLS certificate")
    parser.add_argument("--local-transfer", metavar="HOST_WIFI_IP",
                        help="transfer the public binary over Wi-Fi and send all secrets through SSH")
    parser.add_argument("--persist", action="store_true", help="install the Android boot service after starting the manager")
    parser.add_argument("--persist-existing", action="store_true", help="install only the boot service for a manager already on the frame")
    parser.add_argument("--update-checksum", help="replace only the installed manager binary with this staged SHA-256")
    parser.add_argument("--install-boot-screen", action="store_true", help="install the Open Aqua Photos Android boot screen")
    parser.add_argument("--peer-wifi-ip", type=ipaddress.IPv4Address, help="known private Wi-Fi address of the frame")
    args = parser.parse_args()

    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.-]*", args.alias):
        parser.error("enter a configured SSH alias")
    name = args.name or args.alias
    if not args.album.startswith("/") or any(c in name + args.album for c in "\r\n\0"):
        parser.error("enter an absolute album path and a single-line frame name")
    if not 1024 <= args.port <= 65535 or bool(args.cert) != bool(args.key):
        parser.error("specify a valid port and, for TLS, both certificate and key")
    config = args.ssh_config or Path.home()/".ssh"/f"{args.alias}.conf"
    remote, host = device_paths(args.alias, config.expanduser())
    remote[1:1] = ["-o", "ServerAliveCountMax=8"]
    if args.install_boot_screen:
        asset = (repo/"provisioning/device/aqua-bootanimation.zip").read_bytes()
        digest = hashlib.sha256(asset).hexdigest()
        command = shlex.join(["su", "0", "/system/bin/sh", "-c", INSTALL_BOOT_SCREEN, "aqua-boot-screen", digest])
        try:
            result = subprocess.run([*remote, command], input=asset, timeout=90)
        except subprocess.TimeoutExpired:
            raise SystemExit("Could not confirm the boot screen installation.")
        raise SystemExit(result.returncode)
    if args.persist_existing:
        command = shlex.join(["su", "0", "/system/bin/sh", "-c", PERSIST_EXISTING])
        try:
            result = subprocess.run([*remote, command], input=(repo/"provisioning/device/aqua-manager.rc").read_bytes(), timeout=60)
        except subprocess.TimeoutExpired:
            raise SystemExit("Could not confirm the manager boot service installation.")
        raise SystemExit(result.returncode)
    if args.peer_wifi_ip and not args.peer_wifi_ip.is_private:
        parser.error("the frame’s Wi-Fi address must be private")
    peer = str(args.peer_wifi_ip) if args.peer_wifi_ip else ""
    binary = (repo/"frame-manager"/"bin"/"aqua-frame-manager").read_bytes()
    checksum = hashlib.sha256(binary).hexdigest()
    compressed = gzip.compress(binary, mtime=0)
    compressed_hash = hashlib.sha256(compressed).hexdigest()
    chunk_size = 128 * 1024
    if args.update_checksum is not None:
        if args.update_checksum != checksum:
            raise SystemExit("The staged manager changed before the update started.")
        if args.local_transfer and not peer:
            try:
                peer = frame_ips(remote).get("wlan0", "")
            except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
                raise SystemExit("Could not find the frame’s Wi-Fi address over SSH.")
        with serve_binary(args.local_transfer if peer else None, peer, compressed, chunk_size) as (binary_url, part_hashes):
            command = shlex.join(["su", "0", "/system/bin/sh", "-c", UPDATE, "aqua-manager",
                                  checksum, binary_url, str(len(part_hashes)), compressed_hash, *part_hashes])
            try:
                result = subprocess.run([*remote, command], input=b"" if binary_url else compressed, timeout=600)
            except subprocess.TimeoutExpired:
                raise SystemExit("The frame did not finish the update within ten minutes.")
            if result.returncode:
                raise SystemExit(f"Frame update failed with status {result.returncode}.")
        return
    ips = {"wlan0": peer} if peer else frame_ips(remote)
    if "wlan0" not in ips:
        raise SystemExit("No active Wi-Fi address was found. The TLS certificate needs the frame’s Wi-Fi IP.")

    token_dir = Path.home()/".config"/"open-aqua-photos"/args.alias
    token_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    token_path = token_dir/"manager-token"
    try:
        with os.fdopen(os.open(token_path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as token_file:
            token_file.write(secrets.token_urlsafe(32) + "\n")
    except FileExistsError:
        pass
    token = token_path.read_text().strip()
    if not re.fullmatch(r"[A-Za-z0-9_-]{43}", token):
        raise SystemExit(f"Invalid access key in {token_path}.")
    token_hash = hashlib.sha256(token.encode()).hexdigest()
    cert, key, ca = (args.cert, args.key, None) if args.cert else frame_certificate(token_dir, host, ips)
    with serve_binary(args.local_transfer, ips["wlan0"], compressed, chunk_size) as (binary_url, part_hashes), tempfile.TemporaryFile() as payload:
        with tarfile.open(fileobj=payload, mode="w" if binary_url else "w:gz", format=tarfile.USTAR_FORMAT) as archive:
            if not binary_url:
                add_data(archive, "aqua-frame-manager", binary)
            add_data(archive, "frame.conf", f"{host}\n{name}\n{args.album}\n{args.port}\n".encode())
            add_data(archive, "token.sha256", (token_hash + "\n").encode())
            add_data(archive, "start", (repo/"provisioning/device/aqua-manager-start").read_bytes())
            add_data(archive, "aqua-manager.rc", (repo/"provisioning/device/aqua-manager.rc").read_bytes())
            add_data(archive, "server.crt", cert.read_bytes())
            add_data(archive, "server.key", key.read_bytes())
        payload.seek(0)
        command = shlex.join(["su", "0", "/system/bin/sh", "-c", INSTALL, "aqua-manager",
                              checksum, "persist" if args.persist else "live", binary_url,
                              str(len(part_hashes)), compressed_hash, *part_hashes])
        print(f"Installing the manager on {host}", flush=True)
        try:
            result = subprocess.run([*remote, command], stdin=payload, timeout=600)
        except subprocess.TimeoutExpired:
            raise SystemExit("The frame did not finish installing within ten minutes.")
        if result.returncode:
            raise SystemExit(f"Frame installation failed with status {result.returncode}.")

    print(f"NetBird: https://{host}:{args.port}/")
    print(f"Wi-Fi: https://{ips['wlan0']}:{args.port}/")
    print(f"Browser username: aqua. Password file: {token_path}")
    if ca:
        print(f"Frame certificate authority: {ca}")


if __name__ == "__main__":
    main()
