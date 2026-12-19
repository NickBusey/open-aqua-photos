# Aqua Frame Manager

Each Aqua Frame hosts a SvelteKit 3 management page and an HTTPS API. Use the browser on the same Wi-Fi network or over NetBird. Each frame has its own password and keeps the working copy of its album.

When a frame is asleep, click **Wake** beside **Screen off** in **Now playing**. This requires frame manager 0.1.13 or later. During scheduled sleep the display wakes dimmed for five minutes, just like a tap on the frame. The slideshow keeps its previous play or pause state.

## Build and install

Build with Node.js 22.17 or later and Go 1.26 or later. The frame needs the stock Android 7.1 engineering build, NetBird, and the key-authenticated SSH profile from [USB provisioning](../provisioning/README.md).

```sh
npm --prefix frame-manager/frontend ci
npm --prefix frame-manager/frontend run build
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go -C frame-manager build -trimpath -ldflags='-s -w' -o bin/aqua-frame-manager .
python3 provisioning/install-frame-manager.py FRAME_SSH_ALIAS --persist
```

The installer prints the Wi-Fi and NetBird URLs. On a shared Wi-Fi network, pass `--local-transfer YOUR_COMPUTER_WIFI_IP` to transfer the compressed program over Wi-Fi. The installer still sends configuration and keys over pinned SSH and verifies the program’s SHA-256 digest before starting it.

The app defaults to the Aqua Photos album at `/storage/emulated/0/Pictures/AquaFrame`. Set `--album` during installation if the frame plays photos from another folder.

## Sign in

Both URLs ask for the username `aqua` and the password in `~/.config/open-aqua-photos/FRAME_SSH_ALIAS/manager-token` on the computer that installed the manager. The installer generates a per-frame TLS certificate. To use the browser, trust the frame’s `manager-ca.crt` from the same folder on the client device, or supply a certificate and key from a CA your clients already trust. The generated certificate covers the NetBird hostname and the frame’s Wi-Fi IP at install time. If that IP changes, rerun the installer to update the certificate.

Use **Photo album** to browse, download, upload, rename, or move photos to Trash. Open **View Trash** to restore photos. Uploads accept JPEG, PNG, and WebP files up to 64 MiB each.

## Home Assistant

To display Home Assistant on the frame, use **Slideshow settings → Home Assistant dashboard**. Configure [native tiles or a web dashboard](../README.md#home-assistant-dashboard) and swipe down on the slideshow. This requires the updated Android app as well as the manager. The dashboard token is write-only in the settings API.

### Control the frame through MQTT

The manager can publish the frame to Home Assistant through an MQTT broker, such as Mosquitto. Open **Slideshow settings**, turn on **Home Assistant (MQTT)**, and enter the broker address, port, username, and password. Home Assistant’s MQTT integration then discovers the frame as a device. A blank password field keeps the saved password, and clearing the username also clears the password.

| Entity | Purpose |
|---|---|
| Current photo (image) | Optional JPEG preview of the selected slide, up to 384 pixels on its longest edge |
| Screen (light) | Turn the screen off or on, or set its brightness. Setting a brightness switches the frame to manual brightness. |
| Brightness mode (select) | System default, manual, or ambient light |
| Display schedule (switch) | Turn the display schedule on or off |
| Slideshow (switch), Next photo, Previous photo (buttons) | Control playback |
| Ambient light (sensor) | Light sensor reading in lux, updated every 30 seconds |
| Temperature, CPU usage, Album storage used (sensors) | Diagnostics |

To show the slide on a dashboard, enable **Share current photo** under **Home Assistant (MQTT)**, save, then select **Current photo** on the frame’s device in Home Assistant for a Picture Entity card. The image shows the photo without screen overlays. It becomes unavailable while the screen sleeps, sharing is off, or the photo cannot be read.

Sharing starts off. The manager sends JPEGs to `aqua/<device id>/current_photo` without MQTT retention. Anyone allowed to subscribe to that topic can view and save the images. Use a trusted network and broker. The manager refreshes the image on slide changes, after Home Assistant announces it is online, and every five minutes for late subscribers.

With Aqua Photos 0.2.25 or later, the next scheduled screen-on time clears a Home Assistant screen-off command, even before sunrise. With scheduling disabled, the frame stays dark until someone taps it, sends a wake command, or restarts Aqua Photos. Controls work while the slideshow is on screen. Topics use `aqua/<device id>/…`, and discovery uses `homeassistant/device/<device id>/config`.

## Fleet status API

Use the frame password as a bearer token for `GET /api/v1/status`. The response includes the API version, frame name, uptime, CPU, memory, album storage usage, temperature, and the last available light reading. A reading is omitted or null when Android does not expose it.

The Wails dashboard accepts `apiUrl`, `apiTokenFile`, an optional `apiCaFile`, and an optional `apiFallbackUrl` per frame in `~/.config/open-aqua-photos/frames.json`. It polls configured APIs independently and opens each frame’s manager in your browser. Keep a frame’s existing SSH profile for maintenance.
