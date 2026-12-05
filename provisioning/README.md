# Install Open Aqua Photos and NetBird over USB

The installer targets the Dragon Touch Modern 10 Aqua with an Allwinner A63, Android 7.1, and stock engineering firmware with root ADB and permissive SELinux. It installs the offline photo app and configures NetBird to start on wall power. An optional step repairs the vendor photo app with its signed update.

## Prepare the computer and network

1. Install [Android Platform Tools](https://developer.android.com/tools/releases/platform-tools), Python 3, Go 1.21 or newer, curl, and the NetBird client. Use macOS or Linux with Bash. Connect the computer's NetBird client to the network the frame will join.
2. In your NetBird dashboard, create a user group for frame administrators and a peer group for the frames. Create a **NetBird SSH** policy from the administrator group to the frame group. Select **Limited Access** and allow only the local username `shell` for that source group. Members of this group can become root on the frame with `su 0`. [NetBird SSH policies](https://docs.netbird.io/manage/peers/ssh)
3. Create a **one-off** setup key for each frame. Assign it to the frame peer group and leave **Ephemeral** off. You can also enroll in a browser and assign the peer to the group afterward. [NetBird setup keys](https://docs.netbird.io/manage/peers/register-machines-using-setup-keys)
4. Build and sign the APK using the [build instructions](../README.md), or have a signed APK for `org.openaquaphotos.frame` ready.

## Run the installer

Connect one frame at a time to wall power and plug a data-capable USB cable into the **internal USB-C port** on the mainboard. If the display goes black or cycles when you connect USB, unplug the cable, let the frame boot, and try another data cable or hub. The frame also needs working Wi-Fi for NetBird. [Dragon Touch disassembly video](https://youtu.be/ApQz6MUoYlE?t=37)

From the project root, run:

```sh
bash provisioning/deploy.sh --check
bash provisioning/deploy.sh
```

The installer asks for your NetBird **HTTPS management URL**, such as `https://netbird.example.org` or `https://api.netbird.io` for NetBird Cloud. Use the management endpoint configured in your NetBird client. Enter a unique frame name and then enter the one-off key in the hidden prompt, or press Return for browser enrollment. The installer prints any browser enrollment instructions it receives from the frame.

Use `--apk /absolute/path/to/aqua-photos.apk` to select a signed build. Use `--repair-stock` if the vendor photo app crashes. The installer downloads the official NetBird release, checks its SHA-256 digest, and builds the DNS helper on the computer. With `--repair-stock`, it also fetches the vendor repair archive, verifies the known APKs, and applies the APK Android accepts for the installed vendor app. Set `AQUA_VENDOR_ZIP` to an absolute path to use an existing copy of the official archive. [Dragon Touch repair instructions](https://support.dragontouch.com/hc/en-us/articles/51897721738777-Tutorial-for-Repairing-Ourphoto-Frame-CloudPhotoFrame-has-stopped-Blue-or-Grey-Screen) · [NetBird release and source](https://github.com/netbirdio/netbird/releases/tag/v0.84.1)

## Verify the frame

The installer prints the peer DNS name and IP discovered on your network. Copy photos to `/sdcard/Pictures/AquaFrame` and confirm that Aqua Photos can display them. With the SSH policy applied, unplug USB, power-cycle the frame on wall power, and test SSH from your computer. Replace `FRAME_DNS_NAME` with the name the installer printed.

```sh
netbird ssh shell@FRAME_DNS_NAME 'id; su 0 id'
```

Approve sign-in if prompted and look for `uid=2000(shell)` followed by `uid=0(root)`. Launch Aqua Photos over SSH with `am start -n org.openaquaphotos.frame/.FrameActivity`. During testing, the existing Home app still owns the Home button and starts on boot. [Rollout plan](../PLAN.md)

## Troubleshooting

- If ADB sees the matching engineering firmware without root, run `adb -d root` and retry preflight. If ADB cannot see the frame, check the cable, hub, and port.
- If enrollment takes longer than the installer’s wait, check Wi-Fi and the peer in your NetBird dashboard. Retry with the same name and management URL to preserve the peer identity. Use a fresh setup key only if the peer never enrolled.
- If the frame appears online but SSH fails, check that the peer belongs to the destination group and that your NetBird account belongs to the source group.
- To use a different ADB or NetBird executable, set `AQUA_ADB` or `AQUA_NETBIRD`. Set `AQUA_ADB_PORT` only when you use a separate ADB daemon.
