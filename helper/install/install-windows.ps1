# Установка vless-eevee helper на Windows.
# Запуск: powershell -ExecutionPolicy Bypass -File install-windows.ps1

$ErrorActionPreference = "Stop"
$HostName = "com.vless.eevee.helper"

$AppDir = "$env:LOCALAPPDATA\vless-eevee"
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = (Resolve-Path (Join-Path $ScriptDir "..\..")).Path
$IdDefinitions = Get-Content (Join-Path $RepoRoot "helper\extension-ids.issinc") -Raw
if ($IdDefinitions -notmatch '#define CurrentExtensionId "([^"]+)"') {
    throw "Current extension ID is missing from helper\extension-ids.issinc."
}
$ExtensionId = $Matches[1]
if ($IdDefinitions -notmatch '#define LegacyExtensionId "([^"]+)"') {
    throw "Legacy extension ID is missing from helper\extension-ids.issinc."
}
$LegacyExtensionId = $Matches[1]
$Version = (Get-Content (Join-Path $RepoRoot "extension\manifest.json") -Raw | ConvertFrom-Json).version

New-Item -ItemType Directory -Force -Path $AppDir | Out-Null

# Бинарники должны лежать рядом со скриптом: helper.exe и xray.exe.
Copy-Item "$ScriptDir\helper.exe" "$AppDir\helper.exe" -Force
Copy-Item "$ScriptDir\xray.exe"   "$AppDir\xray.exe"   -Force
if (-not (Test-Path "$ScriptDir\vless-eevee-updater.exe")) {
    throw "Не найден vless-eevee-updater.exe рядом с установщиком."
}
Copy-Item "$ScriptDir\vless-eevee-updater.exe" "$AppDir\vless-eevee-updater.exe" -Force
$Python = Get-Command python -ErrorAction SilentlyContinue
if (-not $Python) { $Python = Get-Command py -ErrorAction SilentlyContinue }
if (-not $Python) { throw "Для загрузки sing-box и Mihomo требуется Python 3." }
$Downloader = Join-Path $ScriptDir "..\packaging\download-cores.py"
$XrayRelease = Invoke-RestMethod -Uri "https://api.github.com/repos/XTLS/Xray-core/releases/latest"
$XrayVersion = $XrayRelease.tag_name.TrimStart("v")
if ([System.IO.Path]::GetFileNameWithoutExtension($Python.Source) -eq "py") {
    & $Python.Source -3 $Downloader windows amd64 $AppDir `
        --helper-version $Version --xray-version $XrayVersion
} else {
    & $Python.Source $Downloader windows amd64 $AppDir `
        --helper-version $Version --xray-version $XrayVersion
}
if ($LASTEXITCODE -ne 0) { throw "Не удалось загрузить sing-box и Mihomo." }

# Базы geoip/geosite нужны xray для routing-правил вида geosite:category-ru /
# geoip:ru — без них конфиг из подписки не загрузится. Кладём рядом с xray.
foreach ($dat in @("geoip.dat", "geosite.dat")) {
    if (Test-Path "$ScriptDir\$dat") {
        Copy-Item "$ScriptDir\$dat" "$AppDir\$dat" -Force
    } else {
        Write-Host "ВНИМАНИЕ: $dat не найден рядом со скриптом — конфиги с geosite/geoip правилами не заработают."
    }
}

$Manifest = @{
    name            = $HostName
    description     = "vless-eevee helper"
    path            = "$AppDir\helper.exe"
    type            = "stdio"
    allowed_origins = @("chrome-extension://$ExtensionId/", "chrome-extension://$LegacyExtensionId/")
} | ConvertTo-Json

$ManifestPath = "$AppDir\$HostName.json"
Set-Content -Path $ManifestPath -Value $Manifest -Encoding UTF8

# Регистрируем host в реестре (только для текущего пользователя, без прав администратора)
$RegPath = "HKCU:\Software\Google\Chrome\NativeMessagingHosts\$HostName"
New-Item -Path $RegPath -Force | Out-Null
Set-ItemProperty -Path $RegPath -Name "(Default)" -Value $ManifestPath

Write-Host "Готово. vless-eevee helper установлен в $AppDir"
Write-Host "Перезапустите Chrome, если он был открыт."
