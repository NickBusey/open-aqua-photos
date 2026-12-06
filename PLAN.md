# Open Aqua Photos plan

- Verify that the display schedule turns the screen off and wakes it on Aqua hardware.
- Add video and audio playback, album browsing, favorites, and collage views.
- Calendar integration
- Shared family albums with likes and comments
- Seasonal albums
- Immich integration
- Home Assistant integration
    - Display a dashboard
- Allow swiping between the slideshow and browser tabs, with optional auto-refresh

## Voice commands with “Hey Aqua”

Add an opt-in voice mode to the Android slideshow. Detect “Hey Aqua” on the frame, capture one spoken command, transcribe it, and send the text to a configured endpoint. After a command ends, return to wake-word standby.

1. **Prototype local wake-word detection.** On a physical Aqua running Android 7.1 (API 25), confirm the firmware’s CPU ABI and that the microphone provides usable 16 kHz mono PCM through `AudioRecord`. Test a small sherpa-onnx English keyword-spotting model with “Hey Aqua.” Measure missed wakes, false triggers from TV and conversation, and CPU and memory use during photo and motion playback before choosing the model and detection threshold. Once validated, package the model and matching native libraries with [`build.sh`](build.sh). [sherpa-onnx Android keyword-spotting demo](https://k2-fsa.github.io/sherpa/onnx/kws/apk.html)
2. **Capture a single utterance.** Use one `AudioRecord` stream on a background thread for both wake detection and command capture. Keep a short rolling buffer in memory so someone can say “Hey Aqua, show the next photo” in one breath. On detection, show a **Listening** indicator and start the command near the end of the wake phrase. Use voice activity detection to stop command capture after roughly **1 second of silence** once speech starts. Start with a **4-second timeout** for speech to begin and a **15-second maximum** capture window. If the user never starts speaking, discard the audio and return to standby. Tune these defaults on the frame.
3. **Transcribe and dispatch.** Benchmark a small on-device speech-to-text model first. If transcription is too slow on the frame, send only the captured utterance to a separately configured transcription service. Send one authenticated HTTPS `POST` containing the final, non-empty transcript and a unique request ID to the configured command endpoint. Keep wake-word audio local and command audio in memory only. Show transcription and delivery failures, then return to standby. Retry delivery only if the endpoint can deduplicate by request ID.
4. **Wire the setting into the slideshow lifecycle.** Add an off-by-default **Voice commands** setting and request `RECORD_AUDIO` when the user enables it. Start capture when [`FrameActivity`](src/org/openaquaphotos/frame/FrameActivity.java) resumes with voice mode enabled and release the mic when the app pauses, the setting is turned off, or the display schedule enters its off phase. The schedule needs a separate hook because it can show a sleep cover without pausing the activity. Treat listening while the app is backgrounded as a separate follow-up that would require a microphone foreground service and firmware testing.

### Validation on the frame

- Say “Hey Aqua, show the next photo” without pausing. Verify that the endpoint receives exactly one transcript with the first command word intact, that silence ends command capture, and that a second wake phrase works afterward.
- Say the wake phrase and stay silent. Verify that the app returns to standby without dispatching. Check that ordinary room audio produces zero voice-related network traffic.
- Deny microphone permission, toggle voice mode off mid-command, leave and reopen the slideshow, and cross the scheduled off/on times. Verify microphone release and recovery. Disconnect the network during dispatch and verify that the app reports the failure and resumes standby without replaying the command.
