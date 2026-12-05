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

/system/bin/sh -n aqua-netbird-start
/system/bin/sh -n aqua-key-ssh-start
install_file aqua-netbird-start /system/bin/aqua-netbird-start 0755
install_file aqua-netbird.rc /system/etc/init/aqua-netbird.rc 0644
install_file aqua-key-ssh-start /system/bin/aqua-key-ssh-start 0755
install_file aqua-key-ssh.rc /system/etc/init/aqua-key-ssh.rc 0644
sync
