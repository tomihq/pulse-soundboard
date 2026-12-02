# Live Engine Soundboard

An offline soundboard for gameplay and OBS streaming. On Ubuntu, open the desktop window to import and play your sounds. The Windows preview plays one WAV at a time using global keyboard shortcuts.

## Find the installer or portable package

For a local build, open `dist/downloads/` in the project folder. It has one folder per operating system.

| System | Local package | How to open it |
| --- | --- | --- |
| Windows x64 | `Windows/Live-Engine-Soundboard-Windows-x64.zip` | Select **Extract All**, open the extracted folder, and double-click **Live Engine Soundboard.exe**. The Windows app runs directly from that folder. |
| Ubuntu x64 | `Ubuntu/Live-Engine-Soundboard-Ubuntu-x64.deb` | Install the package and open **Live Engine Soundboard** from the applications menu. |
| Ubuntu x64 | `Ubuntu/Live-Engine-Soundboard-Ubuntu-x64.tar.gz` | Extract and run `./live-engine-soundboard-ui` in your desktop session. |

On GitHub, open **Assets** on a published release and choose **Windows x64 — Portable (.zip)** or **Ubuntu x64 — Instalador (.deb)**. If you downloaded **Source code (zip)**, return to **Assets** for the executable package. [GitHub Releases](https://github.com/tomihq/live-engine-soundboard/releases)

## Windows x64

Select **Extract All** on the Windows ZIP. Open the extracted folder and double-click **Live Engine Soundboard.exe**. Windows may display it as **Live Engine Soundboard**. Keep the console open while you play. The folder also includes `LEEME.txt` with instructions in Spanish.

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

Extract the Ubuntu portable archive and run this command from the extracted directory.

```bash
./live-engine-soundboard-ui
```

The executable runs without Go. It uses GTK 3 and the desktop PipeWire session. Ubuntu provides the audio player `pw-play` in the `pipewire-bin` package.

### Ubuntu installer

Open the downloaded `.deb` with Ubuntu's package installer. You can also open a terminal in the download folder and run `sudo apt install ./FILENAME.deb`, replacing `FILENAME.deb` with the downloaded filename.

Open **Live Engine Soundboard** from the applications menu.

### Use the sound library

1. Click **Importar audio…** and choose a local WAV, MP3 or OGG to create a slot.
2. Click **Asignar tecla…** on the slot. Enter one letter or number and click **Guardar**.
3. Click **Reproducir** or press the assigned key while the soundboard window has focus.

Click **Detener** to stop the current clip. Closing the window also stops playback. Imported sounds and assigned keys are saved for the next launch. See how to [check process cleanup](docs/benchmarking.md#ubuntu-window-cleanup).

For terminal commands such as rename, volume and remove, close the window and run `live-engine-soundboard` from an installed package or `./soundboard-probe-linux` from the portable archive. Type `help` for the available commands.

The Linux library persists in `$XDG_DATA_HOME/live-engine/soundboard`, or `~/.local/share/live-engine/soundboard` by default. The soundboard copies imports locally. The system's PipeWire player decodes imported files during playback. [PipeWire player](https://docs.pipewire.org/page_man_pw-cat_1.html) · [libsndfile formats](https://libsndfile.github.io/libsndfile/formats.html)

## Capture the soundboard in OBS

In OBS, use **Settings → Audio → Desktop Audio** and select the output device that Windows uses for multimedia playback. For scene-specific capture, use **Audio Output Capture** once for that device and disable the matching global capture to avoid double audio. Make a local recording and trigger the tone with the game focused. Check the recording for both the game and the tone. [OBS audio sources](https://obsproject.com/kb/audio-sources)
