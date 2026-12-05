#!/system/bin/sh
set -eu

aqua=org.openaquaphotos.frame
vendor=com.idwell.cloudframe
pm enable --user 0 "$aqua/.Home"
cmd package set-home-activity --user 0 "$aqua/.Home"
if pm path "$vendor" | grep -q '^package:'; then
    pm disable-user --user 0 "$vendor"
    cmd package set-home-activity --user 0 "$aqua/.Home"
fi
cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.HOME |
    grep -Fx "$aqua/.Home"
