# Aqua Mail Import

A small Linux service that watches an email inbox and sends emailed photos to Aqua frames. Each sender's address decides which frames get their photos, so family members can email a shared address and have photos appear on the right frames.

It checks the mailbox over IMAP once a minute and uploads JPEG, PNG, and WebP attachments through each frame's [manager API](../frame-manager/README.md). It credits the photo to the sender in the frame's photo info. It needs Go 1.26 or later to build and frame manager 0.1.9 or later on each frame.

## How it decides what to import

- **Only listed senders.** Mail from any address or domain not in `senders` is ignored and moved to `rejectedMailbox` if one is set. An exact address takes precedence over a domain entry such as `@family.example`.
- **Only verified senders.** A From address is easy to forge, so the sender must pass DMARC, or have a DKIM signature from the same domain, as reported in the `Authentication-Results` header your mail provider adds. Messages that fail are rejected and logged with the reason.
- **Only photos.** Attachments are checked by content, not filename. HEIC photos, videos, and PDFs are skipped. Images under 600 pixels on their longest edge, such as signature logos, are also skipped.
- **Only new mail.** On first start, the service records the newest message and imports only mail that arrives after it. Set `importExisting` to `true` before the first start to import the mailbox's current messages too.

Photos are named after their sent date, their original filename, and a short digest, for example `Email/2026-12-18 IMG_1234 9a62cb.jpg`. A photo that is already on the frame under that name is not sent again.

When every frame has the photos, the message is marked as read and moved to `importedMailbox` if one is set. If a frame is offline, the message stays unread and the service retries that frame with backoff up to once an hour, for 7 days by default. Frames that already received the photos are not sent them again.

## Install on a Linux server

The server needs to reach each frame's manager URL, so put it on the same NetBird network or on the frames' Wi-Fi network.

1. Build the program on any computer with Go. Use `GOARCH=arm64` for a Raspberry Pi or other ARM server.

   ```sh
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C mail-import build -trimpath -ldflags='-s -w' -o ../build/aqua-mail-import .
   ```

2. Copy `build/aqua-mail-import`, `mail-import/aqua-mail-import.service`, and `mail-import/config.example.json` to the server. Then, on the server, run:

   ```sh
   sudo install -m 0755 aqua-mail-import /usr/local/bin/
   sudo useradd --system --no-create-home --shell /usr/sbin/nologin aqua-mail
   sudo install -d -m 0750 -o root -g aqua-mail /etc/aqua-mail-import
   sudo install -m 0640 -o root -g aqua-mail config.example.json /etc/aqua-mail-import/config.json
   sudo install -m 0644 aqua-mail-import.service /etc/systemd/system/
   ```

3. Create an app password for the mailbox and save it on the server in `/etc/aqua-mail-import/imap-password`, owned by `root:aqua-mail` with mode `0640`. Gmail requires 2-Step Verification for app passwords. Use a dedicated mailbox, because the service marks messages as read and moves them.

4. Copy each frame's `manager-token` and `manager-ca.crt` from `~/.config/open-aqua-photos/FRAME_SSH_ALIAS/` on the computer that set up the frame. Put them in `/etc/aqua-mail-import/frames/FRAME_SSH_ALIAS/` on the server with the same owner and mode. The token can change and delete everything on its frame, so keep it readable only by `aqua-mail`.

5. Edit `/etc/aqua-mail-import/config.json` as described below. Then check the setup and start the service:

   ```sh
   sudo -u aqua-mail aqua-mail-import -config /etc/aqua-mail-import/config.json -check
   sudo systemctl daemon-reload
   sudo systemctl enable --now aqua-mail-import
   journalctl -u aqua-mail-import -f
   ```

   `-check` signs in to the mailbox and asks each frame used by a sender for its status, without importing anything. To run a single import pass by hand, stop the service and use `-once`.

## Configuration

Relative paths are resolved from the configuration file's folder. The [example](config.example.json) is a complete starting point.

| Setting | Purpose |
| --- | --- |
| `imap.address` | Mail server as `host:port`, such as `imap.gmail.com:993` or `imap.fastmail.com:993` |
| `imap.security` | `tls` (default, port 993), `starttls` (usually port 143), or `none` for a server on the same computer |
| `imap.caFile` | Certificate authority for a server with its own certificate, such as Proton Mail Bridge |
| `imap.username`, `imap.passwordFile` | Mailbox login. The password file holds only the password. |
| `imap.mailbox` | Folder to watch. Defaults to `INBOX`. |
| `imap.importedMailbox`, `imap.rejectedMailbox` | Optional folders, or Gmail labels, for handled and refused messages. They are created if missing. Without them, messages stay in place. |
| `imap.markSeen` | Mark handled messages as read. Defaults to `true`. |
| `trustedAuthServIds` | Server names your provider writes at the start of its `Authentication-Results` headers, such as `mx.google.com`. Use `*.example.com` for a provider whose receiving server name varies. |
| `allowUnauthenticatedSenders` | Accept any matching From address without checking the provider's results. Anyone who learns a listed address could then put photos on your frames. |
| `senders` | `address` (an address or `@domain`), the frame `host` names to send to, and an optional `name` to credit. Without a `name`, the sender's display name is used. |
| `frames` | Frames in the dashboard's [`frames.json` format](../frame-status/frames.example.json). Only frames with `apiUrl` and `apiTokenFile` can receive photos. |
| `framesFile` | Optional path to a `frames.json` to load instead of, or in addition to, `frames` |
| `albumFolder` | Album subfolder for emailed photos, such as `Email`. Defaults to the top of the album. |
| `minimumEdgePixels` | Skip smaller images. Defaults to `600`. Set it to `0` to keep every image. |
| `pollSeconds` | How often to check the mailbox. Defaults to `60`, minimum `15`. |
| `retryHours` | How long to keep retrying an offline frame. Defaults to `168` (7 days). |
| `importExisting` | Import messages already in the mailbox on the very first start |
| `stateFile` | Where progress is saved. The example uses the service's `/var/lib/aqua-mail-import/state.json`, so `-once` and the service share it. |

### Find your provider's trusted server name

Open a message that reached the mailbox from outside, show its original source or headers, and find the topmost `Authentication-Results:` line. Copy the name before the first semicolon, for example `mx.google.com` in `Authentication-Results: mx.google.com; dkim=pass …`. Some providers add a separate header for each check. List each of those names. If the receiving server name changes from message to message, use a pattern such as `*.messagingengine.com`.

Each listed name or pattern uses only its topmost header, which the provider adds on arrival. A copy forged inside a sent message appears below it and is ignored. List only names that your provider adds to every message.

## Develop

```sh
go -C mail-import test ./...
```

The tests run the importer against an in-memory IMAP server.
