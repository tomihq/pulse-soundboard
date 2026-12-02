param(
    [Parameter(Mandatory)]
    [ValidateRange(1, 2147483647)]
    [int] $ProcessId,

    [ValidateRange(1, 3600)]
    [int] $Seconds = 300,

    [string] $CsvPath = 'soundboard-process.csv'
)

$ErrorActionPreference = 'Stop'
$process = [Diagnostics.Process]::GetProcessById($ProcessId)
$clock = [Diagnostics.Stopwatch]::StartNew()

try {
    $samples = for ($i = 0; $i -le $Seconds; $i++) {
        if ($i -gt 0) {
            Start-Sleep -Seconds 1
        }
        $process.Refresh()
        if ($process.HasExited) {
            throw "Process $ProcessId exited before the final sample."
        }
        [pscustomobject] @{
            ElapsedSeconds = $clock.Elapsed.TotalSeconds
            CpuSeconds = $process.TotalProcessorTime.TotalSeconds
            PrivateBytes = $process.PrivateMemorySize64
            WorkingSetBytes = $process.WorkingSet64
        }
    }
} finally {
    $process.Dispose()
}

$samples | Export-Csv -LiteralPath $CsvPath -NoTypeInformation
$first = $samples[0]
$last = $samples[-1]
$cpuSeconds = $last.CpuSeconds - $first.CpuSeconds
$wallSeconds = $last.ElapsedSeconds - $first.ElapsedSeconds

[pscustomobject] @{
    DurationSeconds = [math]::Round($wallSeconds, 2)
    CpuSeconds = [math]::Round($cpuSeconds, 3)
    CpuPercentOfOneLogicalProcessor = [math]::Round(100 * $cpuSeconds / $wallSeconds, 4)
    FinalPrivateMiB = [math]::Round($last.PrivateBytes / 1MB, 2)
    PeakSampledPrivateMiB = [math]::Round(($samples | Measure-Object PrivateBytes -Maximum).Maximum / 1MB, 2)
    FinalWorkingSetMiB = [math]::Round($last.WorkingSetBytes / 1MB, 2)
    PeakSampledWorkingSetMiB = [math]::Round(($samples | Measure-Object WorkingSetBytes -Maximum).Maximum / 1MB, 2)
    CsvPath = $CsvPath
}
