# Live Engine Soundboard

An offline soundboard for gameplay and OBS streaming. Linux has an interactive sound library. The Windows x64 probe plays a preloaded sound through WASAPI using global shortcuts.

## Download

Open **Assets** under the release and choose the package for your system. If you downloaded **Source code (zip)**, return to **Assets** to download the executable package. [GitHub Releases](https://github.com/tomihq/live-engine-soundboard/releases)

| System | Asset | How to open it |
| --- | --- | --- |
| Windows x64 | **Windows x64 — Portable (.zip)** | Select **Extract All**, open the extracted folder, and double-click **Live Engine Soundboard.exe**. |
| Ubuntu x64 | **Ubuntu x64 — Instalador (.deb)** | Install the package and open **Live Engine Soundboard** from the applications menu. |
| Ubuntu x64 | **Ubuntu x64 — Portable (.tar.gz)** | Extract and run `./soundboard-probe-linux` in a terminal with PipeWire. |

## Run the Ubuntu probe

### Portable executable

Extract `live-engine-soundboard-linux-amd64.tar.gz` and run this command from the extracted directory.

```bash
./soundboard-probe-linux
```

The executable runs without Go. It uses the desktop PipeWire session and `pw-play`, provided by Ubuntu's `pipewire-bin` package.

### Ubuntu installer

In the download folder, install the `.deb` with Ubuntu's package installer or run `sudo apt install ./FILENAME.deb` with the actual filename. If you built the current package in this repository, run the command below from the project root.

```bash
sudo apt install ./dist/live-engine-soundboard_0.1.0~probe2_amd64.deb
```

Open **Live Engine Soundboard** from the applications menu. The launcher opens the interactive probe in a terminal. You can also run `live-engine-soundboard` directly.

### Use the sound library

Type `help` to see the available commands. Paste the full path to a WAV, MP3 or OGG file after `add`. Paths with spaces work. `list` shows the assigned ID, name, key and volume. Use the ID shown by `list` in the following commands.

```text
add /path/to/My Sound.ogg
list
play 1
rename 1 New name
volume 1 70
bind 1 j
keys
```

In key mode, press `j` to play without Enter. Press Enter to return to commands. Shortcut keys work in the focused terminal. Use `bind 1 -` to clear the shortcut, `stop` to stop audio, and `remove 1` to delete the sound from the library. The original imported file is kept.

The Linux library persists in `$XDG_DATA_HOME/live-engine/soundboard`, or `~/.local/share/live-engine/soundboard` by default. The soundboard copies imports locally. The system's PipeWire player decodes imported files during playback. [PipeWire player](https://docs.pipewire.org/page_man_pw-cat_1.html) · [libsndfile formats](https://libsndfile.github.io/libsndfile/formats.html)

### Run from source

Use Go 1.24 or later and a desktop session with PipeWire. On Ubuntu, the `pipewire-bin` package provides `pw-play`. From the repository root, play the built-in tone once with:

```bash
go run ./cmd/soundboard -play
```

Run `go run ./cmd/soundboard` to open the interactive library. Pass `-wav "/path/to/clip.wav"` to replace the built-in tone for the one-shot mode or the plain `play` command. The startup clip accepts a local 48 kHz PCM16 WAV file.

## Run the Windows probe

Select **Extract All** on `live-engine-soundboard-windows-amd64.zip`. The extracted folder contains **Live Engine Soundboard.exe** and `LEEME.txt`. Double-click the executable to start the portable console probe or run the following command in PowerShell to enable diagnostics.

```powershell
& ".\Live Engine Soundboard.exe" -diagnostics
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

## Publish a release

Run **Build release packages** from GitHub Actions to build and inspect the downloads for the current branch. That manual run produces an Actions artifact.

To publish the version to Releases, push an annotated version tag on the commit you want to ship. The workflow waits for the Windows checks and Ubuntu packages before publishing. A tag with a suffix such as `-probe3` becomes a GitHub prerelease.

```bash
git tag -a v0.1.0-probe3 -m "Live Engine Soundboard v0.1.0-probe3"
git push origin v0.1.0-probe3
```

## Capture the probe in OBS

In OBS, use **Settings → Audio → Desktop Audio** and select the output device that Windows uses for multimedia playback. For scene-specific capture, use **Audio Output Capture** once for that device and disable the matching global capture to avoid double audio. Make a local recording and trigger the tone with the game focused. Check the recording for both the game and the tone. [OBS audio sources](https://obsproject.com/kb/audio-sources)
