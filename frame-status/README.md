# Aqua Frame Status

A SvelteKit 3 and Wails 3 desktop app for checking and setting up Open Aqua Photos frames. The dashboard lists configured hosts at launch and updates each row as its status check finishes. Each frame is polled every five seconds, with one check at a time per host. **Open SSH** starts an interactive session in your external terminal.

When a frame is asleep, click **Wake** beside **Screen off** in **Now playing**. This requires frame manager 0.1.13 or later. During scheduled sleep the display wakes dimmed for five minutes, just like a tap on the frame. The slideshow keeps its previous play or pause state.

## Run locally

Install Go 1.26 or later, Node.js 22.17 or later, OpenSSH, and the [Wails platform prerequisites](https://v3.wails.io/getting-started/installation/). External terminal actions use Terminal on macOS or `x-terminal-emulator` on Linux.

From the repository root, run `make app`. It installs the frontend dependencies and rebuilds the frontend only when they have changed, then launches the app. The equivalent manual steps are:

```sh
cd frame-status
npm --prefix frontend ci
npm --prefix frontend run build
go run .
```

## Set up a frame

Connect the frame by USB and complete the [USB provisioning prerequisites](../provisioning/README.md). Click **+** to open **USB setup**, select the frame, enter its name, and choose **Run setup in Terminal**. Aqua Photos at boot and VNC are enabled by default. The installer uses this computer’s connected NetBird server and builds a signed Aqua Photos APK if needed. It uses the same local signing key for future builds. Open **Advanced** to select an APK or SSH key or repair CloudPhotoFrame. The dashboard adds the frame after setup.

The dashboard shows installer output and offers an **Open NetBird sign-in** button when the frame needs browser enrollment. To skip browser sign-in, enter a one-off NetBird setup key under **Advanced**. For unattended launches, set `AQUA_NETBIRD_SETUP_KEY_FILE` to a private file containing the key before opening the dashboard.

USB setup uses an existing Android Debug Bridge (ADB) from your PATH or Android SDK. On macOS (Apple silicon or Intel) and 64-bit x86 Linux, the dashboard automatically downloads and caches ADB from Google if needed. That first download requires internet access. Set `AQUA_ADB` to use a specific executable.

The app finds the USB installer from the checkout. Set `AQUA_PROVISIONING_DIR` to point a standalone build at the installer directory.

## Add an existing frame

Use [frames.example.json](frames.example.json) as a template for `~/.config/open-aqua-photos/frames.json` and supply the existing OpenSSH alias and optional `sshConfig` path for each frame. With no per-frame config, the app uses `AQUA_SSH_CONFIG` if set or the system OpenSSH configuration. Set `AQUA_FRAMES_FILE` to use a different inventory.

For frames without a management API, the app checks status as `shell` using the configured key and a pinned host key. Keep the computer on the same NetBird network, with TCP 2222 allowed to the frame. Each SSH check has a 12-second timeout and reads uptime, CPU usage and load, memory, internal storage, temperature, Android version, and the last available light reading. The stock Aqua firmware’s memory usage is estimated from free memory and reclaimable cache. For an encrypted key, load it into your SSH agent to enable noninteractive checks.

## Use a frame-hosted manager

For a frame that runs [Aqua Frame Manager](../frame-manager/README.md), set `apiUrl` and `apiTokenFile` in the inventory. Set `apiCaFile` if the frame uses its own certificate authority. You can give the row a second HTTPS address with `apiFallbackUrl`, such as its NetBird URL when the primary URL uses Wi-Fi. **Open manager** opens the working address in your browser. The dashboard checks each frame independently and keeps using SSH for frames with no configured API.
