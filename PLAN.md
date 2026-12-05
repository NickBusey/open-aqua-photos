# Open Aqua Photos plan

Build and maintain an offline photo frame for the Dragon Touch Modern 10 Aqua. The current hardware runs Android 7.1.2 on a 64-bit Allwinner A63, with a 2048×1536 display. Keep each frame usable on wall power with no computer attached.

## 1. Repair the stock frame

For units showing `CloudPhotoFrame has stopped`, use the signed Dragon Touch CloudPhotoFrame 1.1.43.11 update as an in-place repair. Connect one frame at a time through its internal USB-C service port using the data cable and hub that enumerate it reliably. Leave the existing local photos available for import. The source for the macOS installer is in [provisioning](provisioning/README.md).

## 2. Iterate over USB

- Build an APK compatible with API 25, install it on the test frame with `adb install -r`, launch Aqua Photos directly, and use `adb logcat` to diagnose failures.
- Use the same app package and signing key for every update. Store the signing key separately.
- Verify the slideshow with Wi-Fi off and test pause, next, settings, image orientation, and recovery after an unreadable file. Test an actual SD card and portrait orientation before relying on those features.
- Keep CloudPhotoFrame as Android Home during iteration. Start with local images in `/sdcard/Pictures/AquaFrame`.

## 3. Switch Home after validation

Enable Aqua Photos’ Home activity and make it the default on the test frame when the offline slideshow is ready. Verify a full wall-power cycle with USB unplugged. Check that Aqua Photos opens the expected album and continues advancing. Record the procedure to switch Home back to CloudPhotoFrame and verify that procedure on the test unit.

## 4. Deploy over NetBird

- Enroll each frame under a unique peer name. Use the Android startup service so the frame reconnects on wall power.
- Restrict the NetBird SSH policy to the intended administrator account and the Android `shell` login. Use `su 0` for administrative commands. Verify `id; su 0 id` over the overlay after a power cycle.
- Stream the signed APK over a non-interactive NetBird SSH session into a temporary file. Verify its SHA-256 digest before running `su 0 pm install -r`. Verify the installed version and launch it. Exercise this first on the test frame, then roll out one frame at a time.
- Keep the original photo library available until the imported album is verified on each frame. Convert HEIF photos to a supported format when needed. Keep videos in the original library.

## Validation status

The prototype was tested over USB on an Android 7.1.2 Aqua. The local slideshow worked with Wi-Fi disabled, and the startup service and SSH root access were verified on hardware. The public installer has an operator-supplied management URL, network-specific SSH policy, and its own package ID. Validate the full public installer on a newly prepared frame before rolling it out. The first installation as Android Home, a physical SD card, and an APK install over NetBird SSH also remain to be tested.
