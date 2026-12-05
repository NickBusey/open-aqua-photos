# Aqua Frame Status

A SvelteKit 3 and Wails 3 desktop app for checking and setting up Open Aqua Photos frames. The dashboard lists configured hosts at launch and updates each row as its SSH check finishes. Each frame is polled every five seconds, with one check at a time per host. **Open SSH** starts an interactive session in your external terminal.

## Run locally

Install Go 1.26 or later, Node.js 22.17 or later, OpenSSH, and the [Wails platform prerequisites](https://v3.wails.io/getting-started/installation/). External terminal actions use Terminal on macOS or `x-terminal-emulator` on Linux.

From the repository root:

```sh
cd frame-status
npm --prefix frontend ci
npm --prefix frontend run build
go run .
```

## Set up a frame

Install Android Platform Tools and the other [USB provisioning prerequisites](../provisioning/README.md). Connect the frame by USB. In **USB setup**, select the detected device and choose the setup options. **Run setup in Terminal** opens the installer for live output and interactive prompts, including the hidden NetBird enrollment key. The dashboard adds the frame automatically after setup.

The app finds ADB on your PATH, in the configured Android SDK, or at the standard Android SDK location on macOS. Set `AQUA_ADB` to use a different executable. Start the app from `frame-status` or set `AQUA_PROVISIONING_DIR` to the absolute path of the checkout’s `provisioning` directory.

## Add an existing frame

Copy [frames.example.json](frames.example.json) to `frames.json` and supply the existing OpenSSH alias and optional `sshConfig` path for each frame. With no per-frame config, the app uses `AQUA_SSH_CONFIG` if set or the system OpenSSH configuration. Set `AQUA_FRAMES_FILE` to use a different inventory.

The app connects as `shell` using the configured key and a pinned host key. Keep the computer on the same NetBird network, with TCP 2222 allowed to the frame. Each SSH check has a 12-second timeout and reads uptime, CPU usage and load, memory, internal storage, temperature, Android version, and the last available light reading. The stock Aqua firmware’s memory usage is estimated from free memory and reclaimable cache. For an encrypted key, load it into your SSH agent to enable noninteractive checks.
