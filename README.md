# Live Engine Soundboard

An offline soundboard for gameplay and OBS streaming. The console probe runs on Windows x64 and Linux. Both builds share the PCM playback model and WAV loader.

## Run the Ubuntu probe

### Portable executable

Extract `live-engine-soundboard-linux-amd64.tar.gz` and run this command from the extracted directory.

```bash
./soundboard-probe-linux
```

Enter `play`, `stop`, or `quit`. Use `-play` to play the tone once and exit, or `-wav "/path/to/clip.wav"` to load a local 48 kHz PCM16 WAV. The executable runs without Go. It uses the desktop PipeWire session and `pw-play`, provided by Ubuntu's `pipewire-bin` package.

### Ubuntu installer

Install the package from the repository root or adjust the path to where you saved it.

```bash
sudo apt install ./dist/live-engine-soundboard_0.1.0~probe1_amd64.deb
```

Open **Live Engine Soundboard** from the applications menu. The launcher opens the interactive probe in a terminal. You can also run `live-engine-soundboard` directly.

### Run from source

Use Go 1.24 or later and a desktop session with PipeWire. On Ubuntu, the `pipewire-bin` package provides `pw-play`. From the repository root, play the built-in tone once with:

```bash
go run ./cmd/soundboard -play
```

For interactive playback, run `go run ./cmd/soundboard` and enter `play`, `stop`, or `quit`. `play` restarts the clip if it is already playing. To use a local 48 kHz PCM16 WAV file, pass `-wav "/path/to/clip.wav"` in either mode. The Ubuntu probe takes commands from the terminal. Global hotkeys are available in the Windows probe.

## Run the Windows probe

Extract `soundboard-probe.exe` from `live-engine-soundboard-windows-amd64.zip` or the Windows Actions artifact. Open the executable directly or start it from PowerShell with diagnostics enabled.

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

Run `go test ./...` with the host's default Go target to execute the portable tests on Linux. See the Windows endpoint test and idle acceptance checks in [benchmarking.md](docs/benchmarking.md). The [architecture plan](docs/architecture.md) records the platform boundaries, dependency assessment, and milestones.

To regenerate the x64 portable archives and Ubuntu installer on Ubuntu, run `./scripts/package-portable.sh` with Go, `tar`, `zip`, and `dpkg-deb` installed. The script writes the packages to `dist/`.

## Capture the probe in OBS

In OBS, use **Settings → Audio → Desktop Audio** and select the output device that Windows uses for multimedia playback. For scene-specific capture, use **Audio Output Capture** once for that device and disable the matching global capture to avoid double audio. Make a local recording and trigger the tone with the game focused. Check the recording for both the game and the tone. [OBS audio sources](https://obsproject.com/kb/audio-sources)
