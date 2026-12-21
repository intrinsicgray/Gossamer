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
    $url = "https://github.com/$repo/releases/latest/download/$asset"
} else {
    $url = "https://github.com/$repo/releases/download/$Version/$asset"
}

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
$dest = Join-Path $InstallDir "gossamer.exe"
Invoke-WebRequest -Uri $url -OutFile $dest -UseBasicParsing

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not $userPath) { $userPath = "" }
$parts = @($userPath -split ';' | Where-Object { $_ -ne "" })
if ($parts -notcontains $InstallDir) {
    [Environment]::SetEnvironmentVariable("Path", (($parts + $InstallDir) -join ';'), "User")
    Write-Host "Added $InstallDir to your user PATH (restart your terminal to use it)."
}

Write-Host "Installed gossamer to $dest"
