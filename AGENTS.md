# Open Aqua Photos

## Build an Android update

1. For a new Android release, increase `android:versionCode` and update `android:versionName` in [AndroidManifest.xml](AndroidManifest.xml). Use a version code higher than the one installed on the target frames.
2. From the repository root, run `bash build.sh` with the JDK 17 and Android SDK paths from the [build instructions](README.md#build-and-install-over-usb). Sign with the shared Aqua Photos key already used by the frames. The default keystore and password file are `~/.local/share/open-aqua-photos/signing.p12` and `~/.local/share/open-aqua-photos/password`.

Set the toolchain and signing environment variables described in the README before building.

```sh
bash build.sh
"$ANDROID_BUILD_TOOLS/apksigner" verify --min-sdk-version 25 build/aqua-photos.apk
"$ANDROID_BUILD_TOOLS/aapt2" dump badging build/aqua-photos.apk | sed -n '1p'
```

Check that the output shows package `org.openaquaphotos.frame` and the intended version. Each successful build replaces `build/aqua-photos.apk`. The provisioning helper `python3 provisioning/prepare-apk.py` builds only when that APK is missing. Use `build.sh` for rebuilds.

## Make the build available to the management app

- **USB setup** in the desktop management app uses `build/aqua-photos.apk` from the checkout that contains its provisioning scripts. Use **Signed APK** under **Advanced** to select a different build.
- **Already provisioned frames** receive Android APK updates through the [SSH updater](provisioning/README.md#update-aqua-photos-over-netbird). Run the command below with the frame's configured SSH alias. The updater reports the installed Android version code.

```sh
bash provisioning/remote-update.sh FRAME_SSH_ALIAS build/aqua-photos.apk
```

The dashboard's **Update manager** and **Update all** buttons apply to the frame-hosted Go and Svelte management service. If a change also affects that service, run `npm --prefix frame-manager/frontend ci` if the frontend dependencies are missing. Then run `python3 provisioning/build-frame-manager.py` from the repository root to stage its binary and release manifest under `frame-manager/bin/`. The dashboard checks for a newer manager release on its next status poll.
