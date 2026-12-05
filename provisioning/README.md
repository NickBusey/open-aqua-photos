# Install Open Aqua Photos and NetBird over USB

The installer targets the Dragon Touch Modern 10 Aqua with an Allwinner A63, Android 7.1, and stock engineering firmware with root ADB and permissive SELinux. It installs the offline photo app and starts NetBird and key-authenticated SSH when the frame boots. An optional step repairs the vendor photo app with its signed update.

## Prepare the computer and network

1. Install Python 3, Go 1.26 or newer, curl, OpenSSH, and the NetBird client. Use macOS or Linux with Bash. Connect the computer's NetBird client to the network the frame will join. For command-line use, install [Android Platform Tools](https://developer.android.com/tools/releases/platform-tools). The [desktop dashboard](../frame-status/README.md#set-up-a-frame) can fetch ADB automatically.
2. In your NetBird dashboard, allow **TCP 2222** from the administrator computers’ peer group to the frames’ peer group. Also allow **TCP 5900** for VNC, which is enabled by default in the dashboard. The frame accepts the configured SSH public key for the Android `shell` account, which can run administrative commands using `su 0`. [NetBird access policies](https://docs.netbird.io/manage/peers/access-control)
3. Create a **one-off** setup key for each frame. Assign it to the frame peer group and leave **Ephemeral** off. You can also enroll in a browser and assign the peer to the group afterward. [NetBird setup keys](https://docs.netbird.io/manage/peers/register-machines-using-setup-keys)
4. The installer builds a signed Aqua Photos APK if the project build is missing. On macOS (Apple silicon or Intel) and 64-bit x86 Linux, it downloads the JDK and Android build tools if needed. The signing key stays under `~/.local/share/open-aqua-photos` for future updates. To use your own tools or signing key, see the [build instructions](../README.md).

## Run the installer

Connect one frame at a time to wall power and plug a data-capable USB cable into the **internal USB-C port** on the mainboard. If the display goes black or cycles when you connect USB, unplug the cable, let the frame boot, and try another data cable or hub. The frame also needs working Wi-Fi for NetBird. [Dragon Touch disassembly video](https://youtu.be/ApQz6MUoYlE?t=37)

Connect the frame and use **USB setup** in the [desktop dashboard](../frame-status/README.md), or run the installer from the project root.

```sh
bash provisioning/deploy.sh --check
bash provisioning/deploy.sh
```

Enter a unique frame name. The installer uses the computer’s connected NetBird server by default. You can choose a server in the dashboard or pass `--management-url URL`. For unattended enrollment, set `AQUA_NETBIRD_SETUP_KEY_FILE` to a private file containing the one-off key. The dashboard otherwise uses browser enrollment. In the command-line installer, enter a one-off key at the hidden prompt or press Return to enroll in the browser. Use `--serial SERIAL` to select a frame if several are connected over USB.

The installer reuses or generates a dedicated Ed25519 client key. Use `--ssh-key /path/to/private-key` to choose an existing key. The frame receives the public key, and the installer reads the frame’s host public key over USB to pin it locally. It prints the SSH profile path and verifies uptime after setup.

Use `--apk /absolute/path/to/aqua-photos.apk` to select a signed build and `--make-home` to start Aqua Photos at boot. With `--repair-stock`, the installer verifies the vendor repair archive and applies the update Android accepts for the installed app. Set `AQUA_VENDOR_ZIP` to use a local archive. [Dragon Touch repair instructions](https://support.dragontouch.com/hc/en-us/articles/51897721738777-Tutorial-for-Repairing-Ourphoto-Frame-CloudPhotoFrame-has-stopped-Blue-or-Grey-Screen)

## Verify the frame

After a USB-free power cycle, wait for the frame to show as reachable and select **Open SSH** in the dashboard. From a terminal, substitute the printed profile path and its SSH alias.

```sh
ssh -F ~/.ssh/aqua-living-room.conf aqua-living-room 'id; su 0 id; cat /proc/uptime'
```

Look for `uid=2000(shell)`, followed by `uid=0(root)` and the frame’s uptime. Copy photos to `/sdcard/Pictures/AquaFrame` and confirm that Aqua Photos displays them.

## Enable VNC over NetBird

Run the installer from the computer you plan to use as a VNC client. In NetBird, allow TCP port 5900 from that computer’s peer group to the frame’s peer group. Connect the frame by USB and choose the command for your setup.

```sh
# New frame
bash provisioning/deploy.sh --vnc

# Frame already provisioned with deploy.sh
bash provisioning/enable-vnc.sh
```

At boot, the frame waits for NetBird and Android’s accessibility service so the viewer can send clicks as soon as VNC starts. The installer checks that the VNC port responds and Android reports remote input enabled. The video stream runs at 25% scale (512 × 384 on the Aqua) to reduce bandwidth. [droidVNC-NG release](https://github.com/bk138/droidVNC-NG/releases/tag/v2.22.3)

The frame accepts VNC only from the installing computer’s NetBird IPv4 address. If that address changes, reconnect the frame over USB and rerun `enable-vnc.sh` from the computer you want to allow.

Connect your VNC viewer to the frame’s printed NetBird address on port 5900. Read the generated password from the file path printed by the script. Keep that file private. The installer keeps the password when you rerun it on the same computer.

## Update Aqua Photos over NetBird

From a computer on the same NetBird network, set `ANDROID_BUILD_TOOLS` or put `apksigner` and `aapt2` on `PATH`. Use Python 3 and a signed APK for the public app package. Reuse the same signing key and increase the version code for a new release.

```sh
bash provisioning/remote-update.sh FRAME_SSH_ALIAS build/aqua-photos.apk
```

The updater uses the SSH profile in `~/.ssh/FRAME_SSH_ALIAS.conf` when present. Set `AQUA_SSH_CONFIG` to use a different profile. The updater verifies the APK’s SHA-256 digest on the frame before installing it, checks the installed version, and relaunches Aqua Photos if it was in the foreground. For a frame that still runs NetBird’s built-in SSH service, use `--netbird` with its peer DNS name.

## Troubleshooting

- If ADB sees the matching engineering firmware without root, run `adb -d root` and retry preflight. If ADB cannot see the frame, check the cable, hub, and port.
- If enrollment takes longer than the installer’s wait, check Wi-Fi and the peer in your NetBird dashboard. Retry with the same name and management URL to preserve the peer identity. Use a fresh setup key only if the peer never enrolled.
- If the frame appears online but SSH fails, check the TCP 2222 policy and the local SSH profile. If the SSH key has a passphrase, load it into your SSH agent before checking uptime.
- To use a different ADB or NetBird executable, set `AQUA_ADB` or `AQUA_NETBIRD`. Set `AQUA_ADB_PORT` only when you use a separate ADB daemon.
