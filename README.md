# Live Engine Soundboard

A native, offline Windows x64 soundboard for use during gameplay and OBS streaming. This milestone is a console probe for the global hotkey and WASAPI lifecycle.

## Run the Windows probe

Extract `soundboard-probe.exe` from the Windows Actions artifact, and open PowerShell in that directory. Start the probe with the command below.

```powershell
.\soundboard-probe.exe -diagnostics
```

- **Ctrl+Alt+F9** plays the built-in test tone from any foreground window.
- **Ctrl+Alt+F10** stops playback and clears queued audio.
- **Ctrl+Alt+F11** prints render counters when diagnostics are enabled.
- **Ctrl+C** in the probe console exits and frees the shortcuts and audio stream.

Use `-wav "C:\path\clip.wav"` to preload a local 48 kHz PCM16 mono or stereo WAV of up to 60 seconds. The probe opens the Windows default multimedia output at startup. A second instance reports the conflicting shortcut and exits.

## Build from source

With Go 1.24 or later installed, run these commands in PowerShell from the repository root.

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go test ./...
go build -trimpath -ldflags '-s -w' -o dist/soundboard-probe.exe ./cmd/soundboard
```

Run `go test ./...` with the host's default Go target to execute the portable tests on Linux. See the Windows endpoint test and idle acceptance checks in [benchmarking.md](docs/benchmarking.md). The [architecture plan](docs/architecture.md) records the dependency assessment and milestones.

## Capture the probe in OBS

In OBS, use **Settings → Audio → Desktop Audio** and select the output device that Windows uses for multimedia playback. For scene-specific capture, use **Audio Output Capture** once for that device and disable the matching global capture to avoid double audio. Make a local recording and trigger the tone with the game focused. Check the recording for both the game and the tone. [OBS audio sources](https://obsproject.com/kb/audio-sources)
