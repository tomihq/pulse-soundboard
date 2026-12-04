# Architecture and implementation plan

The Windows x64 console prototype plays one predecoded clip with global shortcuts and WASAPI. Ubuntu has a GTK 3 window and a terminal interface for the shared local sound library. Validate the idle execution model on Windows before starting its GUI.

## Desktop architecture rule

Shared Go packages own domain state and application workflows. They validate inputs, apply product rules, manage state transitions, and return the results the interface needs to display. This includes library imports, shortcut conflicts, clip edits, volume calculation, and playback policies. Reuse the existing shared implementation when adding or changing behavior. If both desktops need the same logic, implement it once in a shared package and call it from both.

The GTK and Win32 interfaces handle layout, native controls, and event translation. They hand user actions to the shared API and render the resulting state and errors. For example, each file picker provides selected paths to the shared library import operation, which copies and sorts the sounds and reports skipped files.

Platform integrations handle OS-specific operations such as file pickers, global hotkey registration, audio device discovery, and audio output. Core packages depend on portable Go code. Native API types, key codes, and backend selection belong in platform integrations. Test product behavior in the shared packages and test native event handling and OS integration in the platform adapters.

## Desktop actions

| Control | State or effect |
| --- | --- |
| Import audio or drop files | The library owns the imported copies and publishes the updated catalog. Canceling the picker leaves the catalog as it was. |
| Sound tile or assigned shortcut | Starts the selected sound alongside other buttons. Triggering the same button again restarts that button. The board exposes playback state for each button. |
| Pause, resume, stop all | Pause and resume apply to the board sounds. Stop releases every output, including any preview. Each natural completion clears its own button state. |
| Edit sound | The editor holds the name, clip volume, range, fades and loop in a draft. Save validates and persists them together. Cancel discards the draft. Zero or blank end selects the end of the source. |
| Preview | The draft uses the same PCM preparation as the saved button. The preview can play alongside board sounds. Starting another preview replaces the previous preview, and closing the editor stops the preview. |
| Assign or remove shortcut | The library validates and stores the assignment. A conflict leaves the capture dialog open with the name of the sound holding the shortcut. |
| Duplicate | The library creates a separate button with the same imported audio and initial clip settings. The new button starts without a shortcut. |
| Move earlier or later | The library persists the new order and switches to manual. The menu enables moves within the bounds of the board. |
| Remove sound | Playback stops if that button is active. The library removes its entry and deletes the imported file when the last button using it is removed. |
| Volume | The sliders display the master, clip and effective levels. Releasing a slider saves the adjustment. Reset restores every level to 100% in one catalog update. |
| Settings | Settings applies changes to ordering, language, and input preferences. |

Playback combines the saved master and clip percentages into a linear gain at each trigger. Platform outputs receive this gain per stream. The system audio engine mixes simultaneous streams at the output. The catalog defaults to a master of 100% for older libraries and preserves an explicit 0%.

Shared audio analysis reads WAV, MP3, Ogg Vorbis and Ogg Opus in blocks. Buttons sharing one file reuse its waveform in memory. A prepared selection is limited to 120 seconds. The waveform can represent longer sources and a short selection can be taken from anywhere in them.

## Platform boundaries

