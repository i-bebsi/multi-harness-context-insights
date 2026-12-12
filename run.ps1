#Requires -Version 5.1
<#
.SYNOPSIS
    Builds (unless asked) and runs the Agent Context Insights dashboard.

.DESCRIPTION
    On Windows, runs build.ps1 and then starts bin\agent-context-insights.exe.
    App flags are forwarded to the binary.
#>
$ErrorActionPreference = 'Stop'

$Root = $PSScriptRoot
Set-Location $Root

$Build = $true
$BuildOnly = $false
$AppArgs = @()

function Show-Usage {
    Write-Host @"
Usage: .\run.ps1 [options] [app flags...]

Builds the frontend and Go binary, then starts the dashboard.

Options:
  --build-only   Build the frontend/binary and exit
  --no-build     Skip the build; use bin\agent-context-insights.exe
  -h, --help     Show this help

Other flags are passed to the app, for example:
  .\run.ps1 --host 192.168.1.13 --port 9120
  .\run.ps1 --once
"@
}

foreach ($Arg in $args) {
    if ($Arg -eq '--build-only') {
        $Build = $false
        $BuildOnly = $true
    } elseif ($Arg -eq '--no-build') {
        $Build = $false
    } elseif ($Arg -eq '-h' -or $Arg -eq '--help') {
        Show-Usage
        exit 0
    } else {
        $AppArgs += $Arg
    }
}

if ($BuildOnly) {
    & (Join-Path $Root 'build.ps1')
    exit $LASTEXITCODE
}

if ($Build) {
    & (Join-Path $Root 'build.ps1')
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
}

$Bin = Join-Path $Root 'bin\agent-context-insights.exe'
if (-not (Test-Path $Bin)) {
    Write-Host "error: binary not found: $Bin" -ForegroundColor Red
    Write-Host 'Run .\run.ps1 without --no-build first.' -ForegroundColor Red
    exit 1
}

if ($AppArgs.Count -gt 0) {
    & $Bin @AppArgs
} else {
    & $Bin
}
exit $LASTEXITCODE