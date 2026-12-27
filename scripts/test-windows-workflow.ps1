#requires -Version 7.0
# Offline fixture for the two PowerShell blocks in the manual release workflow.
# Run with pwsh -NoProfile -File scripts/test-windows-workflow.ps1.
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path -Parent $PSScriptRoot
$yaml = Get-Content (Join-Path $root '.github/workflows/windows-installer.yml') -Raw
$blocks = [regex]::Matches($yaml, '(?ms)^        run: \|\r?\n(.*?)(?=^      - name:|\z)')
if ($blocks.Count -ne 2) { throw 'Expected build and upload PowerShell blocks' }
$build = [scriptblock]::Create($blocks[0].Groups[1].Value)
$upload = [scriptblock]::Create($blocks[1].Groups[1].Value)
$version = [string](Get-Content (Join-Path $root 'mygo.json') -Raw | ConvertFrom-Json).version
$tag = "v$version"
$leaf = "netscope-setup-$version-amd64.exe"
$commands = @('go version', 'gcc', 'go mod download', 'go mod verify', 'go test', 'go vet',
              'go tool mygo vet', 'go tool mygo build', 'objdump', 'install', 'launch', 'uninstall')
$trace = [Collections.Generic.List[string]]::new()

function Invoke-FixtureCommand {
    $name = $MyInvocation.InvocationName
    # PowerShell reports the call operator as the invocation name for & objdump.
    if ($name -eq '&' -and $args[0] -eq '-p') { $name = 'objdump' }
    if ($name -eq 'go') {
        $n = switch ($args[0]) { 'mod' { 2 } 'tool' { 3 } default { 1 } }
        $name = "go " + ($args[0..($n-1)] -join ' ')
    }
    if ($name -eq 'gh') { $name = "gh " + $args[1] }
    $trace.Add($name)
    $global:LASTEXITCODE = 0
    if ($name -eq $fault) { $global:LASTEXITCODE = 42; return }
    if ($name -eq 'objdump') {
        if ($fault -eq 'empty') { return }
        if ($fault -eq 'runtime') { return 'DLL Name: libwinpthread-1.dll' }
        return 'DLL Name: KERNEL32.dll'
    }
    if ($name -eq 'gh download') {
        $dir = $args[-1]
        @("$('a' * 64)  mac.dmg", "$('b' * 64) *$leaf") | Set-Content (Join-Path $dir 'SHA256SUMS.txt')
    }
    if ($name -eq 'gh upload') {
        $sums = @(Get-Content $args[4])
        $hash = (Get-FileHash $args[3] -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($sums.Count -ne 2 -or $sums[0] -cne "$('a' * 64)  mac.dmg" -or $sums[1] -cne "$hash  $leaf") {
            throw 'Incorrect merged checksum file'
        }
    }
}

function Invoke-FixtureInstaller([string]$FilePath, [string[]]$ArgumentList, [switch]$Wait, [switch]$PassThru) {
    if ($ArgumentList[0] -ne '/S' -or !$Wait -or !$PassThru) { throw 'Invalid silent install flags' }
    $destination = Join-Path $temp 'NetScope-SilentInstall'
    $target = Join-Path $destination 'NetScope.exe'
    if ($FilePath -like '*Uninstall.exe') {
        $trace.Add('uninstall')
        if ($fault -ne 'uninstall') { Remove-Item -LiteralPath $target }
    } else {
        $trace.Add('install')
        New-Item -ItemType Directory -Force -Path $destination | Out-Null
        Copy-Item -LiteralPath $app -Destination $target -Force
        New-Item -ItemType File -Force -Path (Join-Path $destination 'Uninstall.exe') | Out-Null
        if ($fault -eq 'mismatch') { Add-Content -LiteralPath $target -Value 'changed' }
        if ($fault -eq 'install') { return @{ExitCode=42} }
    }
    return @{ExitCode=0}
}

function Test-ReleaseStep([scriptblock]$Step, [string]$Fault, [string]$ExpectedError,
                          [string[]]$ExpectedTrace, [string]$Release = $tag, [string]$Verify = 'true') {
    # Shadow only within this fixture. No real installer, compiler or gh process is used.
    foreach ($command in @('go','gcc','objdump','gh')) {
        Set-Alias -Scope Local -Name $command -Value Invoke-FixtureCommand
    }
    Set-Alias -Scope Local -Name Start-Process -Value Invoke-FixtureInstaller
    $env:RELEASE_TAG = $Release
    $env:VERIFY_ONLY = $Verify
    $trace.Clear()
    $message = ''
    try { & $Step *> $null } catch { $message = $_.Exception.Message }
    if (($ExpectedError -eq '' -and $message) -or ($ExpectedError -and !$message.Contains($ExpectedError)) -or
        ($trace -join ',') -cne ($ExpectedTrace -join ',')) {
        throw "Unexpected result for '$Fault': $message / $($trace -join ', ')"
    }
    Write-Output "PASS $Fault"
}

$temp = Join-Path ([IO.Path]::GetTempPath()) ("netscope-gates-" + [guid]::NewGuid())
$stage = Join-Path $temp 'build/release/windows-amd64'
New-Item -ItemType Directory -Path $stage -Force | Out-Null
Push-Location $temp
try {
    $env:RUNNER_TEMP = $temp
    $env:GITHUB_STEP_SUMMARY = Join-Path $temp 'summary.md'
    $env:GITHUB_REPOSITORY = 'fixture/local'
    Copy-Item (Join-Path $root 'mygo.json') -Destination $temp
    New-Item -ItemType Directory -Path 'internal/buildinfo' -Force | Out-Null
    Copy-Item (Join-Path $root 'internal/buildinfo/version.go') -Destination 'internal/buildinfo'
    New-Item -ItemType Directory -Path 'scripts' | Out-Null
    @'
param([string]$Executable)
$trace.Add('launch')
if (!(Test-Path -LiteralPath $Executable)) { throw 'Wrong executable path' }
if ($fault -eq 'launch') { throw 'Window did not open' }
'@ | Set-Content -LiteralPath 'scripts/test-windows-app.ps1'
    $app = Join-Path $stage 'NetScope.exe'
    $bytes = [byte[]]::new(256)
    $bytes[0x3c] = 0x80
    $bytes[0x84] = 0x64
    $bytes[0x85] = 0x86
    [IO.File]::WriteAllBytes($app, $bytes)
    [IO.File]::WriteAllBytes((Join-Path $stage $leaf), [byte[]]::new(1MB))

    for ($i=0; $i -lt 9; $i++) {
        Test-ReleaseStep $build $commands[$i] 'exit code 42' $commands[0..$i]
    }
    Test-ReleaseStep $build 'empty' 'No PE import table' $commands[0..8]
    Test-ReleaseStep $build 'runtime' 'external MinGW runtime' $commands[0..8]
    Test-ReleaseStep $build 'install' 'Silent NSIS install failed' $commands[0..9]
    Test-ReleaseStep $build 'mismatch' 'differs from the tested executable' $commands[0..9]
    Test-ReleaseStep $build 'launch' 'Window did not open' $commands
    Test-ReleaseStep $build 'uninstall' 'did not remove' $commands
    Test-ReleaseStep $build 'wrong-tag' 'does not match' @() 'v0.0.0'
    Test-ReleaseStep $build 'no-tag-publish' 'requires a release tag' @() '' 'false'
    Test-ReleaseStep $build 'branch-verify' '' $commands ''
    Test-ReleaseStep $build 'tag-verify' '' $commands
    Test-ReleaseStep $upload 'verify-only' 'upload is disabled' @()
    Test-ReleaseStep $upload 'no-tag' 'upload is disabled' @() '' 'false'
    Test-ReleaseStep $upload 'changed-tag' 'tag changed' @() 'v0.0.0' 'false'
    Test-ReleaseStep $upload 'gh download' 'Could not download' @('gh download') $tag 'false'
    Test-ReleaseStep $upload 'gh upload' 'Uploading' @('gh download','gh upload') $tag 'false'
    Test-ReleaseStep $upload 'merge' '' @('gh download','gh upload') $tag 'false'
} finally {
    Pop-Location
    Remove-Item -LiteralPath $temp -Recurse -Force
}
