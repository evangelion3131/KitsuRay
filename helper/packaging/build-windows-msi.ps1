param(
    [string]$Wix = "wix"
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$Manifest = Get-Content (Join-Path $RepoRoot "extension\manifest.json") -Raw | ConvertFrom-Json
$Version = $Manifest.version
$ExtensionPackage = Join-Path $RepoRoot "dist\extension"
if (-not (Test-Path (Join-Path $ExtensionPackage "manifest.json"))) {
    throw "Build the extension package first: npm ci && npm run build:extension"
}
$BuiltExtensionManifest = Get-Content (Join-Path $ExtensionPackage "manifest.json") -Raw | ConvertFrom-Json
if ($BuiltExtensionManifest.version -ne $Version) {
    throw "Built extension version $($BuiltExtensionManifest.version) does not match source version $Version; rebuild it."
}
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
    $GtkPrefix = "C:\msys64\mingw64"
    $GtkBin = Join-Path $GtkPrefix "bin"
    $Objdump = Join-Path $GtkBin "objdump.exe"
    $SchemaCompiler = Join-Path $GtkBin "glib-compile-schemas.exe"
    $env:PATH = "$GtkBin;$env:PATH"
    $env:PKG_CONFIG_PATH = "$(Join-Path $GtkPrefix 'lib\pkgconfig');$(Join-Path $GtkPrefix 'share\pkgconfig')"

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
        $env:CGO_ENABLED = "1"
        $env:CC = "gcc"
        go build -ldflags "-H=windowsgui" -o (Join-Path $PayloadDir "kitsuray-updater.exe") .
        if ($LASTEXITCODE -ne 0) { throw "Go updater build failed." }
    } finally {
        Pop-Location
        Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED, Env:CC -ErrorAction SilentlyContinue
    }

    if (-not (Test-Path $Objdump) -or -not (Test-Path $SchemaCompiler)) {
        throw "The GTK4 runtime and development tools are required under $GtkPrefix."
    }

    $PendingDlls = [System.Collections.Generic.Queue[string]]::new()
    $SeenDlls = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
    foreach ($Executable in @("tray.exe", "kitsuray-updater.exe")) {
        $Imports = & $Objdump -p (Join-Path $PayloadDir $Executable) |
            Select-String -Pattern "DLL Name:\s*(.+)$"
        foreach ($Import in $Imports) {
            $PendingDlls.Enqueue($Import.Matches[0].Groups[1].Value.Trim())
        }
    }
    while ($PendingDlls.Count -gt 0) {
        $DllName = $PendingDlls.Dequeue()
        if (-not $SeenDlls.Add($DllName)) { continue }
        $DllPath = Join-Path $GtkBin $DllName
        if (-not (Test-Path $DllPath)) { continue }
        Copy-Item $DllPath (Join-Path $PayloadDir $DllName) -Force
        $Imports = & $Objdump -p $DllPath | Select-String -Pattern "DLL Name:\s*(.+)$"
        foreach ($Import in $Imports) {
            $PendingDlls.Enqueue($Import.Matches[0].Groups[1].Value.Trim())
        }
    }

    $GtkShare = Join-Path $GtkPrefix "share"
    foreach ($RelativePath in @("gtk-4.0", "glib-2.0\schemas", "icons\Adwaita", "icons\hicolor")) {
        $Source = Join-Path $GtkShare $RelativePath
        if (Test-Path $Source) {
            $Destination = Join-Path (Join-Path $PayloadDir "share") $RelativePath
            New-Item -ItemType Directory -Force -Path (Split-Path $Destination) | Out-Null
            Copy-Item $Source $Destination -Recurse -Force
        }
    }
    $SchemaDirectory = Join-Path $PayloadDir "share\glib-2.0\schemas"
    & $SchemaCompiler $SchemaDirectory
    if ($LASTEXITCODE -ne 0) { throw "Compiling GTK4 GSettings schemas failed." }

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
    Copy-Item -Path (Join-Path $ExtensionPackage "*") `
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
