#!/system/bin/sh
set -eu
umask 077
cd /data/misc/aqua-netbird
install_file() {
    cp "staging/$1" "$2.aqua-tmp"
    chmod 0700 "$2.aqua-tmp"
    cmp "staging/$1" "$2.aqua-tmp"
    mv -f "$2.aqua-tmp" "$2"
}
install_file netbird netbird
install_file dnsloop dnsloop
ssh=/data/misc/aqua-key-ssh
mkdir -p "$ssh"
chmod 0700 "$ssh"
install_file aqua-key-sshd "$ssh/aqua-key-sshd"
for file in authorized-key admin-ip; do
    cp "staging/$file" "$ssh/$file.aqua-tmp"
    chmod 0600 "$ssh/$file.aqua-tmp"
    mv -f "$ssh/$file.aqua-tmp" "$ssh/$file"
done
touch native-tun
./netbird version
"$ssh/aqua-key-sshd" -host-key "$ssh/host-key" -print-host-key >"$ssh/host-key.pub"
# shellcheck disable=SC2016 # Evaluate both commands as Android's shell user.
/system/xbin/su 2000 /system/bin/sh -c 'test "$(id -u)" = 2000 && test "$(su 0 id -u)" = 0'
