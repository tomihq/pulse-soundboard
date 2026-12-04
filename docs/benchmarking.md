# Validation and benchmarks

Run on an interactive Windows x64 machine with an enabled default audio endpoint, a physical keyboard and working output. Record the build revision, Windows version, CPU, power mode, endpoint and its mix format, and whether OBS and the game are active. Keep the ETLs and raw CSVs together.

## Verify the idle gate

Run the opt-in endpoint test from the repository root using a native Windows Go installation.

```powershell
$env:SOUNDBOARD_TEST_WASAPI = '1'
go test -v -count=3 -run '^TestWASAPIIdle$' ./internal/platform/windows
Remove-Item Env:SOUNDBOARD_TEST_WASAPI
```

1. Start `soundboard-probe.exe -diagnostics`. Use **Ctrl+Alt+F11** before and after leaving the process untouched for five minutes. Expect `starts=0 stops=0 render_events=0` at both boundaries. The Windows counter measures handled WASAPI render events. The application uses no render callback.
2. Focus another app and press **Ctrl+Alt+F9**. Verify that the entire tone plays once. Run the two snapshots around a second five-minute idle interval. Expect one start, one stop and a positive render event count that stays constant throughout the interval. Divide the counter delta by elapsed seconds to report render events per second for each sample. Exclude the diagnostic keypresses from trace selection.
3. Repeat the natural drain with a short clip and listen for the tail. Hold the play shortcut down and verify that it fires once until released. Test **Ctrl+Alt+F10** during a long WAV, then trigger it again. Confirm a second copy fails with a shortcut conflict while the first keeps working. Press **Ctrl+C** during playback and confirm a fresh copy can immediately reacquire both shortcuts.
4. Verify the untouched intervals in WPA as described below. Record a pass when idle render events stay at zero, application CPU stays approximately zero, the trace shows no recurring application-owned thread wakeups, and the process has no network activity. Record any idle bursts and their responsible stacks. Test a second audio output when available, including an endpoint whose mix format is 44.1 kHz.

## CPU, memory and thread activity

Start the probe from one terminal and note its PID. In another terminal, run the sampler using that PID.

```powershell
.\benchmarks\Measure-Process.ps1 -ProcessId 1234 -Seconds 300 -CsvPath idle.csv
```

Use separate measurements for fresh idle, post-playback idle and active playback. For a 60-second active run, set `-Seconds 60` and trigger the tone about four times a second. Record the trigger cadence and report it alongside CPU. The sampler uses process CPU time deltas and reports 100% for one fully occupied logical processor. It also records private bytes and working set as separate values. Run once with diagnostics for the counter check and once with diagnostics disabled for the baseline.

For context switches, wakeups and network I/O, open WPR as administrator and record **CPU usage** and **Networking I/O activity** with file logging. The following commands record a CPU-only trace.

```powershell
wpr -start CPU -filemode
# Leave the probe idle or exercise the playback workload.
wpr -stop soundboard-idle.etl
```

- In WPA, select the untouched interval and filter **CPU Usage (Precise)** to the probe PID. Group by thread ID and examine context switch counts, utilization and Ready Thread or New Thread stacks. Record total context switches and per-thread switches into running state, with timestamps to identify any recurring wakeups. Compare against a trace with the probe closed when attributing shared Windows audio activity.
- Use **CPU Usage (Sampled)** to inspect stacks during playback and check the Windows audio engine process (`audiodg.exe`) in both the baseline and active traces. For the idle network check, filter the networking table by the probe PID and count send/receive events and bytes.
- Compare the sampler's baseline working set and private bytes against the 30 MB preference, recording the built-in tone's 192,000 decoded bytes separately. Repeat with one 10-second and one 60-second clip in separate runs. Each loaded second uses 384,000 bytes of decoded PCM. Once profiles can load multiple sounds, repeat with 1, 10, and 30 copies of the same 10-second clip in the active profile, capturing the working set and private bytes before load, after load, and after switching to an empty profile. Use the same audio content and reference the decoded PCM size when comparing baselines.

