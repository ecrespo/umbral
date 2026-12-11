# Builds Umbral-<version>-windows-<arch>-setup.exe using Inno Setup 6 (T-PKG-14, T-PKG-18, REQ-PKG-015, REQ-PKG-017).
#
#   pwsh -File packaging/windows/build.ps1 -BinDir <dir> -Version <git-describe> -OutDir <dir> [-Arch amd64|arm64]
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true)][string]$BinDir,
  [Parameter(Mandatory = $true)][string]$Version,
  [Parameter(Mandatory = $true)][string]$OutDir,
  [string]$Arch = ''
)

$ErrorActionPreference = 'Stop'

if ([string]::IsNullOrWhiteSpace($Arch)) {
  if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') {
    $Arch = 'arm64'
  } else {
    $Arch = 'amd64'
  }
}
if ($Arch -notin @('amd64', 'arm64')) {
  throw "windows build: unsupported Arch '$Arch' (want amd64 or arm64)"
}

$Here = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = (Resolve-Path (Join-Path $Here '..\..')).Path
$BinAbs = (Resolve-Path $BinDir).Path
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$OutAbs = (Resolve-Path $OutDir).Path

$CleanVer = $Version.TrimStart('v')
if ($CleanVer -notmatch '^[A-Za-z0-9._-]+$') {
  throw "windows build: version '$CleanVer' contains non-GitHub-safe characters"
}

foreach ($f in @('umbrald.exe', 'umb.exe', 'umbral-code.exe', 'umbral-desktop.exe', 'ghostty-vt.dll')) {
  $p = Join-Path $BinAbs $f
  if (-not (Test-Path $p)) {
    throw "windows build: missing required binary $p"
  }
}

# REQ-PKG-006: verify windows/umbral.ico matches CHECKSUMS.sha256 before compiling the installer.
$IcoPath = Join-Path $RepoRoot 'assets\branding\umbral-icons\windows\umbral.ico'
$SumsPath = Join-Path $RepoRoot 'assets\branding\umbral-icons\CHECKSUMS.sha256'
$ExpectedLine = Select-String -Path $SumsPath -Pattern '  (\./)?windows/umbral\.ico$' | Select-Object -First 1
if (-not $ExpectedLine) {
  throw "windows build: windows/umbral.ico not listed in $SumsPath"
}
$ExpectedHash = ($ExpectedLine.Line -split '\s+')[0].ToLowerInvariant()
$ActualHash = (Get-FileHash -Algorithm SHA256 -Path $IcoPath).Hash.ToLowerInvariant()
if ($ActualHash -ne $ExpectedHash) {
  throw "windows build: windows/umbral.ico hash $ActualHash != $ExpectedHash (REQ-PKG-006)"
}

$IsccCmd = Get-Command 'ISCC.exe' -ErrorAction SilentlyContinue
$Iscc = if ($IsccCmd) { $IsccCmd.Source } else { $null }
if (-not $Iscc) {
  foreach ($candidate in @(
    'C:\Program Files (x86)\Inno Setup 6\ISCC.exe',
    'C:\Program Files\Inno Setup 6\ISCC.exe'
  )) {
    if (Test-Path $candidate) {
      $Iscc = $candidate
      break
    }
  }
}
if (-not $Iscc) {
  throw "windows build: Inno Setup 6 (ISCC.exe) not found"
}

$IssFile = Join-Path $Here 'umbral.iss'
& $Iscc "/DAppVersion=$CleanVer" "/DAppArch=$Arch" "/DBinDir=$BinAbs" "/DOutDir=$OutAbs" "/DRepoRoot=$RepoRoot" $IssFile
if ($LASTEXITCODE -ne 0) {
  throw "windows build: ISCC.exe exited with code $LASTEXITCODE"
}

$Installer = Join-Path $OutAbs "Umbral-$CleanVer-windows-$Arch-setup.exe"
if (-not (Test-Path $Installer)) {
  throw "windows build: expected installer not created at $Installer"
}
Write-Output $Installer
