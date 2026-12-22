# Gossamer CLI installer for Windows (x64).
#
# Usage:
#   irm https://raw.githubusercontent.com/intrinsicgray/gossamer/main/install.ps1 | iex
#
# Parameters:
#   -Version     release tag to install (default: latest)
#   -InstallDir  installation directory (default: %LOCALAPPDATA%\Programs\gossamer)
param(
    [string]$Version = "latest",
    [string]$InstallDir = "$env:LOCALAPPDATA\Programs\gossamer"
)

$ErrorActionPreference = "Stop"

$repo = if ($env:GOSSAMER_REPO) { $env:GOSSAMER_REPO } else { "intrinsicgray/gossamer" }
$asset = "gossamer-windows-x64.exe"

if ($Version -eq "latest") {
    $releaseBase = "https://github.com/$repo/releases/latest/download"
} else {
    $releaseBase = "https://github.com/$repo/releases/download/$Version"
}
$url = "$releaseBase/$asset"
$checksumsUrl = "$releaseBase/SHA256SUMS"

$tmpDir = [System.IO.Path]::GetTempPath()
$tmpExe = Join-Path $tmpDir ("gossamer-" + [guid]::NewGuid().ToString("N") + ".exe")
$tmpSums = Join-Path $tmpDir ("gossamer-" + [guid]::NewGuid().ToString("N") + ".sha256")

try {
    Invoke-WebRequest -Uri $url -OutFile $tmpExe -UseBasicParsing
    Invoke-WebRequest -Uri $checksumsUrl -OutFile $tmpSums -UseBasicParsing

    $expected = $null
    foreach ($line in Get-Content -LiteralPath $tmpSums) {
        if ($line -match '^([0-9a-fA-F]{64})\s+\*?(.+)$') {
            if ($Matches[2].Trim() -eq $asset) {
                $expected = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $expected) {
        throw "gossamer: checksum for $asset not found in SHA256SUMS"
    }

    $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $tmpExe).Hash.ToLowerInvariant()
    if ($actual -ne $expected) {
        throw "gossamer: checksum verification failed for $asset"
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    $dest = Join-Path $InstallDir "gossamer.exe"
    Copy-Item -Force -LiteralPath $tmpExe -Destination $dest
} finally {
    Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $tmpExe, $tmpSums
}

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not $userPath) { $userPath = "" }
$parts = @($userPath -split ';' | Where-Object { $_ -ne "" })
if ($parts -notcontains $InstallDir) {
    [Environment]::SetEnvironmentVariable("Path", (($parts + $InstallDir) -join ';'), "User")
    Write-Host "Added $InstallDir to your user PATH (restart your terminal to use it)."
}

Write-Host "Installed gossamer to $dest"
