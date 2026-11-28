#!/usr/bin/env python3
import json
import pathlib
import re
import sys
import xml.etree.ElementTree as ET

ROOT = pathlib.Path(__file__).resolve().parents[2]
EXTENSION_ID = "pflnlemikfjdffpkadjjemologkalkcl"
HOST_NAME = "com.vless.eevee.helper"


def fail(message):
    print(f"FAIL: {message}", file=sys.stderr)
    raise SystemExit(1)


manifest = json.loads((ROOT / "extension/manifest.json").read_text())
if manifest["name"] != "vless-eevee":
    fail("extension name is not vless-eevee")
if manifest["manifest_version"] != 3:
    fail("extension is not Manifest V3")
if "update_url" in manifest:
    fail("extension must not use CRX-based browser updates")
if "privacy" not in manifest["permissions"]:
    fail("extension is missing the Chrome privacy permission")

popup_html = (ROOT / "extension/popup.html").read_text()
popup_js = (ROOT / "extension/popup.js").read_text()
html_ids = set(re.findall(r'\bid="([^"]+)"', popup_html))
js_ids = set(re.findall(r'\$\("([^"]+)"\)', popup_js))
missing_ids = sorted(js_ids - html_ids)
if missing_ids:
    fail(f"popup.js references missing popup.html elements: {', '.join(missing_ids)}")
for setting_id in ("optCore", "optLeakProtection"):
    if setting_id not in html_ids:
        fail(f"settings UI is missing {setting_id}")

scripts = (
    ROOT / "helper/packaging/build-linux-deb.sh",
    ROOT / "helper/packaging/build-macos-pkg.sh",
    ROOT / "helper/packaging/build-windows-msi.ps1",
)
for path in scripts:
    if not path.is_file():
        fail(f"missing packaging script: {path}")

linux_text = scripts[0].read_text()
if EXTENSION_ID not in linux_text or HOST_NAME not in linux_text:
    fail("Linux package is missing stable native messaging identifiers")
if "/opt/vless-eevee/helper" not in linux_text:
    fail("Linux package has wrong helper path")
if 'cd "$REPO_ROOT/helper"\n  # Use libc/NSS DNS resolution' not in linux_text or \
        'CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" go build' not in linux_text:
    fail("Linux helper must use the system DNS resolver")
if 'OUTPUT="$REPO_ROOT/dist/vless-eevee.v${VERSION}.linux.${ARCH}.deb"' not in linux_text:
    fail("Linux package output must include its version and architecture")
if ".crx" in linux_text.lower():
    fail("Linux package must not build or bundle a CRX")
if "trayapp" not in linux_text or "vless-eevee-tray.desktop" not in linux_text:
    fail("Linux package is missing the tray app")
if "/usr/share/applications/vless-eevee.desktop" not in linux_text:
    fail("Linux package is missing the application launcher")
if "Exec=/opt/vless-eevee/tray -data-dir /var/lib/vless-eevee" not in linux_text:
    fail("Linux application launcher is not configured to start the tray")
if "Depends: libayatana-appindicator3-1" not in linux_text:
    fail("Linux package is missing the tray runtime dependency")

postinst = (ROOT / "helper/packaging/linux/postinst").read_text()
prerm = (ROOT / "helper/packaging/linux/prerm").read_text()
if "vless-eevee-worker.service" not in postinst:
    fail("Linux post-install does not start Worker")
if "systemctl restart vless-eevee-worker.service" not in postinst:
    fail("Linux post-install does not restart an already running Worker")
if "external_crx" in postinst:
    fail("Linux post-install must not create CRX extension policies")
if "remove_legacy_extension_policy" not in postinst or "/var/lib/vless-eevee/vless-eevee.crx" not in postinst:
    fail("Linux post-install must remove policies and files from older CRX installs")
if "disable --now vless-eevee-worker.service" not in prerm:
    fail("Linux removal does not stop Worker")

