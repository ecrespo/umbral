# Umbral native Windows installer (PowerShell 5.1 / PowerShell 7+).
# Installs umbrald.exe, umb.exe, umbral-code.exe, umbral-desktop.exe, and ghostty-vt.dll
# per-user under %LOCALAPPDATA%\Programs\Umbral with SHA-256 verification.
#
# Quick install:
#   irm https://raw.githubusercontent.com/ecrespo/umbral/main/scripts/install.ps1 | iex
#
# With options:
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/ecrespo/umbral/main/scripts/install.ps1))) -Version v0.1.0 -Silent
[CmdletBinding()]
param(
  [string]$Version = $env:UMBRAL_VERSION,
  [string]$Repo = $(if ($env:UMBRAL_REPO) { $env:UMBRAL_REPO } else { 'ecrespo/umbral' }),
  [switch]$Silent,
  [switch]$NoVerify
)

$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

function Write-Info($msg) { Write-Host "[umbral] $msg" -ForegroundColor Cyan }

$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }

if ([string]::IsNullOrWhiteSpace($Version)) {
  Write-Info "Resolving latest release of $Repo..."
  $rel = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ 'User-Agent' = 'umbral-installer' }
  $Version = $rel.tag_name
  if ([string]::IsNullOrWhiteSpace($Version)) {
    throw "Could not resolve latest release tag from GitHub; specify -Version vX.Y.Z."
  }
}

$cleanVer = $Version.TrimStart('v')
$asset = "Umbral-$cleanVer-windows-$arch-setup.exe"
$baseUrl = "https://github.com/$Repo/releases/download/$Version"
$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("umbral-install-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null

try {
  $installerPath = Join-Path $tmpDir $asset
  Write-Info "Downloading $asset ($Version)..."
  Invoke-WebRequest -Uri "$baseUrl/$asset" -OutFile $installerPath -UseBasicParsing

  if (-not $NoVerify) {
    $sumsPath = Join-Path $tmpDir 'SHA256SUMS'
    Write-Info 'Downloading SHA256SUMS...'
    Invoke-WebRequest -Uri "$baseUrl/SHA256SUMS" -OutFile $sumsPath -UseBasicParsing
    $line = Get-Content $sumsPath | Where-Object { $_ -match ("\s+\*?" + [regex]::Escape($asset) + "$") } | Select-Object -First 1
    if (-not $line) {
      throw "Asset $asset not found in SHA256SUMS."
    }
    $expected = ($line -split '\s+')[0].ToLowerInvariant()
    $actual = (Get-FileHash -Algorithm SHA256 -Path $installerPath).Hash.ToLowerInvariant()
    if ($actual -ne $expected) {
      throw "SHA-256 mismatch for $asset (expected $expected, got $actual)."
    }
    Write-Info "Verified SHA-256 for $asset"
  }

  $args = @()
  if ($Silent) {
    $args = @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART')
  }
  Write-Info "Launching installer ($asset)..."
  $proc = Start-Process -FilePath $installerPath -ArgumentList $args -Wait -PassThru
  if ($proc.ExitCode -ne 0) {
    throw "Installer exited with code $($proc.ExitCode)."
  }
  Write-Info 'Done! Open a new PowerShell window and run: umbral-code  (or launch Umbral Desktop from the Start Menu).'
} finally {
  Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $tmpDir
}
