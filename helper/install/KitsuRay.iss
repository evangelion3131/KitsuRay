; ============================================================
; KitsuRay — установщик для Windows (Inno Setup 6.3+).
;
; Ставит helper.exe / updater / xray.exe / geoip.dat / geosite.dat в
; %LOCALAPPDATA%\kitsuray и регистрирует Native Messaging host
; для Chrome. БЕЗ прав администратора (PrivilegesRequired=lowest).
;
; Компилировать в папке, где рядом лежат helper.exe, xray.exe,
; kitsuray-updater.exe, components.json, geoip.dat, geosite.dat
; (т.е. содержимое dist\win\).
; Результат: KitsuRay-Setup.exe (не подписан — SmartScreen предупредит).
; ============================================================

#include "extension-ids.issinc"

#define AppName    "KitsuRay"
#define AppVersion "2.2.5"
#define HostName   "com.kitsuray.helper"
#define LegacyHostName "com.vless.eevee.helper"

[Setup]
AppId={{B7E4C2A1-3F5D-4A6E-9C8B-1D2E3F4A5B6C}
AppName={#AppName}
AppVersion={#AppVersion}
AppPublisher=KitsuRay
; Домашняя папка пользователя — без прав администратора
PrivilegesRequired=lowest
DefaultDirName={localappdata}\KitsuRay
DisableDirPage=yes
DisableProgramGroupPage=yes
; Бинарники 64-битные
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=.
OutputBaseFilename=KitsuRay-Setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
UninstallDisplayName={#AppName}

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "ru"; MessagesFile: "compiler:Languages\Russian.isl"

[Files]
Source: "helper.exe";  DestDir: "{app}"; Flags: ignoreversion
Source: "kitsuray-updater.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "components.json"; DestDir: "{app}"; Flags: ignoreversion
Source: "xray.exe";    DestDir: "{app}"; Flags: ignoreversion
Source: "geoip.dat";   DestDir: "{app}"; Flags: ignoreversion
Source: "geosite.dat"; DestDir: "{app}"; Flags: ignoreversion

[Registry]
; Native Messaging host для Chrome. HKCU — без прав администратора.
; Значение по умолчанию = путь к манифесту. Ключ удаляется при деинсталляции.
Root: HKCU; Subkey: "Software\Google\Chrome\NativeMessagingHosts\{#HostName}"; \
  ValueType: string; ValueName: ""; ValueData: "{app}\{#HostName}.json"; \
  Flags: uninsdeletekey
Root: HKCU; Subkey: "Software\Google\Chrome\NativeMessagingHosts\{#LegacyHostName}"; \
  ValueType: string; ValueName: ""; ValueData: "{app}\{#LegacyHostName}.json"; \
  Flags: uninsdeletekey

[Code]
// Пишем манифест Native Messaging с реальным путём к helper.exe и ID расширения.
// Путь в JSON требует экранирования обратных слэшей (\  ->  \\).
procedure WriteNativeManifest(ManifestHostName: string);
var
  ManifestPath, HelperPath, Json: string;
begin
  ManifestPath := ExpandConstant('{app}\' + ManifestHostName + '.json');
  HelperPath := ExpandConstant('{app}\helper.exe');
  StringChangeEx(HelperPath, '\', '\\', True);
  Json :=
    '{' + #13#10 +
    '  "name": "' + ManifestHostName + '",' + #13#10 +
    '  "description": "KitsuRay helper",' + #13#10 +
    '  "path": "' + HelperPath + '",' + #13#10 +
    '  "type": "stdio",' + #13#10 +
    '  "allowed_origins": ["chrome-extension://{#CurrentExtensionId}/", "chrome-extension://{#LegacyExtensionId}/"]' + #13#10 +
    '}' + #13#10;
  SaveStringToFile(ManifestPath, Json, False);
end;

procedure WriteNativeManifests();
begin
  WriteNativeManifest('{#HostName}');
  WriteNativeManifest('{#LegacyHostName}');
end;

procedure CleanupLegacyInstallation();
var
  ResultCode: Integer;
  LegacyDir: string;
begin
  RegDeleteValue(HKEY_CURRENT_USER,
    'Software\Microsoft\Windows\CurrentVersion\Run', 'vless-eevee-tray');
  RegDeleteValue(HKEY_CURRENT_USER,
    'Software\Microsoft\Windows\CurrentVersion\Run', 'vless-eevee-worker');
  if not Exec(ExpandConstant('{app}\helper.exe'), '-cleanup-legacy', '',
      SW_HIDE, ewWaitUntilTerminated, ResultCode) then
    RaiseException('Не удалось запустить очистку старых процессов vless-eevee.');
  if ResultCode <> 0 then
    RaiseException('Не удалось остановить старые процессы vless-eevee.');

  DeleteFile(ExpandConstant('{app}\vless-eevee-updater.exe'));
  DeleteFile(ExpandConstant('{app}\tray.exe'));
  LegacyDir := ExpandConstant('{localappdata}\vless-eevee');
  if CompareText(LegacyDir, ExpandConstant('{app}')) <> 0 then
  begin
    DeleteFile(LegacyDir + '\helper.exe');
    DeleteFile(LegacyDir + '\tray.exe');
    DeleteFile(LegacyDir + '\vless-eevee-updater.exe');
    DeleteFile(LegacyDir + '\xray.exe');
    DeleteFile(LegacyDir + '\sing-box.exe');
    DeleteFile(LegacyDir + '\mihomo.exe');
    DeleteFile(LegacyDir + '\geoip.dat');
    DeleteFile(LegacyDir + '\geosite.dat');
    DeleteFile(LegacyDir + '\components.json');
    DeleteFile(LegacyDir + '\com.vless.eevee.helper.json');
    RemoveDir(LegacyDir);
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
  begin
    CleanupLegacyInstallation();
    WriteNativeManifests();
  end;
end;

// При деинсталляции удаляем сгенерированный манифест (файлы из [Files] и ключ
// реестра Inno удалит сам).
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
  begin
    DeleteFile(ExpandConstant('{app}\{#HostName}.json'));
    DeleteFile(ExpandConstant('{app}\{#LegacyHostName}.json'));
  end;
end;
