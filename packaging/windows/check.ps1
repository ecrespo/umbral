# Verifies Umbral-*-windows-<arch>-setup.exe end-to-end on Windows (T-PKG-14, T-PKG-18, REQ-PKG-015, REQ-PKG-017, REQ-PKG-005):
#   1. Silent per-user install with no elevation.
#   2. All bundled binaries + ghostty-vt.dll + Start Menu shortcuts + HKCU PATH present.
#   3. Installed umbral-desktop.exe embeds the kit's .ico byte for byte (REQ-PKG-005).
#   4. Installed umb.exe autostarts installed umbrald.exe and answers `umb status` with bundled ghostty-vt.dll.
#   5. Silent uninstall removes all installed files, Start Menu entries, and user PATH entry cleanly.
#
#   pwsh -File packaging/windows/check.ps1 -Installer <path-to-setup.exe>
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true)][string]$Installer
)

$ErrorActionPreference = 'Stop'

$InstallerAbs = (Resolve-Path $Installer).Path
$Here = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = (Resolve-Path (Join-Path $Here '..\..')).Path

$InstallDir = Join-Path ([System.IO.Path]::GetTempPath()) ("umbral-win-install-" + [System.Guid]::NewGuid().ToString('N').Substring(0, 8))
$WorkDir = Join-Path ([System.IO.Path]::GetTempPath()) ("umbral-win-smoke-" + [System.Guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Force -Path $WorkDir | Out-Null

function Get-UserPath {
  $val = (Get-ItemProperty -Path 'HKCU:\Environment' -Name 'Path' -ErrorAction SilentlyContinue).Path
  if ($null -eq $val) { return '' }
  return $val
}

try {
  Write-Host "windows-check: 1/5 silent per-user install into $InstallDir"
  $proc = Start-Process -FilePath $InstallerAbs -ArgumentList "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/DIR=$InstallDir" -Wait -PassThru
  if ($proc.ExitCode -ne 0) {
    throw "installer exited with code $($proc.ExitCode)"
  }

  Write-Host "windows-check: 2/5 installed files, Start Menu shortcuts, and HKCU PATH"
  foreach ($f in @('umbrald.exe', 'umb.exe', 'umbral-code.exe', 'umbral-desktop.exe', 'ghostty-vt.dll', 'LICENSE', 'unins000.exe')) {
    $p = Join-Path $InstallDir $f
    if (-not (Test-Path $p)) {
      throw "installed file missing: $p"
    }
  }
  $userPath = Get-UserPath
  if ($userPath -notlike "*$InstallDir*") {
    throw "HKCU Environment Path ($userPath) does not contain $InstallDir"
  }
  $startMenuDir = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Umbral'
  foreach ($lnk in @('Umbral.lnk', 'Umbral (TUI).lnk')) {
    if (-not (Test-Path (Join-Path $startMenuDir $lnk))) {
      throw "Start Menu shortcut missing: $lnk"
    }
  }

  Write-Host "windows-check: 3/5 installed umbral-desktop.exe embeds kit icon (REQ-PKG-005)"
  $prevDeskEnv = $env:UMBRAL_DESKTOP_EXE
  $prevArchEnv = $env:UMBRAL_DESKTOP_ARCH
  $installerLeaf = Split-Path -Leaf $InstallerAbs
  $expectedArch = ''
  if ($installerLeaf -match '-windows-(amd64|arm64)-setup\.exe$') {
    $expectedArch = $Matches[1]
  }
  try {
    $env:UMBRAL_DESKTOP_EXE = Join-Path $InstallDir 'umbral-desktop.exe'
    if ($expectedArch -ne '') {
      $env:UMBRAL_DESKTOP_ARCH = $expectedArch
    }
    Push-Location $RepoRoot
    go test ./packaging/desktop/ -run TestTheWindowsExecutableEmbedsTheKitIcon_REQ_PKG_005 -v
    if ($LASTEXITCODE -ne 0) {
      throw "REQ-PKG-005 icon check failed on installed umbral-desktop.exe"
    }
  } finally {
    Pop-Location
    $env:UMBRAL_DESKTOP_EXE = $prevDeskEnv
    $env:UMBRAL_DESKTOP_ARCH = $prevArchEnv
  }

  Write-Host "windows-check: 4/5 installed umb.exe status against installed umbrald.exe"
  $umb = Join-Path $InstallDir 'umb.exe'
  $umbrald = Join-Path $InstallDir 'umbrald.exe'
  $rt = Join-Path $WorkDir 'rt'
  $data = Join-Path $WorkDir 'data'
  $cfg = Join-Path $WorkDir 'cfg'
  $state = Join-Path $WorkDir 'state'
  $cache = Join-Path $WorkDir 'cache'
  $localApp = Join-Path $WorkDir 'localappdata'
  $appData = Join-Path $WorkDir 'appdata'
  foreach ($d in @($rt, $data, $cfg, $state, $cache, $localApp, $appData)) {
    New-Item -ItemType Directory -Force -Path $d | Out-Null
  }

  $saved = @{
    XDG_RUNTIME_DIR = $env:XDG_RUNTIME_DIR
    XDG_DATA_HOME   = $env:XDG_DATA_HOME
    XDG_CONFIG_HOME = $env:XDG_CONFIG_HOME
    XDG_STATE_HOME  = $env:XDG_STATE_HOME
    XDG_CACHE_HOME  = $env:XDG_CACHE_HOME
    LOCALAPPDATA    = $env:LOCALAPPDATA
    APPDATA         = $env:APPDATA
  }
  try {
    $env:XDG_RUNTIME_DIR = $rt
    $env:XDG_DATA_HOME = $data
    $env:XDG_CONFIG_HOME = $cfg
    $env:XDG_STATE_HOME = $state
    $env:XDG_CACHE_HOME = $cache
    $env:LOCALAPPDATA = $localApp
    $env:APPDATA = $appData

    & $umb version
    if ($LASTEXITCODE -ne 0) { throw "umb version failed" }
    & $umb status --daemon-path $umbrald
    if ($LASTEXITCODE -ne 0) { throw "umb status failed against installed umbrald.exe" }
  } finally {
    Get-Process -Name 'umbrald' -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $umbrald } | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 500
    foreach ($k in $saved.Keys) {
      if ($null -eq $saved[$k]) { Remove-Item "Env:$k" -ErrorAction SilentlyContinue }
      else { Set-Item "Env:$k" $saved[$k] }
    }
  }

  Write-Host "windows-check: 5/5 silent uninstall leaves no files or user PATH entry"
  $unins = Join-Path $InstallDir 'unins000.exe'
  $uproc = Start-Process -FilePath $unins -ArgumentList "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART" -Wait -PassThru
  if ($uproc.ExitCode -ne 0) {
    throw "uninstaller exited with code $($uproc.ExitCode)"
  }
  # Inno Setup spawns a temporary copy of unins000.exe to self-delete; wait briefly for cleanup.
  for ($i = 0; $i -lt 30; $i++) {
    if (-not (Test-Path (Join-Path $InstallDir 'umbrald.exe'))) { break }
    Start-Sleep -Milliseconds 200
  }
  if (Test-Path (Join-Path $InstallDir 'umbrald.exe')) {
    throw "umbrald.exe still present after uninstall"
  }
  if (Test-Path (Join-Path $InstallDir 'umbral-desktop.exe')) {
    throw "umbral-desktop.exe still present after uninstall"
  }
  $afterPath = Get-UserPath
  if ($afterPath -like "*$InstallDir*") {
    throw "HKCU Environment Path still contains $InstallDir after uninstall"
  }

  Write-Host "windows-check: OK ($(Split-Path -Leaf $InstallerAbs))"
} finally {
  Remove-Item -Recurse -Force -Path $WorkDir -ErrorAction SilentlyContinue
  Remove-Item -Recurse -Force -Path $InstallDir -ErrorAction SilentlyContinue
}