wix = ROOT / "helper/packaging/windows/vless-eevee.wxs"
try:
    ET.parse(wix)
except Exception as exc:
    fail(f"WiX XML is invalid: {exc}")
wix_text = wix.read_text()
for required in ("tray.exe", "sing-box.exe", "mihomo.exe", "StartWorker", "StopWorker", "StartMenuShortcut", HOST_NAME):
    if required not in wix_text:
        fail(f"WiX package is missing {required}")
if ".crx" in wix_text.lower():
    fail("Windows package must not bundle a CRX")
if '<Icon Id="VlessEeveeIcon"' not in wix_text or 'Icon="VlessEeveeIcon"' not in wix_text:
    fail("Windows package must assign the application icon to its shortcut")
if "LocalAppDataFolder" not in wix_text or "%LOCALAPPDATA%\\vless-eevee" not in wix_text:
    fail("Windows worker must keep writable configuration outside the install directory")

mac_text = scripts[1].read_text()
if "LaunchDaemons/com.vless.eevee.worker.plist" not in mac_text:
    fail("macOS package is missing LaunchDaemon")
if "NativeMessagingHosts" not in mac_text:
    fail("macOS package is missing Native Messaging registration")
if ".crx" in mac_text.lower():
    fail("macOS package must not build or bundle a CRX")
if "iconutil -c icns" not in mac_text or "CFBundleIconFile" not in mac_text:
    fail("macOS app bundle must include its ICNS application icon")
if "trayapp" not in mac_text or "LaunchAgents" not in mac_text or "com.vless.eevee.tray.plist" not in mac_text:
    fail("macOS package is missing the tray app")
if 'OUTPUT="$REPO_ROOT/dist/vless-eevee.v${VERSION}.macos.${PACKAGE_ARCH}.pkg"' not in mac_text:
    fail("macOS package output must include its version and architecture")

windows_text = scripts[2].read_text()
if '$OutputPath = Join-Path $OutputDir "vless-eevee.v$Version.windows.x64.msi"' not in windows_text:
    fail("Windows package output must include its version and architecture")
if ".crx" in windows_text.lower():
    fail("Windows package must not build or bundle a CRX")
downloader = ROOT / "helper/packaging/download-cores.py"
if not downloader.is_file():
    fail("package builds are missing the proxy-core downloader")
if 'download-cores.py" linux "$GOARCH"' not in linux_text:
    fail("Linux package is missing sing-box and Mihomo")
if 'download-cores.py" darwin "$GOARCH"' not in mac_text:
    fail("macOS package is missing sing-box and Mihomo")
if "download-cores.py" not in windows_text:
    fail("Windows package is missing sing-box and Mihomo")
if "codesign --force --sign - \"$APP_DIR/sing-box\"" not in mac_text or \
        "codesign --force --sign - \"$APP_DIR/mihomo\"" not in mac_text:
    fail("macOS package must sign the bundled proxy cores")
mac_manual_text = (ROOT / "helper/install/install-macos.sh").read_text()
if 'for binary in helper vless-eevee-updater xray sing-box mihomo' not in mac_manual_text:
    fail("macOS manual install must sign all installed proxy binaries")

updater_module = ROOT / "helper/updater/go.mod"
if not updater_module.is_file():
    fail("standalone updater Go module is missing")
for path in (
    ROOT / "helper/install/install-linux.sh",
    ROOT / "helper/install/install-macos.sh",
    ROOT / "helper/install/install-windows.ps1",
    ROOT / "helper/install/vless-eevee.iss",
    *scripts,
):
    if "vless-eevee-updater" not in path.read_text():
        fail(f"{path.name} does not install the updater")
if "components.json" not in windows_text or "vless-eevee-updater.exe" not in wix_text:
    fail("Windows MSI must install updater metadata and binary")
if "components.json" not in linux_text or "vless-eevee-updater" not in linux_text:
    fail("Linux package must install updater metadata and binary")
