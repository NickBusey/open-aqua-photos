"""Write the OpenSSH profile and pin the host public key read over USB."""

import fcntl
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def write_private(path, contents):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False, mode="w") as temporary:
        try:
            temporary.write(contents)
            temporary.close()
            os.replace(temporary.name, path)
        finally:
            if os.path.exists(temporary.name):
                os.unlink(temporary.name)


def quoted(path):
    return '"' + str(path).replace("%", "%%").replace("\\", "\\\\").replace('"', '\\"') + '"'


def register(inventory, name, host, ssh_config, fqdn):
    inventory = Path(inventory)
    with inventory.with_name(inventory.name + ".lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        frames = json.loads(inventory.read_text()) if inventory.exists() else []
        for frame in frames:
            if frame["host"] in (host, fqdn):
                frame.pop("transport", None)
                frame.update(host=host, sshConfig=ssh_config)
                break
        else:
            frames.append(dict(name=name, host=host, sshConfig=ssh_config))
        write_private(inventory, json.dumps(frames, indent=2, ensure_ascii=False) + "\n")


def main():
    if sys.argv[1] == "--register":
        register(*sys.argv[2:])
        return
    alias, host, identity, public_key, config, known_hosts = sys.argv[1:]
    config, known_hosts = Path(config), Path(known_hosts)
    target = f"[{host}]:2222"
    key_type, key, *_ = Path(public_key).read_text().split()
    line = f"{target} {key_type} {key}\n"
    if known_hosts.exists():
        matches = subprocess.run(
            ["ssh-keygen", "-F", target, "-f", known_hosts],
            capture_output=True, text=True, check=False,
        ).stdout.splitlines()
        records = [record.split() for record in matches if not record.startswith("#")]
        if not records or any(record[1:3] != [key_type, key] for record in records):
            sys.exit(f"The USB host key differs from the pin in {known_hosts}. Verify the frame before replacing the pin.")
    else:
        write_private(known_hosts, line)

    write_private(config, f"""Host {alias}
    HostName {host}
    AddressFamily inet
    Port 2222
    User shell
    IdentityFile {quoted(identity)}
    IdentitiesOnly yes
    PreferredAuthentications publickey
    UserKnownHostsFile {quoted(known_hosts)}
    StrictHostKeyChecking yes
""")


if __name__ == "__main__":
    main()
