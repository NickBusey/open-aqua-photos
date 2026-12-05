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
    result=$?
    trap - EXIT
    if [ "${migration_pending:-false}" = true ] && ! rollback_signing_migration; then
        printf 'APK recovery needs attention. Backups are in %s.\n' "$migration_backup" >&2
        result=1
    fi
    rm -f "$apk"
    rmdir "$work"
    exit "$result"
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
start_frame() {
    component=.FrameActivity
    if [ "${was_home:-false}" = true ]; then component=.Home; fi
    am start -n "$package/$component"
}
if output=$(pm install -r -g "$apk" 2>&1) && printf '%s\n' "$output" | grep -qx Success; then
    printf '%s\n' "$output"
elif [ "${3:-}" = migrate ] && printf '%s\n' "$output" | grep -q 'INSTALL_FAILED_UPDATE_INCOMPATIBLE'; then
    migrate_signing_key
else
    printf '%s\n' "$output" >&2
    exit 1
fi
installed=$(dumpsys package "$package" |
    sed -n 's/^[[:space:]]*versionCode=\([0-9][0-9]*\).*$/\1/p' | head -n 1)
[ "$installed" = "$version" ] || { echo 'Installed version could not be confirmed.' >&2; exit 1; }
enable_wifi_return_button
if $resume; then start_frame; fi
migration_pending=false
printf 'Verified %s version code %s.\n' "$package" "$installed"
