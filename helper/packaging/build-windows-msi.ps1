param(
    [string]$Wix = "wix"
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$Manifest = Get-Content (Join-Path $RepoRoot "extension\manifest.json") -Raw | ConvertFrom-Json
$Version = $Manifest.version
$HostName = "com.kitsuray.helper"
$LegacyHostName = "com.vless.eevee.helper"
$IdDefinitions = Get-Content (Join-Path $RepoRoot "helper\extension-ids.issinc") -Raw
if ($IdDefinitions -notmatch '#define CurrentExtensionId "([^"]+)"') {
    throw "Current extension ID is missing from helper\extension-ids.issinc."
}
$ExtensionId = $Matches[1]
if ($IdDefinitions -notmatch '#define LegacyExtensionId "([^"]+)"') {
    throw "Legacy extension ID is missing from helper\extension-ids.issinc."
}
$LegacyExtensionId = $Matches[1]
$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
$PayloadDir = Join-Path $TempDir "payload"
$XrayArchive = Join-Path $TempDir "xray.zip"
$OutputDir = Join-Path $RepoRoot "dist"
$OutputPath = Join-Path $OutputDir "kitsuray.v$Version.windows.x64.msi"

New-Item -ItemType Directory -Force -Path $PayloadDir, $OutputDir | Out-Null

try {
    Push-Location (Join-Path $RepoRoot "helper")
    try {
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        go build -ldflags "-H=windowsgui -X main.appVersion=$Version" -o (Join-Path $PayloadDir "helper.exe") .
        if ($LASTEXITCODE -ne 0) { throw "Go helper build failed." }
    } finally {
        Pop-Location
        Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
    }

    Push-Location (Join-Path $RepoRoot "helper\trayapp")
    try {
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        $env:CGO_ENABLED = "1"
        $env:CC = "gcc"
        go build -ldflags "-H=windowsgui -X main.appVersion=$Version" -o (Join-Path $PayloadDir "tray.exe") .
        if ($LASTEXITCODE -ne 0) { throw "Go tray build failed." }
    } finally {
        Pop-Location
        Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED, Env:CC -ErrorAction SilentlyContinue
    }

    Push-Location (Join-Path $RepoRoot "helper\updater")
    try {
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        go build -ldflags "-H=windowsgui" -o (Join-Path $PayloadDir "kitsuray-updater.exe") .
        if ($LASTEXITCODE -ne 0) { throw "Go updater build failed." }
    } finally {
        Pop-Location
        Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
    }

    $XrayRelease = Invoke-RestMethod -Uri "https://api.github.com/repos/XTLS/Xray-core/releases/latest"
    $XrayVersion = $XrayRelease.tag_name.TrimStart("v")
    Invoke-WebRequest `
        -Uri "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-windows-64.zip" `
        -OutFile $XrayArchive
    Expand-Archive -Path $XrayArchive -DestinationPath $TempDir
    Copy-Item (Join-Path $TempDir "xray.exe"), (Join-Path $TempDir "geoip.dat"), (Join-Path $TempDir "geosite.dat") $PayloadDir
    $Python = Get-Command python -ErrorAction SilentlyContinue
    if (-not $Python) { $Python = Get-Command py -ErrorAction SilentlyContinue }
    if (-not $Python) { throw "Python 3 is required to download proxy cores." }
    if ([System.IO.Path]::GetFileNameWithoutExtension($Python.Source) -eq "py") {
        & $Python.Source -3 (Join-Path $PSScriptRoot "download-cores.py") windows amd64 $PayloadDir `
            --helper-version $Version --xray-version $XrayVersion
    } else {
        & $Python.Source (Join-Path $PSScriptRoot "download-cores.py") windows amd64 $PayloadDir `
            --helper-version $Version --xray-version $XrayVersion
    }
    if ($LASTEXITCODE -ne 0) { throw "Downloading sing-box and Mihomo failed." }
    Copy-Item (Join-Path $RepoRoot "helper\trayapp\icon.ico") (Join-Path $PayloadDir "icon.ico")

    $NativeManifest = @{
        name            = $HostName
        description     = "KitsuRay helper"
        path            = "C:\Program Files\KitsuRay\helper.exe"
        type            = "stdio"
        allowed_origins = @("chrome-extension://$ExtensionId/", "chrome-extension://$LegacyExtensionId/")
    } | ConvertTo-Json
    Set-Content -Path (Join-Path $PayloadDir "$HostName.json") -Value $NativeManifest -Encoding ascii
    $LegacyNativeManifest = @{
        name            = $LegacyHostName
        description     = "KitsuRay helper (legacy host name)"
        path            = "C:\Program Files\KitsuRay\helper.exe"
        type            = "stdio"
        allowed_origins = @("chrome-extension://$ExtensionId/", "chrome-extension://$LegacyExtensionId/")
    } | ConvertTo-Json
    Set-Content -Path (Join-Path $PayloadDir "$LegacyHostName.json") -Value $LegacyNativeManifest -Encoding ascii

    $PortableDir = Join-Path $TempDir "portable"
    New-Item -ItemType Directory -Force -Path $PortableDir | Out-Null
    Get-ChildItem -LiteralPath $PayloadDir -Exclude "$HostName.json", "$LegacyHostName.json", "icon.ico" |
        Copy-Item -Destination $PortableDir -Recurse -Force
    $PortableExtensionDir = Join-Path $PortableDir "extension"
    New-Item -ItemType Directory -Force -Path $PortableExtensionDir | Out-Null
    Copy-Item -Path (Join-Path $RepoRoot "extension\*") `
        -Destination $PortableExtensionDir -Recurse -Force
    Copy-Item (Join-Path $PayloadDir "components.json") (Join-Path $OutputDir "components-windows-x64.json")
    Compress-Archive -Path (Join-Path $PortableDir "*") `
        -DestinationPath (Join-Path $OutputDir "kitsuray.windows.x64.portable.zip") -Force

    & $Wix build `
        -arch x64 `
        -d "AppVersion=$Version" `
        -d "PayloadDir=$PayloadDir" `
        -o $OutputPath `
        (Join-Path $PSScriptRoot "windows\KitsuRay.wxs")
    if ($LASTEXITCODE -ne 0) { throw "WiX MSI build failed." }

    Write-Host "Created $OutputPath"
} finally {
    Remove-Item -LiteralPath $TempDir -Recurse -Force
}
