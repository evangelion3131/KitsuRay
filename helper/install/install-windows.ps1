# Установка KitsuRay helper на Windows.
# Запуск: powershell -ExecutionPolicy Bypass -File install-windows.ps1

$ErrorActionPreference = "Stop"
$HostName = "com.kitsuray.helper"
$LegacyHostName = "com.vless.eevee.helper"

$AppDir = "$env:LOCALAPPDATA\kitsuray"
$LegacyAppDir = "$env:LOCALAPPDATA\vless-eevee"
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

if (-not (Test-Path "$ScriptDir\helper.exe")) {
    throw "Не найден helper.exe рядом с установщиком."
}
& "$ScriptDir\helper.exe" -cleanup-legacy
if ($LASTEXITCODE -ne 0) { throw "Не удалось остановить старые процессы vless-eevee." }
Remove-ItemProperty -Path "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run" `
    -Name "vless-eevee-tray" -ErrorAction SilentlyContinue
Remove-ItemProperty -Path "HKLM:\Software\Microsoft\Windows\CurrentVersion\Run" `
    -Name "vless-eevee-worker" -ErrorAction SilentlyContinue

if ((Test-Path $LegacyAppDir) -and -not (Test-Path $AppDir)) {
    Move-Item -LiteralPath $LegacyAppDir -Destination $AppDir
}
New-Item -ItemType Directory -Force -Path $AppDir | Out-Null

# Бинарники должны лежать рядом со скриптом: helper.exe и xray.exe.
Copy-Item "$ScriptDir\helper.exe" "$AppDir\helper.exe" -Force
Copy-Item "$ScriptDir\xray.exe"   "$AppDir\xray.exe"   -Force
if (-not (Test-Path "$ScriptDir\kitsuray-updater.exe")) {
    throw "Не найден kitsuray-updater.exe рядом с установщиком."
}
Copy-Item "$ScriptDir\kitsuray-updater.exe" "$AppDir\kitsuray-updater.exe" -Force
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
    description     = "KitsuRay helper"
    path            = "$AppDir\helper.exe"
    type            = "stdio"
    allowed_origins = @("chrome-extension://$ExtensionId/", "chrome-extension://$LegacyExtensionId/")
} | ConvertTo-Json
$LegacyManifest = @{
    name            = $LegacyHostName
    description     = "KitsuRay helper (legacy host name)"
    path            = "$AppDir\helper.exe"
    type            = "stdio"
    allowed_origins = @("chrome-extension://$ExtensionId/", "chrome-extension://$LegacyExtensionId/")
} | ConvertTo-Json

$ManifestPath = "$AppDir\$HostName.json"
Set-Content -Path $ManifestPath -Value $Manifest -Encoding UTF8
$LegacyManifestPath = "$AppDir\$LegacyHostName.json"
Set-Content -Path $LegacyManifestPath -Value $LegacyManifest -Encoding UTF8

# Регистрируем host в реестре (только для текущего пользователя, без прав администратора)
$RegPath = "HKCU:\Software\Google\Chrome\NativeMessagingHosts\$HostName"
New-Item -Path $RegPath -Force | Out-Null
Set-ItemProperty -Path $RegPath -Name "(Default)" -Value $ManifestPath
$LegacyRegPath = "HKCU:\Software\Google\Chrome\NativeMessagingHosts\$LegacyHostName"
New-Item -Path $LegacyRegPath -Force | Out-Null
Set-ItemProperty -Path $LegacyRegPath -Name "(Default)" -Value $LegacyManifestPath

foreach ($binary in @("helper.exe", "tray.exe", "vless-eevee-updater.exe", "xray.exe", "sing-box.exe", "mihomo.exe", "geoip.dat", "geosite.dat", "components.json")) {
    Remove-Item -LiteralPath (Join-Path $LegacyAppDir $binary) -Force -ErrorAction SilentlyContinue
}
Remove-Item -LiteralPath (Join-Path $LegacyAppDir "$LegacyHostName.json") -Force -ErrorAction SilentlyContinue
if (Test-Path $LegacyAppDir) {
    Remove-Item -LiteralPath $LegacyAppDir -Force -ErrorAction SilentlyContinue
}

Write-Host "Готово. KitsuRay helper установлен в $AppDir"
Write-Host "Перезапустите Chrome, если он был открыт."
