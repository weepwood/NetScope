#requires -Version 7.0
# Start only the installed application passed by the packaging job. Its settings,
# instance lock, database and temporary files must stay in a disposable profile.
param([Parameter(Mandatory)][string]$Executable)
$ErrorActionPreference = 'Stop'
$profileDir = Join-Path $env:RUNNER_TEMP ("NetScope smoke " + [guid]::NewGuid())
New-Item -ItemType Directory -Path $profileDir | Out-Null
$info = [Diagnostics.ProcessStartInfo]::new($Executable)
$info.WorkingDirectory = $profileDir
$info.UseShellExecute = $false
foreach ($variable in @('APPDATA', 'LOCALAPPDATA', 'TEMP', 'TMP')) {
    $info.Environment[$variable] = $profileDir
}
# The installed application must work without build tools on PATH.
$info.Environment['PATH'] = "$env:WINDIR\System32;$env:WINDIR"
$database = Join-Path $profileDir 'NetScope\history.sqlite3'

function Close-SmokeProcess([Diagnostics.Process]$Process) {
    if ($null -eq $Process) { return }
    try {
        if (!$Process.HasExited) {
            $Process.Kill()
            if (!$Process.WaitForExit(5000)) { throw 'The test process did not stop' }
        }
    } finally {
        $Process.Dispose()
    }
}

try {
    $obstruction = Join-Path $profileDir 'NetScope\instance.sqlite3'
    New-Item -ItemType Directory -Force -Path $obstruction | Out-Null
    foreach ($attempt in 0,1,2) {
        $app = $duplicate = $null
        try {
            $app = [Diagnostics.Process]::Start($info)
            $timer = [Diagnostics.Stopwatch]::StartNew()
            do {
                Start-Sleep -Milliseconds 200
                $app.Refresh()
                if ($app.HasExited) { throw "NetScope exited during startup ($($app.ExitCode))" }
                if ($timer.Elapsed.TotalSeconds -gt 30) { throw 'The installed NetScope window did not appear' }
            } until ($app.MainWindowHandle -ne 0 -and $app.MainWindowTitle -eq 'NetScope')
            if ($attempt -eq 0) {
                if (!$app.CloseMainWindow() -or !$app.WaitForExit(15000) -or $app.ExitCode -ne 0) {
                    throw 'The startup recovery window did not close normally'
                }
                if ((Test-Path -LiteralPath $database) -or !(Test-Path -LiteralPath $obstruction -PathType Container)) {
                    throw 'The recovery window modified the unavailable profile'
                }
                Remove-Item -LiteralPath $obstruction
                Write-Host 'PASS Windows startup recovery window, no history opened, normal close'
                continue
            }
            if (!(Test-Path -LiteralPath $database -PathType Leaf) -or (Get-Item -LiteralPath $database).Length -eq 0) {
                throw 'The isolated SQLite database was not created'
            }
            if ($attempt -eq 1 -and $env:NETSCOPE_MEASURE_IDLE -eq 'true') {
                Start-Sleep -Seconds 3
                $app.Refresh()
                $cpu = $app.TotalProcessorTime.TotalSeconds
                $rss = $app.WorkingSet64 / 1MB
                $watch = [Diagnostics.Stopwatch]::StartNew()
                Start-Sleep -Seconds 32
                $app.Refresh()
                if ($app.HasExited) { throw 'The installed app exited during the idle period' }
                $elapsed = $watch.Elapsed.TotalSeconds
                $cpu = $app.TotalProcessorTime.TotalSeconds - $cpu
                Write-Host ('Idle sample: {0:N2} s, CPU {1:N3} s ({2:N2}% of one core), working set {3:N1} to {4:N1} MiB' -f $elapsed, $cpu, ($cpu*100/$elapsed), $rss, ($app.WorkingSet64/1MB))
            }
            $duplicate = [Diagnostics.Process]::Start($info)
            if (!$duplicate.WaitForExit(8000) -or $duplicate.ExitCode -ne 0 -or $app.HasExited) {
                throw 'A second instance was not refused cleanly'
            }
            if (!$app.CloseMainWindow() -or !$app.WaitForExit(15000) -or $app.ExitCode -ne 0) {
                throw 'Closing the installed application did not produce a clean exit'
            }
            Write-Host "PASS Windows launch $attempt, native window, isolated database, single instance, normal close"
        } finally {
            Close-SmokeProcess $duplicate
            Close-SmokeProcess $app
        }
    }
} finally {
    Remove-Item -LiteralPath $profileDir -Recurse -Force
}
