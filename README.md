# Open Aqua Photos

<p>
  <img src="docs/dashboard-frames.png" alt="Desktop dashboard listing three online frames, each with its current photo" width="49%">
  <img src="docs/dashboard-frame-detail.png" alt="Frame details showing playback controls, SSH, VNC, and manager buttons, live measurements, and the photo album" width="49%">
</p>

A local photo slideshow for the Dragon Touch Modern 10 Aqua. It runs on Android 7.1 and reads JPEG, PNG, and WebP images from a folder on the frame. No account is required.

## Features

- Remote access and management via optional NetBird
- Remote SSH and VNC access
- Remote app updates
- Weather widgets
- Home Assistant integration
- Email photos to frames, routed by sender

## Planned Features
Check the [plan](PLAN.md)

## Set up and check frames

Use the [desktop dashboard](frame-status/README.md) to provision frames over USB, check uptime, and open an SSH terminal. Open a [frame’s management page](frame-manager/README.md) over Wi-Fi or NetBird to manage its album directly.

To let family members email photos to their frames, run [Aqua Mail Import](mail-import/README.md) on an always-on Linux server. It sends each listed sender’s photos to the frames you choose for that sender.

## Use the slideshow

Grant access to photos on first launch. The default folder is `/sdcard/Pictures/AquaFrame`. Copy photos into that folder over USB, or use **Choose folder** to select an album already on the frame. Mounted removable volumes with a standard Android volume ID appear in the folder picker. You can also enter a full path.

Tap a photo to show the controls, or swipe left or right to move between photos. In **Settings** you can:

- Play in folder order, newest file first, or shuffle. Shuffle keeps the same sequence when the app rescans, so **Previous** returns to the preceding photo.
- Set the time per photo from 5 seconds to 24 hours and choose an instant cut or a fade.
- Fit the entire photo or fill the screen.
- Show the local date and time over the slideshow.
- Keep system brightness, choose a manual level, or use the ambient-light sensor when Android exposes one. Brightness applies while Aqua Photos is open.
- The optional display schedule dims the frame from sunset to sunrise at the weather location and turns it off between set times (default 9 PM to 6 AM). A tap wakes it dimmed for five minutes. The scheduled wake also clears any earlier remote screen-off command.

The app remembers the folder, settings, and last photo. It rescans the selected folder while open.

The build installs as a separate app for USB testing. Its Android Home entry is disabled by default. On a frame where the vendor app is already the default Home app, the Home button returns to the vendor app.

### Home Assistant dashboard

Swipe down on a photo or the empty album screen. The first swipe opens setup. After setup, swipe down to open the dashboard and tap **‹ Photos** or Android Back to return. Photo advancement and motion playback stop while the dashboard is open. The dashboard closes on scheduled sleep or when Aqua Photos goes into the background.

**Use native tiles on stock frames.** Install Aqua Photos 0.2.23 or later. For easier setup, use **Slideshow settings** in the management app with frame manager 0.1.12 or later. You can also use **Settings → Home Assistant dashboard** directly on the frame.

1. Enter a Home Assistant server URL reachable from the frame, for example `https://home.example.com` or `http://192.168.1.20:8123`. Leave off the dashboard path.
2. Enter up to 24 entity IDs in display order, separated by commas. Try `light.desk, switch.fan, sensor.living_room_temperature` with IDs from your own instance.
3. In the Home Assistant user profile, open **Security → Long-lived access tokens**, create a token and paste it into the password field. Save the settings. The frame uses the [Home Assistant REST API](https://developers.home-assistant.io/docs/api/rest/) independently of MQTT.

Tiles refresh every 15 seconds while open. Tap a light or switch to turn it on or off. Other entities show their current state. **Reload** requests an immediate refresh. To replace a saved token, paste a new one. A blank token keeps the previous token only for the same URL. Clear the dashboard on the frame or clear all three fields in the manager to remove it.

Use a dedicated non-admin Home Assistant account. Anyone at the frame can use the displayed controls. The token carries the account's permissions and is saved in the app’s private preferences. Prefer HTTPS since plain HTTP exposes the token to anyone who can observe the connection. Revoke the token in Home Assistant before handing off the frame.

**Use an existing web dashboard on compatible devices.** Enter the full dashboard URL, such as `https://home.example.com/lovelace/0`, leave entity IDs and token blank, and sign in on the frame. Use the final URL because navigation to other servers or ports is restricted. Sign out before clearing the URL. Clearing it leaves the WebView login intact. Stock frames with WebView 52 are below [Home Assistant’s browser requirements](https://www.home-assistant.io/blog/2026/11/04/release-202611/) and should use native tiles.

## Build and install over USB

The build requires JDK 17, an Android SDK platform JAR (tested with Android 34), and Android SDK Build-Tools (tested with 36.0.0). Set these environment variables before running `./build.sh`.

| Variable | Value |
| --- | --- |
| `JAVA_HOME` | Path to the JDK |
| `ANDROID_JAR` | Path to the Android SDK platform's `android.jar` |
| `ANDROID_BUILD_TOOLS` | Path to the SDK build-tools directory |
| `AQUA_KEYSTORE` | Path to a keystore containing the `aqua-photos` signing alias |
| `AQUA_KEY_PASS_FILE` | Path to a private file containing the keystore password |

Generate a signing key once if you do not already have one. Run these commands from the project root after setting `JAVA_HOME` and the two Android SDK variables.

```sh
umask 077
mkdir -p "$HOME/.local/share/open-aqua-photos"
export AQUA_KEYSTORE="$HOME/.local/share/open-aqua-photos/signing.p12"
export AQUA_KEY_PASS_FILE="$HOME/.local/share/open-aqua-photos/password"
if [ ! -e "$AQUA_KEYSTORE" ]; then
  [ -e "$AQUA_KEY_PASS_FILE" ] || openssl rand -hex 32 > "$AQUA_KEY_PASS_FILE"
  "$JAVA_HOME/bin/keytool" -genkeypair -keystore "$AQUA_KEYSTORE" \
    -storetype PKCS12 -storepass:file "$AQUA_KEY_PASS_FILE" \
    -alias aqua-photos -keyalg RSA -keysize 2048 -validity 9125 -dname 'CN=Open Aqua Photos'
fi
./build.sh
```

The build writes `build/aqua-photos.apk`. Store the signing key and password separately from the project and reuse the key for updates.

On a Mac with ADB on its path and just the test frame connected by USB, run:

```sh
adb -d install -r build/aqua-photos.apk
adb -d shell am start -n org.openaquaphotos.frame/.FrameActivity
adb -d shell mkdir -p /sdcard/Pictures/AquaFrame
adb -d push /path/to/photos/. /sdcard/Pictures/AquaFrame/
```

See the [development and rollout plan](PLAN.md) and the [frame provisioning instructions](provisioning/README.md).
