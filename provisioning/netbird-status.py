"""Read the NetBird management URL or locate a named frame in client status."""

import ipaddress
import json
import re
import sys
from urllib.parse import urlsplit


def management_url(raw):
    parts = urlsplit(raw)
    host = parts.hostname
    if (parts.scheme != "https" or not host or parts.username is not None
            or parts.path not in ("", "/") or parts.query or parts.fragment):
        raise ValueError("Enter an HTTPS management URL with a host and optional port.")
    if ":" in host:
        ipaddress.IPv6Address(host)
        host = f"[{host}]"
    elif not re.fullmatch(r"[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?", host):
        raise ValueError("Enter an HTTPS management hostname or IP address.")
    port = parts.port
    if port == 0:
        raise ValueError("The management port must be greater than zero.")
    return f"https://{host}" + (f":{port}" if port not in (None, 443) else "")


def main():
    command, value = sys.argv[1:]
    if command == "url":
        print(management_url(value))
        return

    status = json.load(sys.stdin)
    if command == "current-url":
        management = status["management"]
        if not management["connected"]:
            raise ValueError("Connect this computer to NetBird first.")
        print(management_url(management["url"]))
        return
    if command == "network":
        management = status["management"]
        if not management["connected"] or management_url(management["url"]) != value:
            raise ValueError("Connect the computer's NetBird client to the same management URL.")
        return
    if command == "local-ip":
        print(ipaddress.IPv4Interface(status["netbirdIp"]).ip)
        return

    peers = status["peers"].get("details") or []
    matches = []
    for peer in peers:
        name = peer.get("fqdn", "").rstrip(".").lower()
        if name and name.split(".", 1)[0] == value:
            matches.append((name, peer.get("netbirdIp"), peer.get("status")))
    if len(matches) > 1:
        raise ValueError(f"Several peers match {value}. Choose a unique name.")
    if matches:
        name, address, state = matches[0]
        if command == "known":
            print(name)
        elif command == "connected" and address and state == "Connected":
            print(f"{name} {ipaddress.ip_address(address)}")


if __name__ == "__main__":
    try:
        main()
    except (KeyError, TypeError, ValueError) as error:
        sys.exit(str(error))
