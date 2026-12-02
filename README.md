# Live Engine Soundboard

An offline soundboard for gameplay and OBS streaming. Ubuntu has an interactive sound library. The Windows preview plays one WAV at a time using global keyboard shortcuts.

## Download

Open **Assets** under the release and choose the package for your system. If you downloaded **Source code (zip)**, return to **Assets** to download the executable package. [GitHub Releases](https://github.com/tomihq/live-engine-soundboard/releases)

| System | Asset | How to open it |
| --- | --- | --- |
| Windows x64 | **Windows x64 — Portable (.zip)** | Select **Extract All**, open the extracted folder, and double-click **Live Engine Soundboard.exe**. |
| Ubuntu x64 | **Ubuntu x64 — Instalador (.deb)** | Install the package and open **Live Engine Soundboard** from the applications menu. |
| Ubuntu x64 | **Ubuntu x64 — Portable (.tar.gz)** | Extract and run `./soundboard-probe-linux` in a terminal with PipeWire. |

## Windows x64

Select **Extract All** on `live-engine-soundboard-windows-amd64.zip`. Open the extracted folder and double-click **Live Engine Soundboard.exe**. Windows may display it as **Live Engine Soundboard**. Keep the console open while you play. The folder also includes `LEEME.txt` with instructions in Spanish.

- **Ctrl+Alt+F9** plays the sound while another app has focus.
- **Ctrl+Alt+F10** stops playback.
- **Ctrl+C** in the soundboard console closes the app.

The soundboard starts with a test tone. To load your own WAV, open PowerShell in the extracted folder and run the following command with the path to your file. Use a 48 kHz, 16-bit PCM WAV in mono or stereo, up to 60 seconds long.

```powershell
& ".\Live Engine Soundboard.exe" -wav "C:\path\clip.wav"
```

If the console closes immediately, run `& ".\Live Engine Soundboard.exe"` in PowerShell to see the error message.

## Ubuntu x64

### Portable executable

Extract `live-engine-soundboard-linux-amd64.tar.gz` and run this command from the extracted directory.

```bash
./soundboard-probe-linux
```

The executable runs without Go. It uses the desktop PipeWire session and `pw-play`, provided by Ubuntu's `pipewire-bin` package.

### Ubuntu installer

Open the downloaded `.deb` with Ubuntu's package installer. You can also open a terminal in the download folder and run `sudo apt install ./FILENAME.deb`, replacing `FILENAME.deb` with the downloaded filename.

Open **Live Engine Soundboard** from the applications menu. The launcher opens the sound library in a terminal. You can also run `live-engine-soundboard` directly.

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

## Capture the soundboard in OBS

In OBS, use **Settings → Audio → Desktop Audio** and select the output device that Windows uses for multimedia playback. For scene-specific capture, use **Audio Output Capture** once for that device and disable the matching global capture to avoid double audio. Make a local recording and trigger the tone with the game focused. Check the recording for both the game and the tone. [OBS audio sources](https://obsproject.com/kb/audio-sources)
