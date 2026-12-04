![Pulse-Soundboard](packaging/assets/banner.png)

# Pulse-Soundboard

An offline, lightweight soundboard built for gaming, speedruns, and OBS streaming. Trigger sound clips with keyboard shortcuts without slowing down your game or getting in the way.

- **Lightweight while idle:** Stays quiet in the background with no constant polling.
- **Owns your audio files:** Dragged or imported clips (WAV, MP3, OGG) are copied into the app's own library, so deleting the original file won't break your board.
- **LiveSplit-style key detection:** Click to assign a shortcut and just press any key or combo (`F1`–`F12`, Numpad, `Ctrl`/`Alt`/`Shift` + key).
- **Works minimized:** Global hotkeys listen without stealing the keystroke from your game or active app.
- **Easy to organize:** Drag multiple audio files onto the grid, reorder cards with `←` / `→`, or pick a sort order in **Settings**.

---

## Download

Get the latest build from **[GitHub Releases](https://github.com/tomihq/live-engine-soundboard/releases)** (the newest version is always at the top):

| System | Package | How to run |
| --- | --- | --- |
| **Ubuntu x64** | `Pulse-Soundboard-*-Ubuntu-x64.deb` | Open the `.deb` file to install, then launch **Pulse-Soundboard** from your apps menu. |
| **Ubuntu x64 (Portable)** | `Pulse-Soundboard-*-Ubuntu-x64.tar.gz` | Extract the archive and run `pulse-soundboard`. |
| **Windows x64 (Portable)** | `Pulse-Soundboard-*-Windows-x64.zip` | Extract the folder and open **Pulse-Soundboard.exe**. |

> **Updating:** Install the new `.deb` or extract the Windows `.zip` and open **Pulse-Soundboard.exe**. The app keeps your saved sounds and settings. You can check your installed version anytime in the bottom-right corner or in **Settings → General**.

---

## Quick Start

1. **Add sounds:** Drag and drop one or more audio files anywhere onto the board (or click **Import audio…**).
2. **Assign a key:** Open a sound card’s menu and choose **Assign shortcut…**, then press the key or shortcut you want (`Esc` cancels).
3. **Play & customize:** Press your shortcut anytime. Open **Settings** to toggle minimized global hotkeys, change how sounds are ordered, or open your saved audio folder.
4. **Change the language:** Open **Settings → General → Language** and select **English** or **Español**. The change takes effect immediately and is saved for the next launch.

---

## Using with OBS

In OBS, capture your system **Desktop Audio** (or add an **Audio Output Capture** source for your playback device). Record a quick test clip while your game is focused to confirm both the game and your soundboard are audible.

## Architecture

Implement each product rule once in shared Go code. The Linux and Windows desktop adapters call the shared API and render its results. [Desktop architecture rules](docs/architecture.md#desktop-architecture-rule)
