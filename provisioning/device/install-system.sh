#!/system/bin/sh
set -eu
cd /data/misc/aqua-netbird/staging

install_file() {
    source=$1
    target=$2
    mode=$3
    cp "$source" "$target.aqua-tmp"
    chown 0:0 "$target.aqua-tmp"
    chmod "$mode" "$target.aqua-tmp"
    chcon u:object_r:system_file:s0 "$target.aqua-tmp"
    cmp "$source" "$target.aqua-tmp"
    mv -f "$target.aqua-tmp" "$target"
}

if [ -e /system/etc/passwd ] || [ -L /system/etc/passwd ]; then
    cmp passwd /system/etc/passwd || { echo 'The frame already has a different passwd file.' >&2; exit 1; }
fi
/system/bin/sh -n aqua-netbird-start
install_file passwd /system/etc/passwd 0644
install_file aqua-netbird-start /system/bin/aqua-netbird-start 0755
install_file aqua-netbird.rc /system/etc/init/aqua-netbird.rc 0644
sync
