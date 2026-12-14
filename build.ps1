#Requires -Version 5.1
<#
.SYNOPSIS
    Builds the frontend and the Go binary on Windows.

.DESCRIPTION
    Runs npm ci/install and the Vite build, then builds a CGO-disabled
    executable at bin\agent-context-insights.exe.
#>
$ErrorActionPreference = 'Stop'

$Root = $PSScriptRoot
Set-Location $Root

function Fail([string]$Message) {
    Write-Host "error: $Message" -ForegroundColor Red
    exit 1
}

function Say([string]$Message) {
    Write-Host "==> $Message"
}

foreach ($Tool in 'go', 'node', 'npm') {
    if (-not (Get-Command $Tool -ErrorAction SilentlyContinue)) {
        Fail "'$Tool' is not installed. Install Go 1.26+ (https://go.dev/dl) and Node.js 20+ (https://nodejs.org)."
    }
}

if ([string]::IsNullOrEmpty($env:GOTOOLCHAIN)) {
    $env:GOTOOLCHAIN = 'auto'
}

$NodeMajor = [int](node -p "process.versions.node.split('.')[0]")
if ($NodeMajor -lt 20) {
    Fail "Node 20+ is required (found $(node -v)). Upgrade from https://nodejs.org."
}

New-Item -ItemType Directory -Force -Path (Join-Path $Root 'bin') | Out-Null

if (Test-Path (Join-Path $Root 'web\package-lock.json')) {
    Say 'Installing frontend dependencies (npm ci)'
    Push-Location (Join-Path $Root 'web')
    try {
        npm ci
    } finally {
        Pop-Location
    }
} else {
    Say 'Installing frontend dependencies (npm install)'
    Push-Location (Join-Path $Root 'web')
    try {
        npm install
    } finally {
        Pop-Location
    }
}
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Say 'Building frontend (TypeScript + Vite)'
Push-Location (Join-Path $Root 'web')
try {
    npm run build
} finally {
    Pop-Location
}
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Say 'Building Go binary (CGO_ENABLED=0)'
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags="-s -w" -o bin/agent-context-insights.exe ./cmd/auditd
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Say "Built $(Join-Path $Root 'bin\agent-context-insights.exe')"
Write-Host 'Run: .\run.ps1'