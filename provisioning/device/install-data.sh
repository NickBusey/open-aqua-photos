#!/system/bin/sh
set -eu
umask 077
cd /data/misc/aqua-netbird
if [ ! -d ssh-bin ]; then mkdir -m 0700 ssh-bin; fi
install_file() {
    cp "staging/$1" "$2.aqua-tmp"
    chmod 0700 "$2.aqua-tmp"
    cmp "staging/$1" "$2.aqua-tmp"
    mv -f "$2.aqua-tmp" "$2"
}
install_file netbird netbird
install_file dnsloop dnsloop
install_file android-ssh-launch ssh-bin/su
install_file android-ssh-launch ssh-bin/login
./netbird version
# shellcheck disable=SC2016 # Expand both id commands in the Android shell account.

ssh-bin/su - shell -c 'test "$(id -u)" = 2000 && test "$(su 0 id -u)" = 0'
