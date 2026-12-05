#!/system/bin/sh
set -eu
umask 077

digest=$1
version=$2
package=org.openaquaphotos.frame
[ "$(id -u)" = 0 ] || { echo 'Root is required to install the APK.' >&2; exit 1; }

work=$(mktemp -d /data/local/tmp/open-aqua-update.XXXXXXXX)
apk=$work/update.apk
cleanup() {
    rm -f "$apk"
    rmdir "$work"
}
trap cleanup EXIT
trap 'exit 143' TERM INT HUP

cat >"$apk"
if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$apk")
else
    actual=$(/sbin/busybox sha256sum "$apk")
fi
if [ "${actual%% *}" != "$digest" ]; then
    echo 'APK checksum mismatch. Installation aborted.' >&2
    exit 1
fi

# The NetBird SSH session starts with a Linux login environment. Read Android's
# runtime variables from its init file so app_process can run pm and am.
if [ -r /init.environ.rc ]; then
    while read -r action name value; do
        [ "$action" = export ] || continue
        case "$name" in
            ANDROID_ROOT|ANDROID_ASSETS|ANDROID_DATA|ANDROID_STORAGE|EXTERNAL_STORAGE|ASEC_MOUNTPOINT|BOOTCLASSPATH)
                export "$name=$value"
                ;;
        esac
    done </init.environ.rc
fi
if [ -z "${ANDROID_ROOT:-}" ] || [ -z "${ANDROID_DATA:-}" ] || [ -z "${BOOTCLASSPATH:-}" ]; then
    echo 'Android runtime environment is missing. Check the firmware init configuration.' >&2
    exit 1
fi

resume=false
if dumpsys activity activities | grep -q "mResumedActivity:.* $package/"; then
    resume=true
fi
output=$(pm install -r -g "$apk") || { printf '%s\n' "$output" >&2; exit 1; }
printf '%s\n' "$output"
printf '%s\n' "$output" | grep -qx Success
installed=$(dumpsys package "$package" |
    sed -n 's/^[[:space:]]*versionCode=\([0-9][0-9]*\).*$/\1/p' | head -n 1)
[ "$installed" = "$version" ] || { echo 'Installed version could not be confirmed.' >&2; exit 1; }
if $resume; then
    am start -n "$package/.FrameActivity"
fi
printf 'Verified %s version code %s.\n' "$package" "$installed"
