![Live Engine Soundboard — pulse](packaging/assets/banner.png)

# Live Engine Soundboard

An offline, lightweight soundboard built for gaming, speedruns, and OBS streaming. Trigger sound clips with keyboard shortcuts without slowing down your game or getting in the way.

- **Lightweight while idle:** Stays quiet in the background with no constant polling.
- **Owns your audio files:** Dragged or imported clips (WAV, MP3, OGG) are copied into the app's own library, so deleting the original file won't break your board.
- **LiveSplit-style key detection:** Click to assign a shortcut and just press any key or combo (`F1`–`F12`, Numpad, `Ctrl`/`Alt`/`Shift` + key).
- **Works minimized:** Global hotkeys listen without stealing the keystroke from your game or active app.
- **Easy to organize:** Drag multiple audio files onto the grid, reorder cards with `←` / `→`, or pick a sort order in **Settings**.

---

## Download

Get the latest build directly from **[GitHub Releases (latest)](https://github.com/tomihq/live-engine-soundboard/releases/tag/latest)** (or browse all versions in [Releases](https://github.com/tomihq/live-engine-soundboard/releases)):

| System | Package | How to run |
| --- | --- | --- |
| **Ubuntu x64** | `Live-Engine-Soundboard-Ubuntu-x64.deb` | Open the `.deb` file to install, then launch **Live Engine Soundboard** from your apps menu. |
| **Ubuntu x64 (Portable)** | `Live-Engine-Soundboard-Ubuntu-x64.tar.gz` | Extract the archive and run `live-engine-soundboard-ui`. |
| **Windows x64 (Portable)** | `Live-Engine-Soundboard-Windows-x64.zip` | Extract the folder and open **Live Engine Soundboard.exe**. |

> **Updating:** Installing a newer `.deb` (or extracting a newer Windows `.zip` into the same folder) replaces the app while keeping all your saved sounds and settings. You can check your installed version anytime in the bottom-right corner or inside **⚙ Ajustes** (Settings).

---

## Quick Start

1. **Add sounds:** Drag and drop one or more audio files anywhere onto the board (or click **Importar audio…**).
2. **Assign a key:** Click **Asignar tecla…** on any card and press the key or shortcut you want (`Esc` cancels).
3. **Play & customize:** Press your shortcut anytime. Open **⚙ Ajustes** to toggle minimized global hotkeys, change how sounds are ordered, or open your saved audio folder.

---

## Using with OBS

In OBS, capture your system **Desktop Audio** (or add an **Audio Output Capture** source for your playback device). Record a quick test clip while your game is focused to confirm both the game and your soundboard are audible.
