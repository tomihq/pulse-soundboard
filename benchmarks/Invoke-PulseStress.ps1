#Requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [string] $ExePath,

    [string] $OutputDirectory = (Join-Path $PSScriptRoot '../dist/benchmarks'),

    [string] $AudioEndpoint = 'Default Windows playback device',

    [string] $BuildRevision = ''
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT' -or -not [Environment]::UserInteractive) {
    throw 'Run this benchmark in an interactive Windows desktop session.'
}

$executable = (Resolve-Path -LiteralPath $ExePath).ProviderPath
$runName = 'pulse-stress-windows-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '-' + $PID
$runDirectory = Join-Path $OutputDirectory $runName
$benchmarkProfile = Join-Path ([IO.Path]::GetTempPath()) ('pulse-stress-' + [Guid]::NewGuid().ToString('N'))

$benchmarkExe = Join-Path $benchmarkProfile 'Pulse-Soundboard.exe'

$clipCount = 12
$clipSeconds = 10
$idleSeconds = 15
$stressSeconds = 60
$triggersPerSecond = 6
$trials = 3

if (-not ('PulseStressInterop' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;

public static class PulseStressInterop
{
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    private static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string className, string title);

    [DllImport("user32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern IntPtr SendMessageTimeout(IntPtr window, uint message, UIntPtr wParam,
        StringBuilder text, uint flags, uint timeoutMs, out UIntPtr result);

    [DllImport("user32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern bool PostMessage(IntPtr window, uint message, UIntPtr wParam, IntPtr lParam);

    public static IntPtr FindGrid(IntPtr window)
    {
        if (window == IntPtr.Zero) return IntPtr.Zero;
        return FindWindowEx(window, IntPtr.Zero, "PulseGridWnd", null);
    }

    private static string ReadLabel(IntPtr window)
    {
        var text = new StringBuilder(80);
        UIntPtr result;
        if (SendMessageTimeout(window, 0x000D, (UIntPtr)80, text, 0x0002, 500, out result) == IntPtr.Zero)
            throw new Win32Exception(Marshal.GetLastWin32Error(), "Reading a Pulse playback status timed out or failed.");
        return text.ToString();
    }

    public static IntPtr[] FindStatusLabels(IntPtr grid)
    {
        var labels = new List<IntPtr>();
        var label = FindWindowEx(grid, IntPtr.Zero, "Static", null);
        while (label != IntPtr.Zero)
        {
            if (ReadLabel(label).Length == 0) labels.Add(label);
            label = FindWindowEx(grid, label, "Static", null);
        }
        return labels.ToArray();
    }

    public static int CountPlaying(IntPtr[] labels)
    {
        int count = 0;
        foreach (var label in labels)
            if (ReadLabel(label) == "Playing") count++;
        return count;
    }

    public static void Trigger(IntPtr window, int index)
    {
        var key = (UIntPtr)(uint)(0x70 + index);
        if (!PostMessage(window, 0x0100, key, new IntPtr(1)) ||
            !PostMessage(window, 0x0101, key, new IntPtr(unchecked((int)0xC0000001))))
            throw new Win32Exception(Marshal.GetLastWin32Error(), "Could not send a shortcut to Pulse.");
    }

    public static void WriteTone(string path, int seconds)
    {
        const int rate = 48000, channels = 2, sampleBytes = 2;
        int frameBytes = channels * sampleBytes;
        var oneSecond = new byte[rate * frameBytes];
        for (int i = 0; i < rate; i++)
        {
            int sample = (int)Math.Round(4500 * Math.Sin(2 * Math.PI * 440 * i / rate));
            int offset = i * frameBytes;
            oneSecond[offset] = oneSecond[offset + 2] = unchecked((byte)sample);
            oneSecond[offset + 1] = oneSecond[offset + 3] = unchecked((byte)(sample >> 8));
        }
        using (var output = new BinaryWriter(File.Create(path)))
        {
            int dataBytes = oneSecond.Length * seconds;
            output.Write(Encoding.ASCII.GetBytes("RIFF"));
            output.Write(36 + dataBytes);
            output.Write(Encoding.ASCII.GetBytes("WAVEfmt "));
            output.Write(16);
            output.Write((short)1);
            output.Write((short)channels);
            output.Write(rate);
            output.Write(rate * frameBytes);
            output.Write((short)frameBytes);
            output.Write((short)(8 * sampleBytes));
            output.Write(Encoding.ASCII.GetBytes("data"));
            output.Write(dataBytes);
            for (int i = 0; i < seconds; i++) output.Write(oneSecond);
        }
    }
}
'@
}

function Wait-UntilTime($Clock, [double] $Seconds) {
    $remaining = $Seconds - $Clock.Elapsed.TotalSeconds
    while ($remaining -gt 0) {
        Start-Sleep -Milliseconds ([math]::Max(1, [int][math]::Floor(1000 * $remaining)))
        $remaining = $Seconds - $Clock.Elapsed.TotalSeconds
    }
}

function Get-ProcessSample($Process, $Clock) {
    $Process.Refresh()
    if ($Process.HasExited) {
        throw 'Pulse exited before the benchmark completed.'
    }
    [pscustomobject]@{
        TimeSeconds = $Clock.Elapsed.TotalSeconds
        CpuSeconds = $Process.TotalProcessorTime.TotalSeconds
        WorkingSetBytes = $Process.WorkingSet64
        PrivateBytes = $Process.PrivateMemorySize64
    }
}

function Measure-Phase($Process, [IntPtr] $Window, [IntPtr[]] $Labels, [int] $Trial, [bool] $Stress) {
    $duration = if ($Stress) { $stressSeconds } else { $idleSeconds }
    $frequency = if ($Stress) { $triggersPerSecond } else { 4 }
    $phase = if ($Stress) { 'stress' } else { 'idle' }
    $rows = [Collections.Generic.List[object]]::new()
    $clock = [Diagnostics.Stopwatch]::StartNew()
    $first = $prior = Get-ProcessSample $Process $clock

    for ($i = 0; $i -lt $duration * $frequency; $i++) {
        $dispatchDelay = $null
        if ($Stress) {
            $dispatchDelay = 1000 * ($clock.Elapsed.TotalSeconds - $i / $frequency)
            if ($dispatchDelay -gt 100) {
                throw "Trial $Trial could not sustain six triggers per second (schedule delay over 100 ms)."
            }
            [PulseStressInterop]::Trigger($Window, $i % $clipCount)
        }

        Wait-UntilTime $clock (($i + 1) / $frequency)
        $current = Get-ProcessSample $Process $clock
        $elapsed = $current.TimeSeconds - $prior.TimeSeconds
        $cpu = 100 * ($current.CpuSeconds - $prior.CpuSeconds) / $elapsed

        $active = $null
        if (($i + 1) % (5 * $frequency) -eq 0) {
            $active = [PulseStressInterop]::CountPlaying($Labels)
            $expected = if ($Stress) { $clipCount } else { 0 }
            if ($active -ne $expected) {
                throw "Trial $Trial ($phase) found $active playing clips at sample $($i + 1). Expected $expected."
            }
        }

        $rows.Add([pscustomobject]@{
            Trial = $Trial
            Phase = $phase
            ElapsedSeconds = $current.TimeSeconds - $first.TimeSeconds
            CpuSeconds = $current.CpuSeconds - $first.CpuSeconds
            CpuPercentOneLogicalCore = $cpu
            WorkingSetMiB = $current.WorkingSetBytes / 1MB
            PrivateMiB = $current.PrivateBytes / 1MB
            ActiveClipsAtCheckpoint = $active
            TriggerDelayMilliseconds = $dispatchDelay
        })
        $prior = $current
    }

    $wall = $current.TimeSeconds - $first.TimeSeconds
    $cpuSeconds = $current.CpuSeconds - $first.CpuSeconds
    $workingSet = $rows | Measure-Object -Property WorkingSetMiB -Average -Maximum
    $private = $rows | Measure-Object -Property PrivateMiB -Maximum
    $peakCpu = $rows | Measure-Object -Property CpuPercentOneLogicalCore -Maximum
    [pscustomobject]@{
        Rows = $rows
        Summary = [pscustomobject]@{
            Trial = $Trial
            Phase = $phase
            DurationSeconds = $wall
            TriggerCount = $(if ($Stress) { $rows.Count } else { 0 })
            CpuSeconds = $cpuSeconds
            AverageCpuPercentOneLogicalCore = 100 * $cpuSeconds / $wall
            PeakSampledCpuPercentOneLogicalCore = $peakCpu.Maximum
            AverageWorkingSetMiB = $workingSet.Average
            PeakSampledWorkingSetMiB = $workingSet.Maximum
            PeakSampledPrivateMiB = $private.Maximum
        }
    }
}

function Invoke-Trial([int] $Trial) {
    $start = [Diagnostics.ProcessStartInfo]::new($benchmarkExe)
    $start.UseShellExecute = $false
    $start.WorkingDirectory = Split-Path -LiteralPath $benchmarkExe
    $start.EnvironmentVariables['LOCALAPPDATA'] = $benchmarkProfile
    $process = [Diagnostics.Process]::Start($start)

    try {
        $clock = [Diagnostics.Stopwatch]::StartNew()
        do {
            $process.Refresh()
            if ($process.HasExited -or $clock.Elapsed.TotalSeconds -gt 15) {
                throw 'The Pulse desktop window did not open. Check the executable and run from your desktop.'
            }
            $window = $process.MainWindowHandle
            $grid = [PulseStressInterop]::FindGrid($window)
            $labels = @()
            if ($grid -ne [IntPtr]::Zero) {
                $labels = @([PulseStressInterop]::FindStatusLabels($grid))
            }
            if ($labels.Count -ne $clipCount) { Start-Sleep -Milliseconds 100 }
        } until ($labels.Count -eq $clipCount)

        [PulseStressInterop]::Trigger($window, 0)
        $warmup = [Diagnostics.Stopwatch]::StartNew()
        while ([PulseStressInterop]::CountPlaying($labels) -eq 0) {
            if ($warmup.Elapsed.TotalSeconds -gt 5) { throw 'Warmup never started. Check the Windows default audio output.' }
            Start-Sleep -Milliseconds 100
        }
        while ([PulseStressInterop]::CountPlaying($labels) -ne 0) {
            if ($warmup.Elapsed.TotalSeconds -gt 14) { throw 'Warmup did not finish in time.' }
            Start-Sleep -Milliseconds 100
        }
        if ($warmup.Elapsed.TotalSeconds -lt 8) {
            throw 'Warmup ended early. Verify that the default audio device is working.'
        }

        Write-Host "Trial $Trial/$trials - idle"
        $idleResult = Measure-Phase $process $window $labels $Trial $false
        $ramp = [Diagnostics.Stopwatch]::StartNew()
        for ($i = 0; $i -lt $clipCount; $i++) {
            [PulseStressInterop]::Trigger($window, $i)
            Wait-UntilTime $ramp (($i + 1) / $triggersPerSecond)
        }
        if ([PulseStressInterop]::CountPlaying($labels) -ne $clipCount) {
            throw 'The ramp-up did not reach 12 simultaneous clips. Check the audio output and repeat.'
        }

        Write-Host "Trial $Trial/$trials - stress"
        $stressResult = Measure-Phase $process $window $labels $Trial $true
        $idleResult
        $stressResult
    } finally {
        try {
            if (-not $process.HasExited) {
                $null = $process.CloseMainWindow()
                if (-not $process.WaitForExit(5000)) {
                    $process.Kill()
                    $process.WaitForExit()
                }
            }
        } finally {
            $process.Dispose()
        }
    }
}

try {
    $null = New-Item -ItemType Directory -Path $runDirectory -Force
    $library = Join-Path $benchmarkProfile 'LiveEngine/Soundboard'
    $sounds = Join-Path $library 'sounds'
    $null = New-Item -ItemType Directory -Path $sounds -Force
    Copy-Item -LiteralPath $executable -Destination $benchmarkExe
    $binaryHash = (Get-FileHash -LiteralPath $benchmarkExe -Algorithm SHA256).Hash
    $tone = Join-Path $sounds '1.wav'
    [PulseStressInterop]::WriteTone($tone, $clipSeconds)
    $clips = for ($i = 1; $i -le $clipCount; $i++) {
        if ($i -gt 1) { Copy-Item -LiteralPath $tone -Destination (Join-Path $sounds "$i.wav") }
        @{ id = $i; name = "Benchmark $i"; extension = '.wav'; key = "f$i"; volume = 100 }
    }
    @{ next_id = $clipCount + 1; sounds = @($clips); master_volume = 100 } |
        ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $library 'library.json') -Encoding Ascii
    '{"language":"en","global_hotkeys":false,"input_backend":"auto"}' |
        Set-Content -LiteralPath (Join-Path $library 'settings.json') -Encoding Ascii

    $csv = Join-Path $runDirectory 'samples.csv'
    $summaries = for ($trial = 1; $trial -le $trials; $trial++) {
        $phases = Invoke-Trial $trial
        foreach ($result in $phases) {
            $result.Rows | Export-Csv -LiteralPath $csv -NoTypeInformation -Append
            $result.Summary
        }
    }
    $aggregate = foreach ($phase in @('idle', 'stress')) {
        $runs = @($summaries | Where-Object Phase -eq $phase)
        [pscustomobject]@{
            Phase = $phase
            AverageCpuPercentOneLogicalCore = 100 * ($runs | Measure-Object CpuSeconds -Sum).Sum / ($runs | Measure-Object DurationSeconds -Sum).Sum
            PeakSampledCpuPercentOneLogicalCore = ($runs | Measure-Object PeakSampledCpuPercentOneLogicalCore -Maximum).Maximum
            AverageWorkingSetMiB = ($runs | Measure-Object AverageWorkingSetMiB -Average).Average
            PeakSampledWorkingSetMiB = ($runs | Measure-Object PeakSampledWorkingSetMiB -Maximum).Maximum
            PeakSampledPrivateMiB = ($runs | Measure-Object PeakSampledPrivateMiB -Maximum).Maximum
        }
    }

    $os = Get-CimInstance Win32_OperatingSystem
    $cpu = @(Get-CimInstance Win32_Processor | Select-Object Name, NumberOfCores, NumberOfLogicalProcessors)
    [ordered]@{
        Timestamp = (Get-Date).ToString('o')
        Windows = "$($os.Caption) $($os.Version) (build $($os.BuildNumber))"
        Processor = $cpu
        TotalUsableMemoryMiB = [math]::Round($os.TotalVisibleMemorySize / 1024, 2)
        PowerPlan = (powercfg.exe /getactivescheme | Out-String).Trim()
        AudioEndpoint = $AudioEndpoint
        BuildRevision = $BuildRevision
        ExecutableSha256 = $binaryHash
        FixtureWavSha256 = (Get-FileHash -LiteralPath $tone -Algorithm SHA256).Hash
        Workload = "Warmed idle 15 s, stress 60 s, 12 copies of a 10 s PCM16/48 kHz stereo WAV, 6 triggers per second, 3 trials"
        Scope = 'Main Pulse process. 100% CPU equals one logical processor. Working set is resident memory.'
        Aggregate = @($aggregate)
        Trials = @($summaries)
    } | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $runDirectory 'results.json') -Encoding UTF8

    $aggregate | Format-Table -AutoSize
    Write-Host "Results saved in $runDirectory"
} finally {
    if (Test-Path -LiteralPath $benchmarkProfile) {
        Remove-Item -LiteralPath $benchmarkProfile -Recurse -Force
    }
}
