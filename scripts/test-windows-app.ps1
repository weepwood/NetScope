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
    foreach ($attempt in 1,2) {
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
            if (!(Test-Path -LiteralPath $database -PathType Leaf) -or (Get-Item -LiteralPath $database).Length -eq 0) {
                throw 'The isolated SQLite database was not created'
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
