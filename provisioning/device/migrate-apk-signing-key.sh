#!/system/bin/sh

migration_backup=
migration_pending=false
was_home=false

restore_migrated_data() {
    uid=$(dumpsys package "$package" |
        sed -n 's/^[[:space:]]*userId=\([0-9][0-9]*\).*$/\1/p' | head -n 1)
    [ -n "$uid" ] || { echo 'Could not identify the installed app user.' >&2; return 1; }
    for name in shared_prefs files databases; do
        [ -d "$migration_backup/$name" ] || continue
        cp -pR "$migration_backup/$name" "$private_data/" || return
        chown -R "$uid:$uid" "$private_data/$name" || return
        /system/bin/restorecon -R "$private_data/$name" || return
    done
    for name in data media obb; do
        [ -d "$migration_backup/external-$name" ] || continue
        target=/storage/emulated/0/Android/$name/$package
        mkdir -p "$target" || return
        cp -R "$migration_backup/external-$name/." "$target/" || return
    done
    if $was_home; then
        pm enable --user 0 "$package/.Home" || return
        cmd package set-home-activity --user 0 "$package/.Home" || return
        cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.HOME |
            grep -Fx "$package/.Home" || return
    fi
}

rollback_signing_migration() {
    current_path=$(pm path "$package" || true)
    if [ -z "$current_path" ] || ! /sbin/busybox cmp -s "${current_path#package:}" "$migration_backup/previous.apk"; then
        if [ -n "$current_path" ]; then pm uninstall "$package" | grep -qx Success || return; fi
        pm install -g "$migration_backup/previous.apk" | grep -qx Success || return
    fi
    restore_migrated_data || return
    if $resume; then start_frame || return; fi
    echo 'Restored the previous APK and app data.'
}

migrate_signing_key() {
    private_data=/data/data/$package
    [ -d "$private_data" ] || { echo 'Could not find the installed app data.' >&2; return 1; }
    users=$(pm list users | grep -c 'UserInfo{') || return
    [ "$users" = 1 ] || { echo 'The signing migration requires a single Android user.' >&2; return 1; }
    installed_apk=$(pm path "$package")
    case "$installed_apk" in
        package:/data/app/*/base.apk) installed_apk=${installed_apk#package:} ;;
        *) echo 'Could not identify a single installed APK to back up.' >&2; return 1 ;;
    esac
    [ -f "$installed_apk" ] || return 1
    home=$(cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.HOME)
    if printf '%s\n' "$home" | grep -qx "$package/.Home"; then was_home=true; fi

    am force-stop "$package"
    backups=/data/misc/aqua-netbird/apk-signing-backups
    mkdir -p "$backups"
    migration_backup=$(/sbin/busybox mktemp -d "$backups/migration.XXXXXXXX")
    cp "$installed_apk" "$migration_backup/previous.apk"
    cmp "$installed_apk" "$migration_backup/previous.apk"
    for name in shared_prefs files databases; do
        if [ -d "$private_data/$name" ]; then cp -pR "$private_data/$name" "$migration_backup/"; fi
    done
    for name in data media obb; do
        source=/storage/emulated/0/Android/$name/$package
        if [ -d "$source" ]; then cp -R "$source" "$migration_backup/external-$name"; fi
    done
    sync
    printf 'Previous APK and app data backed up to %s.\n' "$migration_backup"

    migration_pending=true
    if ! pm uninstall "$package" | grep -qx Success; then
        echo 'Android could not remove the previous APK.' >&2
        return 1
    fi
    pm install -g "$apk" | grep -qx Success || return 1
    restore_migrated_data || return 1
    echo 'Installed the APK with the shared signing key and restored the app data.'
}
