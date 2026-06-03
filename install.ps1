# ntcp installer for Windows (PowerShell).
#
# Usage (Run as Administrator):
#   irm 3kr.org/install.ps1 | iex
#
# Direct (raw GitHub):
#   irm https://raw.githubusercontent.com/muslu/nettransfer/main/install.ps1 | iex
#
# Override the binary URL via:
#   $env:NTCP_BIN_URL = "https://example.com/ntcp-windows-amd64.exe"
#   irm 3kr.org/install.ps1 | iex

$ErrorActionPreference = "Stop"

if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole] "Administrator")) {
    Write-Error "ntcp installer must run as Administrator."
    exit 1
}

# Detect arch
$arch = if ([Environment]::Is64BitOperatingSystem) {
    if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
} else { "386" }

# GitHub Releases host the per-platform binaries. CI publishes them on every
# `v*` tag. The `latest/download/` path always resolves to the most recent.
$baseUrl = if ($env:NTCP_BASE_URL) { $env:NTCP_BASE_URL } else { "https://github.com/muslu/nettransfer/releases/latest/download" }
$binUrl  = if ($env:NTCP_BIN_URL)  { $env:NTCP_BIN_URL }  else { "$baseUrl/ntcp-windows-$arch.exe" }

$installDir = "$env:ProgramFiles\ntcp"
$dest = Join-Path $installDir "ntcp.exe"
New-Item -ItemType Directory -Force -Path $installDir | Out-Null

Write-Host "==> downloading $binUrl"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
Invoke-WebRequest -Uri $binUrl -OutFile $dest -UseBasicParsing
Write-Host "==> installed binary at $dest"

Write-Host "==> registering service and generating first token"
& $dest install

Write-Host ""
Write-Host "==> Token modu secimi icin (yonetici olarak):"
Write-Host "    ntcp init"
Write-Host "    [1] Kalici  - token suresiz gecerli"
Write-Host "    [2] Sureli  - TTL ile otomatik gecersiz (1h, 24h, 7d)"
Write-Host ""
Write-Host "    Bu adim atlanirsa kurulumda uretilen token kalici olarak kalir."