Microsoft references include [WPR command-line options](https://learn.microsoft.com/en-us/windows-hardware/test/wpt/wpr-command-line-options), [recording profiles](https://learn.microsoft.com/en-us/windows-hardware/test/wpt/recording-for-resource-based-analysis) and [WPA guidance for idle wakeups](https://learn.microsoft.com/en-us/windows/apps/performance/power).

## Hotkey latency and frame time

For internal startup latency, enable diagnostics and collect `last_start` with **Ctrl+Alt+F11** after each of 30 idle-to-play triggers. This measures from the `WM_HOTKEY` handler's enqueue path until WASAPI Start returns. Report the median and p95. For the 50 ms end-to-end target, capture the physical key actuation and actual speaker output on a common timeline, for example with a high-speed camera that records audio. Hold Ctrl and Alt, record the F9 downstroke and tone onset, and repeat 30 times with drain between trials. Report the timing resolution and the median and p95. Keep the output device fixed.

Run Resident Evil 3 Remake at a fixed 120 FPS cap with OBS streaming. Repeat the same route and keep game and OBS settings fixed. Collect at least three 120-second runs per condition with the probe closed, open and idle, and open with a repeatable hotkey sequence. Rotate the condition order between trials. Record OBS render, encode and network drop counts and capture per-frame data using PresentMon, replacing the process name with the game's actual executable.

```powershell
.\PresentMon.exe --process_name re3.exe --timed 120 --terminate_after_timed --output_file re3-idle-trial1.csv
```

Compare median, p95 and p99 present intervals from the same game swap chain and count frames over the 8.33 ms frame budget. Review differences across repeated trials and record the baseline variability. [PresentMon console documentation](https://github.com/GameTechDev/PresentMon/blob/main/README-ConsoleApplication.md)

## Validation status

The repository includes portable tests and an opt-in Windows endpoint test. This milestone has been cross-built from Linux. Real endpoint behavior, ETW measurements, OBS recording and game frame times require the Windows validation run.

## Ubuntu window cleanup

1. Start the GUI from a terminal to capture its PID. Use `pulse-soundboard` for the installed package, or `./pulse-soundboard` from the extracted portable archive.

   ```bash
   ./pulse-soundboard &
   app_pid=$!
   ```

2. Import a long clip, click **Reproducir**, and run `player_pid=$(pgrep -P "$app_pid" -x pw-play)` while the clip is playing. This captures the player process created by the app.
3. Close the window with **×** while the clip is playing. Run `wait "$app_pid"` and then `ps -p "$app_pid,$player_pid" -o pid,comm`. The app should exit successfully, and the process list should have no matching rows.
4. Reopen the soundboard. The slot and its assigned key should be visible. Successful reopening also confirms that the previous instance released the library lock.

## Comparable desktop stress runs

Run the full Windows desktop app from an interactive Windows session with a working default audio output. The benchmark plays a test tone on that device. PowerShell 5.1 or later is sufficient.

For a comparison with the Linux benchmark from December 4, 2026, build the Windows desktop from commit `a0bf7884fef32dd09a1cae29a9cfced0baea8122` in a separate checkout. For new comparisons, pick one revision and build both platforms from it. A development build keeps release checks outside this playback experiment.

```powershell
go build -trimpath -ldflags '-H windowsgui' -o dist/Pulse-Soundboard.exe ./cmd/soundboard-ui
.\benchmarks\Invoke-PulseStress.ps1 -ExePath .\dist\Pulse-Soundboard.exe `
  -BuildRevision (git rev-parse HEAD) -AudioEndpoint 'Speakers, 48 kHz shared'
```

Replace the endpoint description with the device and format used on the test machine. The runner starts a copy of Pulse with a temporary library, assigns F1 through F12, and targets that window with the shortcut sequence. It warms up with one clip, measures 15 seconds of idle, then measures 60 seconds with 12 overlapping stereo WAV clips at 48 kHz and six triggers per second. It repeats the workload in three fresh processes. It checks that every clip is playing before measuring stress and at five-second checkpoints. Each successful run writes `samples.csv` and `results.json` under `dist/benchmarks/`, including the hardware, OS, power plan, binary hash, and individual trial results.

Use the same workload, app revision, clip and master volumes, and approximate sampling intervals on every device. Record whether the machine is plugged in, what else is running, and whether audio goes to hardware or a virtual sink. Keep game and OBS measurements as their own scenarios. To separate hardware differences from platform differences, run both systems on the same hardware when possible, then sample representative low-, mid-, and high-spec machines for each platform. Report each device’s result and variation across trials.

Compare the main process’s CPU-time delta as a percentage of one logical processor and resident memory in MiB. In Windows the script reports working set as the resident-memory measure and private bytes separately. Compare Windows and Linux resident values with the OS and audio backend visible in the result. The Windows script measures Pulse itself. A separate audio-engine trace is needed for a comparison that includes `audiodg.exe` and Linux’s external players and PipeWire. The Linux reference used GTK Broadway and a virtual audio sink. Treat a Windows run with physical audio as the same workload in a different environment.