if "components.json" not in mac_text or "vless-eevee-updater" not in mac_text:
    fail("macOS package must install updater metadata and binary")

workflow = (ROOT / ".github/workflows/build-installers.yml").read_text()
if ".crx" in workflow.lower() or "vless-eevee-updates.xml" in workflow:
    fail("release workflow must not build or publish CRX assets")
for expected in (
    'target="dist/vless-eevee.${TAG}.linux.${architecture}.deb"',
    'target="dist/vless-eevee.${TAG}.windows.x64.msi"',
    'if tag != f"v{version}":',
):
    if expected not in workflow:
        fail(f"release workflow is missing versioned asset behavior: {expected}")
for expected in ("portable.tar.gz", "portable.zip", "checksums.txt", "manifest.json", "components-*.json"):
    if expected not in workflow:
        fail(f"release workflow is missing portable updater metadata: {expected}")
if (ROOT / "helper/packaging/build-extension-crx.sh").exists():
    fail("obsolete CRX packaging script must be removed")

readme = (ROOT / "README.md").read_text()
if "На **Linux**, **Windows** и **macOS** расширение устанавливается из ZIP:" not in readme:
    fail("README must document unpacked extension installation for Linux")
if ".crx" in readme.lower():
    fail("README must no longer describe CRX installation or updates")

tray_main = ROOT / "helper/trayapp/main.go"
tray_dir = ROOT / "helper/trayapp"
about_icon = tray_dir / "assets/about.png"
tray_icon = tray_dir / "icon.png"
template_icon = tray_dir / "icon-template.png"
windows_icon = tray_dir / "icon.ico"
if not about_icon.is_file() or "go:embed assets/about.png" not in tray_main.read_text():
    fail("tray app is missing its embedded About window icon")
if not tray_icon.is_file() or not template_icon.is_file():
    fail("tray app is missing platform-specific PNG icons")
if not windows_icon.is_file() or windows_icon.read_bytes()[2:4] != b"\x01\x00":
    fail("tray app is missing a valid Windows ICO icon")
tray_text = tray_main.read_text()
for menu_item in ("Менеджер обновлений", "О программе", "Выход"):
    if menu_item not in tray_text:
        fail(f"tray menu is missing {menu_item}")
for removed_menu_item in ("Проверить обновления", "Указать папку расширения"):
    if removed_menu_item in tray_text:
        fail(f"tray still contains removed menu item {removed_menu_item}")
if 'showManagerWindow(dataDir)' not in tray_text or '"ui", "--dir"' not in tray_text:
    fail("tray does not launch updater ui")
for obsolete in (
    "downloadAndLaunchInstaller", "downloadAndExtractExtension", "installerCommand",
    "extension-updates", "runUpdater(", "checkUpdates(", "configureExtensionDirectory(",
    "confirmUpdate(", "showNotification(",
):
    if obsolete in tray_text:
        fail(f"tray still contains direct update behavior: {obsolete}")
updater_ui = ROOT / "helper/updater/ui/index.html"
if not updater_ui.is_file():
    fail("updater UI page is missing")
updater_ui_text = updater_ui.read_text()
if "prefers-color-scheme" not in updater_ui_text or "chrome://extensions" not in updater_ui_text:
    fail("updater UI is missing theme or extension reload guidance")
if "https://" in updater_ui_text or "http://" in updater_ui_text:
    fail("updater UI must not load external resources")
updater_ui_source = (ROOT / "helper/updater/ui.go").read_text()
for endpoint in ("/api/status", "/api/check", "/api/apply", "/api/events", "/api/settings", "/api/pick-folder", "/api/heartbeat"):
    if endpoint not in updater_ui_source:
        fail(f"updater UI API is missing {endpoint}")
if "менеджер обновлений" not in readme.lower() or "выход" not in readme.lower():
    fail("README must document the tray menu and update manager")
if "vless-eevee-updater ui --dir" not in readme:
    fail("README must document the updater UI debug command")

print("Packaging integration checks passed")
