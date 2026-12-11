; Umbral Windows x86_64 / ARM64 Per-User Installer (T-PKG-14, T-PKG-18, REQ-PKG-015, REQ-PKG-017, REQ-PKG-005, ADR-0003).
; Bundles umbrald.exe, umb.exe, umbral-code.exe, umbral-desktop.exe (pure-Go Fyne v2, zero
; WebView2 Runtime dependency), and ghostty-vt.dll into %LOCALAPPDATA%\Programs\Umbral.

#ifndef AppVersion
  #define AppVersion "0.0.0-dev"
#endif
#ifndef AppArch
  #define AppArch "amd64"
#endif
#if AppArch == "arm64"
  #define ArchAllowed "arm64"
#else
  #define ArchAllowed "x64compatible"
#endif
#ifndef BinDir
  #define BinDir "..\..\bin"
#endif
#ifndef OutDir
  #define OutDir "..\..\dist"
#endif
#ifndef RepoRoot
  #define RepoRoot "..\.."
#endif

[Setup]
AppId=io.github.ecrespo.Umbral
AppName=Umbral
AppVersion={#AppVersion}
AppPublisher=Ernesto Crespo
AppPublisherURL=https://github.com/ecrespo/umbral
AppSupportURL=https://github.com/ecrespo/umbral/issues
DefaultDirName={localappdata}\Programs\Umbral
DefaultGroupName=Umbral
PrivilegesRequired=lowest
ArchitecturesAllowed={#ArchAllowed}
ArchitecturesInstallIn64BitMode={#ArchAllowed}
DisableProgramGroupPage=yes
ChangesEnvironment=yes
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
SetupIconFile={#RepoRoot}\assets\branding\umbral-icons\windows\umbral.ico
UninstallDisplayIcon={app}\umbral-desktop.exe
UninstallDisplayName=Umbral
OutputDir={#OutDir}
OutputBaseFilename=Umbral-{#AppVersion}-windows-{#AppArch}-setup

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Components]
Name: "core"; Description: "Umbral daemon, CLI (umb), and Umbral Code terminal client (umbral-code)"; Types: full compact custom; Flags: fixed
Name: "desktop"; Description: "Umbral Desktop GUI (pure-Go Fyne v2, no WebView2 required)"; Types: full

[Files]
Source: "{#BinDir}\umbrald.exe"; DestDir: "{app}"; Components: core; Flags: ignoreversion
Source: "{#BinDir}\umb.exe"; DestDir: "{app}"; Components: core; Flags: ignoreversion
Source: "{#BinDir}\umbral-code.exe"; DestDir: "{app}"; Components: core; Flags: ignoreversion
Source: "{#BinDir}\ghostty-vt.dll"; DestDir: "{app}"; Components: core; Flags: ignoreversion
Source: "{#BinDir}\umbral-desktop.exe"; DestDir: "{app}"; Components: desktop; Flags: ignoreversion
Source: "{#RepoRoot}\LICENSE"; DestDir: "{app}"; Components: core; Flags: ignoreversion

[Icons]
Name: "{group}\Umbral"; Filename: "{app}\umbral-desktop.exe"; Components: desktop
Name: "{group}\Umbral Code"; Filename: "{app}\umbral-code.exe"; Components: core
Name: "{group}\Uninstall Umbral"; Filename: "{uninstallexe}"

[Code]
const
  EnvKey = 'Environment';

function NormalizePathEntry(const S: string): string;
begin
  Result := Trim(S);
  while (Length(Result) > 1) and (Result[Length(Result)] = '\') do
    Delete(Result, Length(Result), 1);
end;

procedure AddDirToUserPath(const Dir: string);
var
  Paths, NormDir, Part, Remaining: string;
  P: Integer;
begin
  NormDir := Uppercase(NormalizePathEntry(Dir));
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths) then
    Paths := '';

  Remaining := Paths;
  while Remaining <> '' do
  begin
    P := Pos(';', Remaining);
    if P > 0 then
    begin
      Part := Copy(Remaining, 1, P - 1);
      Delete(Remaining, 1, P);
    end
    else
    begin
      Part := Remaining;
      Remaining := '';
    end;
    if Uppercase(NormalizePathEntry(Part)) = NormDir then
      Exit;
  end;

  if (Paths <> '') and (Paths[Length(Paths)] <> ';') then
    Paths := Paths + ';';
  Paths := Paths + NormalizePathEntry(Dir);
  RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths);
end;

procedure RemoveDirFromUserPath(const Dir: string);
var
  Paths, NormDir, Part, Remaining, NewPaths: string;
  P: Integer;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths) then
    Exit;

  NormDir := Uppercase(NormalizePathEntry(Dir));
  Remaining := Paths;
  NewPaths := '';
  while Remaining <> '' do
  begin
    P := Pos(';', Remaining);
    if P > 0 then
    begin
      Part := Copy(Remaining, 1, P - 1);
      Delete(Remaining, 1, P);
    end
    else
    begin
      Part := Remaining;
      Remaining := '';
    end;
    if (Trim(Part) <> '') and (Uppercase(NormalizePathEntry(Part)) <> NormDir) then
    begin
      if NewPaths <> '' then
        NewPaths := NewPaths + ';';
      NewPaths := NewPaths + Part;
    end;
  end;
  RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', NewPaths);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
    AddDirToUserPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
    RemoveDirFromUserPath(ExpandConstant('{app}'));
end;
