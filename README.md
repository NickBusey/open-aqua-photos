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

## Planned Features
Check the [plan](PLAN.md)

## Set up and check frames

Use the [desktop dashboard](frame-status/README.md) to provision frames over USB, check uptime, and open an SSH terminal. Open a [frame’s management page](frame-manager/README.md) over Wi-Fi or NetBird to manage its album directly.

## Use the slideshow

Grant access to photos on first launch. The default folder is `/sdcard/Pictures/AquaFrame`. Copy photos into that folder over USB, or use **Choose folder** to select an album already on the frame. Mounted removable volumes with a standard Android volume ID appear in the folder picker. You can also enter a full path.

Tap a photo to show the controls, or swipe anywhere on it to move between photos. In **Settings** you can:

- Play in folder order, newest file first, or shuffle. Shuffle keeps the same sequence when the app rescans, so **Previous** returns to the preceding photo.
- Set the time per photo from 5 seconds to 24 hours and choose an instant cut or a fade.
- Fit the entire photo or fill the screen.
- Show the local date and time over the slideshow.
- Keep system brightness, choose a manual level, or use the ambient-light sensor when Android exposes one. Brightness applies while Aqua Photos is open.
- Optional display schedule: dim from sunset to sunrise at the weather location, go dark between set times (default 9 PM to 6 AM), and wake dimmed for five minutes when tapped.

The app remembers the folder, settings, and last photo. It rescans the selected folder while open.

The build installs as a separate app for USB testing. Its Android Home entry is disabled by default. On a frame where the vendor app is already the default Home app, the Home button returns to the vendor app.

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
