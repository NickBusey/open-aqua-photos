#!/system/bin/sh
set -eu

storage=/storage/emulated/0
source=$storage/CloudAlbum
album=$storage/Pictures/AquaFrame
mkdir -p "$album"
if [ ! -d "$source" ]; then
    echo 'No CloudPhotoFrame album found to import.'
    exit 0
fi

busybox=/sbin/busybox
staging=$("$busybox" mktemp -d "$album/.aqua-import.XXXXXX")
trap 'rm -f "$staging/photos" "$staging/photo"; rmdir "$staging"' EXIT
trap 'exit 1' HUP INT TERM

imported=0
existing=0
for folder in cloud local; do
    original=$source/$folder
    [ -d "$original" ] || continue
    "$busybox" find "$original" -type d -name '.*' -prune -o -type f -print0 >"$staging/photos"
    while IFS= read -r -d '' photo; do
        case "${photo##*/}" in
            .*) continue ;;
            *.[jJ][pP][gG]|*.[jJ][pP][eE][gG]|*.[pP][nN][gG]|*.[wW][eE][bB][pP]) ;;
            *) continue ;;
        esac
        target=$album/CloudPhotoFrame/${photo#"$source"/}
        if [ -e "$target" ] || [ -L "$target" ]; then
            existing=$((existing + 1))
            continue
        fi

        mkdir -p "${target%/*}"
        cp "$photo" "$staging/photo"
        "$busybox" touch -r "$photo" "$staging/photo"
        "$busybox" mv -n "$staging/photo" "$target"
        if [ -e "$staging/photo" ]; then
            existing=$((existing + 1))
        else
            imported=$((imported + 1))
        fi
    done <"$staging/photos"
done
printf 'CloudPhotoFrame photos: %s imported, %s already present.\n' "$imported" "$existing"