- `internal/playback` owns decoded stereo PCM and per-playback cursors. It has no device, input, filesystem or process dependencies.
- `internal/board` owns the simultaneous runs and decides when to start, restart, pause or stop them. It accepts an audio output from the caller. `internal/boardview` prepares display messages and sort options for the desktop interfaces. Both desktops use the translation catalog embedded from `internal/i18n/catalog.json`.
- `internal/audio` loads local WAV files into the shared clip model. The common CLI handles WAV selection and the built-in tone.
- `internal/platform/windows` owns the WASAPI stream, event waits, drain and device lifecycle. `internal/hotkeys` owns Win32 shortcut registration and message delivery.
- `internal/library` owns sound IDs, metadata, copied imports, shortcut conflicts, and sort mode. It saves the board order and sort mode together in the catalog, and reads the legacy preference from settings for older catalogs. `internal/input` persists input preferences and the selected language in `settings.json`. Each platform adapter holds an exclusive lock while the app has the library open.
- `internal/platform/linux` starts `pw-play` on demand. It sends the startup PCM as a WAVE stream or passes an imported file for local decoding. The Linux CLI translates terminal commands and displays results. Use the Windows adapter for the release latency and idle measurements. [PipeWire playback utility](https://docs.pipewire.org/page_man_pw-cat_1.html)
- `internal/platform/linux/desktop` uses GTK 3 on one locked OS thread. Its window shows saved slots, handles local shortcut keys and receives playback completion through a Linux event FD. Closing the window cancels playback, waits for the player and any completion notification, removes the GTK event source, closes the FD, destroys the window and releases the library lock.

## Dependency assessment

| Component | Decision | Rationale |
| --- | --- | --- |
| Go | Use Go for the worker, message loop and future application logic. | Goroutines can block without polling. Lock the Win32 message goroutine and the COM audio worker to their respective OS threads. Measure the runtime's idle wakeups and memory on Windows. |
| Walk | Candidate for the GUI phase. | Walk provides native Windows controls and needs a Common Controls manifest. Check dark colors across controls, drag and drop, HWND message integration and tray lifecycle in the GUI spike. Embed the manifest for single-file distribution. |
| malgo and miniaudio | Evaluate the backend directly in the prototype through WASAPI. Keep direct miniaudio as a fallback. | miniaudio has explicit start and stop operations, but malgo v0.11.24 looks up the Go data callback under a mutex on each invocation. Direct WASAPI removes the callback bridge, exposes queue padding for drain detection, and builds without cgo. A direct miniaudio fallback would put the render function and completion notification in native code and require a Windows C toolchain. |
| Decoders | Start with a bounded PCM WAV loader for the probe. | Before the import phase, verify offline WAV, MP3 and Ogg Vorbis decoding with compatible licenses, sample format conversion, malformed input handling and bounded decoded memory. Keep all decoding outside the render loop. |
| JSON | Use the Go standard library in the persistence phase. | Store settings and copied assets under `%LOCALAPPDATA%\LiveEngine\Soundboard`. Use a versioned schema and same-directory temporary files with Windows replace semantics for updates. |

Dependency references include [Walk and its manifest requirement](https://github.com/lxn/walk#manifest), [malgo's callback bridge and lifecycle methods](https://raw.githubusercontent.com/gen2brain/malgo/v0.11.24/device.go), and the [miniaudio low-level API](https://miniaud.io/docs/manual/index.html).

## Headless execution model

1. The main goroutine locks its OS thread, creates the Win32 message queue and registers global shortcuts with `MOD_NOREPEAT`. It blocks in `GetMessageW`, publishes play or stop commands on a bounded channel, and signals the worker's command event.
2. The worker locks a second OS thread and owns its COM apartment, default WASAPI endpoint, render service and event handles. It initializes a shared-mode 48 kHz stereo float32 stream and keeps it stopped until a command arrives.
3. When idle, the worker waits only on the command and shutdown event. On play, it submits the first predecoded PCM packet before starting the device. While running, it adds the WASAPI event to the wait set and renders packets directly into buffers provided by the endpoint. The render path performs bounded copies of existing PCM and has no application callbacks, locks or heap allocations in its normal success path.
4. After the final submission, the worker waits for WASAPI to report zero queued frames, stops and resets the stream, and returns to its command-only wait. Explicit Stop discards the queued audio. A repeated Play restarts the source at the next available packet boundary. Audio errors terminate the prototype with an error and release the stream.
5. Ctrl+C requests shutdown through the message queue. The main thread wakes the worker to stop and release the stream and uninitialize COM, then unregisters the hotkeys.

Win32 APIs are described in [RegisterHotKey](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-registerhotkey), [GetMessageW](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getmessagew), [IAudioClient::Initialize](https://learn.microsoft.com/en-us/windows/win32/api/audioclient/nf-audioclient-iaudioclient-initialize) and [Rendering a Stream](https://learn.microsoft.com/en-us/windows/win32/coreaudio/rendering-a-stream).

## Implementation order

1. Cross-build the headless probe and test state transitions with a fake stream. Validate the real stream on Windows with initial idle, natural end, repeated start/stop, explicit stop and shutdown. Confirm that the final portion of a short clip is audible.
2. Record the idle trace and process counters described in [benchmarking.md](benchmarking.md). Before GUI work, verify zero render wakeups in both idle intervals, no recurring app-owned wakeups, near-zero CPU, and no runtime network activity. Investigate any repeatable activity, including Go runtime and WASAPI threads. Keep the benchmark evidence with the milestone.
3. Build a Walk spike and verify its message loop, dark controls, compact sound grid and drag-and-drop. Connect commands and sparse playback-state notifications so painting follows messages and state changes.
4. Add local WAV, MP3 and Ogg Vorbis import, decoded buffers for the active profile, configurable hotkeys with conflict feedback, master/per-sound gain, and bounded overlap policies. Apply profile changes with transactional hotkey updates. Add WASAPI endpoint selection and controlled recovery on endpoint loss.
5. Add JSON persistence and a tray icon with restore and quit actions. Keep the message thread and global hotkeys responsive with the window hidden. Repeat the idle tests with the window open and hidden.
6. Use the Windows build workflow to package the probe. Adapt it for the portable release build and validate latency, memory and playback CPU. Document installation and OBS capture. Compare Resident Evil 3 Remake at 120 FPS with OBS active under three conditions, using the same game route and OBS settings for each run.
