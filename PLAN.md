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
- Allow TCP 2222 over NetBird from the administrator computers to the frame group. Install a client public key for the Android `shell` login. Use `su 0` for administrative commands. Verify `id; su 0 id` over the overlay after a power cycle.
- Use the [NetBird updater](provisioning/README.md#update-aqua-photos-over-netbird) to transfer and verify the signed APK, install it in place, and confirm its version. Exercise it first on the test frame, then roll out one frame at a time.
- Keep the original photo library available until the imported album is verified on each frame. Convert HEIF photos to a supported format when needed. Keep videos in the original library.

## Vendor feature comparison

The Aqua manual documents fit/fill, playback order and timing, transitions, brightness, light-sensor adjustment, auto-rotation, scheduled display power, local media playback, and photo transfer. The stock Home screen also presents weather, date and time, alarms, video, music, and a photo collage. [Modern 10 Aqua manual](https://cdn.shopify.com/s/files/1/0671/4336/8882/files/modern10aquav1.pdf?v=1779785595#page=8)

| Area | Open Aqua Photos |
| --- | --- |
| Slideshow | Folder playback, fit/fill, adjustable timing, shuffle, newest-first order, and fade |
| Date and time | Optional local date and time overlay |
| Display | System, manual, and ambient-light brightness. Android handles device rotation. |
| Display schedule | Verify actual display power-off and wake on Aqua hardware before enabling overnight schedules. |
| Local media | Photo folders work today. Video and audio playback, album browsing, favorites, and collage views are future work. |
| Transfer | USB and NetBird are the administrative paths. Family photo submission and a self-hosted inbox are future work. |

## Validation status

The prototype was tested over USB on an Android 7.1.2 Aqua. The local slideshow worked with Wi-Fi disabled, and the startup service and SSH root access were verified on hardware. The public installer has an operator-supplied management URL, network-specific SSH policy, and its own package ID. Validate the full public installer on a newly prepared frame before rolling it out. The first installation as Android Home, a physical SD card, and an APK install over key-authenticated SSH also remain to be tested.
