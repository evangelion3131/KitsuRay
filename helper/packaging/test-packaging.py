#!/usr/bin/env python3
import json
import pathlib
import re
import subprocess
import sys
import tarfile
import tempfile
import hashlib
import io
import xml.etree.ElementTree as ET

ROOT = pathlib.Path(__file__).resolve().parents[2]
HOST_NAME = "com.kitsuray.helper"
ID_SOURCE = ROOT / "helper/extension-ids.issinc"
ID_TEXT = ID_SOURCE.read_text()
CURRENT_ID_MATCH = re.search(r'^#define CurrentExtensionId "([a-z]+)"$', ID_TEXT, re.MULTILINE)
LEGACY_ID_MATCH = re.search(r'^#define LegacyExtensionId "([a-z]+)"$', ID_TEXT, re.MULTILINE)
if not CURRENT_ID_MATCH or not LEGACY_ID_MATCH:
    raise SystemExit("FAIL: canonical extension IDs are missing")
CURRENT_EXTENSION_ID = CURRENT_ID_MATCH.group(1)
LEGACY_EXTENSION_ID = LEGACY_ID_MATCH.group(1)
EXPECTED_EXTENSION_IDS = {
    "mdilffmfflbgpfoblgbgldgjhimldeff",
    LEGACY_EXTENSION_ID,
}
if CURRENT_EXTENSION_ID != "mdilffmfflbgpfoblgbgldgjhimldeff" or \
        len(EXPECTED_EXTENSION_IDS) != 2 or CURRENT_EXTENSION_ID == LEGACY_EXTENSION_ID:
    raise SystemExit("FAIL: canonical extension IDs are not set to the current and migration IDs")


def fail(message):
    print(f"FAIL: {message}", file=sys.stderr)
    raise SystemExit(1)


def check_origin_references(path, expected):
    source = path.read_text()
    origins = re.findall(r'chrome-extension://([^/\"\\]+)', source)
    if origins not in (expected, expected * 2):
        fail(f"{path.relative_to(ROOT)} must contain only the current and migration origins")


manifest = json.loads((ROOT / "extension/manifest.json").read_text())
localized_name = manifest.get("name")
if localized_name == "__MSG_extension_name__":
    localized_name = json.loads(
        (ROOT / "extension/_locales/en/messages.json").read_text()
    ).get("extension_name", {}).get("message")
if localized_name != "KitsuRay":
    fail("extension name is not KitsuRay")
if manifest["manifest_version"] != 3:
    fail("extension is not Manifest V3")
if "update_url" in manifest:
    fail("extension must not use CRX-based browser updates")
if "privacy" not in manifest["permissions"]:
    fail("extension is missing the Chrome privacy permission")
if "activeTab" not in manifest["permissions"] or "scripting" not in manifest["permissions"]:
    fail("extension action must be able to inject the panel into the active tab")
if "default_popup" in manifest.get("action", {}):
    fail("extension action must open the in-page panel instead of a browser popup")
web_resources = manifest.get("web_accessible_resources", [])
if not any(
    {"popup.html", "assets/*", "themes/*"}.issubset(resource.get("resources", [])) and
    "<all_urls>" in resource.get("matches", [])
    for resource in web_resources
):
    fail("the embedded popup and its assets must be available to the active page")
if set(manifest.get("host_permissions", [])) != {"https://api.ipify.org/*"}:
    fail("extension must request only the IP-check API host permission")
if manifest.get("optional_host_permissions", []):
    fail("extension must not request optional access to arbitrary hosts")
execute_action = manifest.get("commands", {}).get("_execute_action", {})
if execute_action.get("suggested_key", {}).get("default") != "Alt+Shift+V" or \
        execute_action.get("suggested_key", {}).get("mac") != "Alt+Shift+V":
    fail("extension must bind the popup to Alt+Shift+V on desktop platforms")

extension_sources = sorted(
    path for path in (ROOT / "extension").rglob("*")
    if path.suffix in {".js", ".jsx", ".html"}
)
direct_fetches = []
for path in extension_sources:
    source = path.read_text()
    if "XMLHttpRequest" in source:
        fail(f"extension must not use XMLHttpRequest: {path.name}")
    for match in re.finditer(r"\bfetch\s*\(", source):
        direct_fetches.append((path.name, source[match.start():match.start() + 100]))
if len(direct_fetches) != 1 or \
        direct_fetches[0][0] != "popup.js" or \
        'fetch("https://api.ipify.org?format=json"' not in direct_fetches[0][1]:
    fail("the only direct extension fetch must be the IP check to api.ipify.org")
background_source = (ROOT / "extension/background.js").read_text()
subscription_source = (ROOT / "extension/subscription.js").read_text()
helper_source = (ROOT / "helper/main.go").read_text()
if 'const fetchViaHelper = (url) => callHelper("fetchSub", { url }, 20000);' not in background_source or \
        "res = await fetchRaw(url)" not in subscription_source or \
        'case "fetchSub":' not in helper_source or "client.Get(subURL)" not in helper_source:
    fail("subscription downloads must remain delegated from the service worker to native helper")
if 'const HOST_NAME = "com.kitsuray.helper"' not in background_source or \
        'const LEGACY_HOST_NAME = "com.vless.eevee.helper"' not in background_source or \
        "sendPendingRequest(id, request, LEGACY_HOST_NAME)" not in background_source:
    fail("extension must fall back to the legacy Native Messaging host during upgrade")

popup_html = (ROOT / "extension/popup.html").read_text()
popup_js = (ROOT / "extension/popup.js").read_text()
popup_entry = (ROOT / "extension/popup-entry.jsx").read_text()
panel_source = (ROOT / "extension/panel-content.js").read_text()
background_source = (ROOT / "extension/background.js").read_text()
if 'src="popup-entry.jsx"' not in popup_html or 'from "glisse"' not in popup_entry:
    fail("popup must load its local React and Glisse entry")
if 'chrome.action.onClicked.addListener' not in background_source or \
        'files: ["panel-content.js"]' not in background_source:
    fail("the toolbar action must inject the in-page panel")
if 'id="panelMinimizeBtn"' not in popup_html or 'id="panelCloseBtn"' not in popup_html or \
        "kitsuray-inline-panel" not in panel_source or "backdrop-filter: blur" not in panel_source:
    fail("the embedded panel must support minimize, close and native page blur")
if '"panel-content.js"' not in (ROOT / "scripts/build-extension.mjs").read_text():
    fail("the panel content script must be included in the built extension")
if "data-glisse-backdrop" not in popup_html or "createElement(Glass" not in popup_entry:
    fail("popup glass surface must use the marked hero backdrop")
if "shortcut-hint" not in popup_html or "Alt+Shift+V" not in popup_html:
    fail("popup must show the shortcut hint left of the settings button")
if 'href="https://www.donationalerts.com/r/evangelion31"' not in popup_html or 'class="donation-link"' not in popup_html:
    fail("popup must include a designed Donation Alerts link")
if 'id="addBtn" data-icon="enter"' not in popup_html or 'enter:' not in (ROOT / "extension/popup.js").read_text():
    fail("the subscription add button must use the Enter icon")
if 'id="pasteAddBtn" data-icon="clipboard"' not in popup_html:
    fail("popup must provide a clipboard add button")
if 'id="pingAllBtn" class="icon-btn" data-icon="bolt"' not in popup_html or \
        'id="speedAllBtn" class="icon-btn" data-icon="speed"' not in popup_html:
    fail("all-server ping and speed actions must use icon buttons")
if "function renderScanButton" not in popup_js or "button.textContent = \"Стоп\"" not in popup_js:
    fail("scan icon buttons must show progress counts and a stop state")
if "function configureGroupScanButton" not in popup_js or "completed}/${refs.length" not in popup_js:
    fail("subscription scan buttons must show per-subscription progress counts")
if '"clipboardRead"' not in (ROOT / "extension/manifest.json").read_text():
    fail("extension manifest must allow clipboard reads")
popup_css = (ROOT / "extension/popup.css").read_text()
if ".hero-status.on" not in popup_css or "var(--status-success)" not in popup_css:
    fail("non-macOS connected status must retain the plain theme status style")
macos_theme = (ROOT / "extension/themes/macos.css").read_text()
if "[data-theme=\"macos\"] .hero-status.on" not in macos_theme or "background: var(--accent)" not in macos_theme:
    fail("macOS connected status must use a green badge")
if "--accent: #008057" not in macos_theme or "--power-active: #008057" not in macos_theme:
    fail("macOS theme accents must use the green accent")
if '[data-theme="macos"] .power {' not in macos_theme or "border: 1px solid var(--border-strong)" not in macos_theme:
    fail("macOS power button must have a visible border")
if "[data-theme=\"macos\"] .hero-status.off" not in macos_theme or "background: #ef4444" not in macos_theme:
    fail("macOS disconnected status must use a red badge")
if "[data-theme=\"macos\"] .hero-status.busy" not in macos_theme or "background: #eab308" not in macos_theme:
    fail("macOS busy status must use a yellow badge")
neon_theme = (ROOT / "extension/themes/gamer-neon.css").read_text()
if '[data-theme="gamer-neon"] .power,' in neon_theme:
    fail("neon power button must not use clip-path because it cuts off its glow")
mono_theme = (ROOT / "extension/themes/mono.css").read_text()
if '[data-theme="mono"][data-theme-mode="light"] .power.on:hover:not(:disabled)' not in mono_theme:
    fail("mono light power hover must use dark gray")
anime_theme = (ROOT / "extension/themes/anime.css").read_text()
if "left: 145px" not in anime_theme or '[data-theme="anime"] .hero::before' not in anime_theme:
    fail("Pastel stars must stay left in the header and decorate the connection panel")
if "--status-success: #c54a8b" not in anime_theme or "rgba(197, 74, 139, 0.72)" not in anime_theme:
    fail("Pastel connected status and header dots must use pink")
if '[data-theme="anime"] .server .ping.good' not in anime_theme or "color: #246c45" not in anime_theme:
    fail("Pastel ping and speed success values must use green")
new_themes = (ROOT / "extension/themes/registry.js").read_text()
for theme_name in ("midnight", "aurora", "sunset"):
    if f'{theme_name}: {{' not in new_themes:
        fail(f"missing {theme_name} theme registration")
for theme_file in ("midnight.css", "aurora.css", "sunset.css"):
    if not (ROOT / "extension/themes" / theme_file).is_file():
        fail(f"missing theme stylesheet {theme_file}")
midnight_theme = (ROOT / "extension/themes/midnight.css").read_text()
aurora_theme = (ROOT / "extension/themes/aurora.css").read_text()
sunset_theme = (ROOT / "extension/themes/sunset.css").read_text()
if "midnight-drift" not in midnight_theme or "radial-gradient" not in midnight_theme:
    fail("Midnight theme must include star particles")
if "aurora-stream" not in aurora_theme or "aurora-breathe" not in aurora_theme:
    fail("Aurora theme must include animated aurora particles")
if "sunset-glow" not in sunset_theme or "repeating-radial-gradient" not in sunset_theme:
    fail("Sunset theme must include sunset particles")
if 'class="hero-name skeleton"' not in popup_html or 'class="hint skeleton"' not in popup_html:
    fail("popup must include loading skeleton markup")
if "appLoading" not in popup_js or "@keyframes skeleton-shimmer" not in popup_css:
    fail("popup must control and animate loading skeletons")
if "function buildScanProgress" not in popup_js or ".scan-progress-track" not in popup_css:
    fail("popup must show subscription scan progress bars")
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
check_origin_references(ROOT / "helper/install/install-linux.sh", ["$EXT_ID", "$LEGACY_EXT_ID"])
check_origin_references(ROOT / "helper/install/install-macos.sh", ["$EXT_ID", "$LEGACY_EXT_ID"])
check_origin_references(ROOT / "helper/install/install-windows.ps1", ["$ExtensionId", "$LegacyExtensionId"])
check_origin_references(ROOT / "helper/install/KitsuRay.iss", ["{#CurrentExtensionId}", "{#LegacyExtensionId}"])
check_origin_references(scripts[0], ["$EXTENSION_ID", "$LEGACY_EXTENSION_ID"])
check_origin_references(scripts[1], [
    "__CURRENT_EXTENSION_ID__", "__LEGACY_EXTENSION_ID__",
    "__CURRENT_EXTENSION_ID__", "__LEGACY_EXTENSION_ID__",
    "$EXTENSION_ID", "$LEGACY_EXTENSION_ID",
    "$EXTENSION_ID", "$LEGACY_EXTENSION_ID",
])
check_origin_references(scripts[2], ["$ExtensionId", "$LegacyExtensionId"])
check_origin_references(ROOT / "helper/packaging/linux/postinst", [
    "@CURRENT_EXTENSION_ID@", "@LEGACY_EXTENSION_ID@",
])
if HOST_NAME not in linux_text:
    fail("Linux package is missing stable native messaging identifiers")
if "allowed_origins" not in linux_text or "$EXTENSION_ID/" not in linux_text or "$LEGACY_EXTENSION_ID/" not in linux_text:
    fail("Linux package must allow only current and migration extension origins")
if "/opt/kitsuray/helper" not in linux_text:
    fail("Linux package has wrong helper path")
if 'cd "$REPO_ROOT/helper"\n  # Use libc/NSS DNS resolution' not in linux_text or \
        'CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" go build' not in linux_text:
    fail("Linux helper must use the system DNS resolver")
if 'CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" go build' not in linux_text or \
        "Depends: libgtk-4-1" not in linux_text:
    fail("Linux tray and updater must build against GTK4 and declare its runtime")
if 'OUTPUT="$OUTPUT_DIR/kitsuray.v${VERSION}.linux.${ARCH}.deb"' not in linux_text:
    fail("Linux package output must include its version and architecture")
if 'OUTPUT_DIR="${2:-$REPO_ROOT/dist}"' not in linux_text:
    fail("Linux package must support an isolated output directory")
if ".crx" in linux_text.lower():
    fail("Linux package must not build or bundle a CRX")
if 'mkdir -p "$PORTABLE_DIR/extension"' not in linux_text or \
        'cp -a "$EXTENSION_PACKAGE/." "$PORTABLE_DIR/extension/"' not in linux_text:
    fail("Linux portable archive must include the built extension package")
if "trayapp" not in linux_text or "kitsuray-tray.desktop" not in linux_text:
    fail("Linux package is missing the tray app")
if "/usr/share/applications/kitsuray.desktop" not in linux_text:
    fail("Linux package is missing the application launcher")
if "Exec=/opt/kitsuray/tray -data-dir /var/lib/kitsuray" not in linux_text:
    fail("Linux application launcher is not configured to start the tray")
if "Depends: libgtk-4-1, libayatana-appindicator3-1" not in linux_text:
    fail("Linux package is missing the GTK4 and tray runtime dependencies")

postinst = (ROOT / "helper/packaging/linux/postinst").read_text()
prerm = (ROOT / "helper/packaging/linux/prerm").read_text()
if "kitsuray-worker.service" not in postinst:
    fail("Linux post-install does not start Worker")
if "systemctl restart kitsuray-worker.service" not in postinst:
    fail("Linux post-install does not restart an already running Worker")
if "restart_current_tray" not in postinst or "/opt/kitsuray/tray([[:space:]]|$)" not in postinst:
    fail("Linux package does not restart an already running tray after an upgrade")
if "mv /var/lib/vless-eevee /var/lib/kitsuray" not in postinst:
    fail("Linux package must migrate existing worker data")
for stale_path in (
    "vless-eevee-worker.service",
    "/etc/xdg/autostart/vless-eevee-tray.desktop",
    "/usr/share/applications/vless-eevee.desktop",
    "rm -rf /opt/vless-eevee",
    "stop_legacy_processes",
):
    if stale_path not in postinst:
        fail(f"Linux package must remove legacy installation item: {stale_path}")
if "external_crx" in postinst:
    fail("Linux post-install must not create CRX extension policies")
if "remove_legacy_extension_policy" not in postinst or "/var/lib/kitsuray/vless-eevee.crx" not in postinst:
    fail("Linux post-install must remove policies and files from older CRX installs")
if "@CURRENT_EXTENSION_ID@" not in postinst or "@LEGACY_EXTENSION_ID@" not in postinst:
    fail("Linux post-install extension policy cleanup must use canonical ID substitutions")
if 'chrome-extension://@CURRENT_EXTENSION_ID@/' not in postinst or \
        'chrome-extension://@LEGACY_EXTENSION_ID@/' not in postinst:
    fail("Linux Brave Native Messaging manifest is missing an allowed extension origin")
if "disable --now kitsuray-worker.service" not in prerm:
    fail("Linux removal does not stop Worker")
if "@CURRENT_EXTENSION_ID@" not in prerm or "@LEGACY_EXTENSION_ID@" not in prerm:
    fail("Linux removal must clean extension policy files using canonical IDs")

wix = ROOT / "helper/packaging/windows/KitsuRay.wxs"
try:
    wix_root = ET.parse(wix).getroot()
except Exception as exc:
    fail(f"WiX XML is invalid: {exc}")
wix_text = wix.read_text()
for required in ("tray.exe", "sing-box.exe", "mihomo.exe", "StartWorker", "StopWorker", "StartMenuShortcut", HOST_NAME):
    if required not in wix_text:
        fail(f"WiX package is missing {required}")
if 'ComponentRef Id="LegacyNativeMessagingRegistration"' not in wix_text:
    fail("WiX package is missing the legacy Native Messaging registration component")
removed_registry_values = {
    (element.attrib.get("Root"), element.attrib.get("Name"))
    for element in wix_root.iter()
    if element.tag.rsplit("}", 1)[-1] == "RemoveRegistryValue"
}
for legacy_startup_value in ("vless-eevee-worker", "vless-eevee-tray"):
    for root in ("HKCU", "HKLM"):
        if (root, legacy_startup_value) not in removed_registry_values:
            fail(f"Windows MSI must remove the legacy {legacy_startup_value} startup entry from {root}")
if "CleanupLegacyProcesses" not in wix_text or 'ExeCommand="-cleanup-legacy"' not in wix_text:
    fail("Windows MSI must stop old tray/helper processes during upgrade")
if ".crx" in wix_text.lower():
    fail("Windows package must not bundle a CRX")
if '<Icon Id="KitsuRayIcon"' not in wix_text or 'Icon="KitsuRayIcon"' not in wix_text:
    fail("Windows package must assign the application icon to its shortcut")
if "LocalAppDataFolder" not in wix_text or "%LOCALAPPDATA%\\kitsuray" not in wix_text:
    fail("Windows worker must keep writable configuration outside the install directory")

mac_text = scripts[1].read_text()
if "bundle-macos-gtk.sh" not in mac_text or 'CGO_ENABLED=1 GOOS=darwin GOARCH="$GOARCH"' not in mac_text:
    fail("macOS package does not build and bundle the GTK4 runtime")
if "LaunchDaemons/com.kitsuray.worker.plist" not in mac_text:
    fail("macOS package is missing LaunchDaemon")
if "NativeMessagingHosts" not in mac_text:
    fail("macOS package is missing Native Messaging registration")
if ".crx" in mac_text.lower():
    fail("macOS package must not build or bundle a CRX")
if "iconutil -c icns" not in mac_text or "CFBundleIconFile" not in mac_text:
    fail("macOS app bundle must include its ICNS application icon")
if "trayapp" not in mac_text or "LaunchAgents" not in mac_text or "com.kitsuray.tray.plist" not in mac_text:
    fail("macOS package is missing the tray app")
if 'OUTPUT="$OUTPUT_DIR/v${VERSION}.macos.${PACKAGE_ARCH}.pkg"' in mac_text:
    fail("macOS package output path is malformed")
if 'OUTPUT="$OUTPUT_DIR/kitsuray.v${VERSION}.macos.${PACKAGE_ARCH}.pkg"' not in mac_text:
    fail("macOS package output must include its version and architecture")
if 'mkdir -p "$PORTABLE_DIR/extension"' not in mac_text or \
        'cp -a "$EXTENSION_PACKAGE/." "$PORTABLE_DIR/extension/"' not in mac_text:
    fail("macOS portable archive must include the built extension package")
if 'chrome-extension://$EXTENSION_ID/' not in mac_text or \
        'chrome-extension://$LEGACY_EXTENSION_ID/' not in mac_text or \
        '__CURRENT_EXTENSION_ID__' not in mac_text or '__LEGACY_EXTENSION_ID__' not in mac_text:
    fail("macOS package must allow both canonical extension origins")

windows_text = scripts[2].read_text()
if '$env:CGO_ENABLED = "1"' not in windows_text or \
        "mingw-w64-x86_64-gtk4" not in (ROOT / ".github/workflows/build-installers.yml").read_text():
    fail("Windows GTK4 build dependencies are missing")
if "objdump.exe" not in windows_text or 'Files Include="$(var.PayloadDir)\\*.dll"' not in \
        (ROOT / "helper/packaging/windows/KitsuRay.wxs").read_text():
    fail("Windows installer does not bundle the GTK4 runtime")
if '$OutputPath = Join-Path $OutputDir "kitsuray.v$Version.windows.x64.msi"' not in windows_text:
    fail("Windows package output must include its version and architecture")
if '$PortableExtensionDir = Join-Path $PortableDir "extension"' not in windows_text or \
        'Join-Path $ExtensionPackage "*"' not in windows_text:
    fail("Windows portable archive must include the built extension package")
if ".crx" in windows_text.lower():
    fail("Windows package must not build or bundle a CRX")
if 'chrome-extension://$ExtensionId/' not in windows_text or \
        'chrome-extension://$LegacyExtensionId/' not in windows_text:
    fail("Windows package must allow both canonical extension origins")
windows_manual = (ROOT / "helper/install/install-windows.ps1").read_text()
if "-cleanup-legacy" not in windows_manual or '"vless-eevee-tray"' not in windows_manual:
    fail("Windows manual installer must stop old processes and remove old tray startup")
inno = (ROOT / "helper/install/KitsuRay.iss").read_text()
if f'#define AppVersion "{manifest["version"]}"' not in inno:
    fail("Inno Setup version must match the browser extension manifest")
if "-cleanup-legacy" not in inno or "vless-eevee-updater.exe" not in inno or \
        "'vless-eevee-worker'" not in inno:
    fail("Inno Setup installer must stop old processes and remove legacy executables")
legacy_cleanup = (ROOT / "helper/legacy_cleanup_windows.go").read_text()
if "TerminateProcess" not in legacy_cleanup or "isLegacyExecutablePath" not in legacy_cleanup:
    fail("Windows legacy cleanup must terminate only verified legacy process paths")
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
if 'for binary in helper kitsuray-updater xray sing-box mihomo' not in mac_manual_text:
    fail("macOS manual install must sign all installed proxy binaries")
if 'chrome-extension://$EXT_ID/' not in mac_manual_text or \
        'chrome-extension://$LEGACY_EXT_ID/' not in mac_manual_text:
    fail("macOS manual install must allow both extension origins")
for mac_installer in (mac_text, mac_manual_text):
    if r"vless-eevee\.app/Contents/MacOS/tray" not in mac_installer or \
            "pkill -f" not in mac_installer:
        fail("macOS installers must stop the old tray and helper processes")
if "rm -rf /Applications/vless-eevee.app" not in mac_text:
    fail("macOS package must remove the old application bundle")
linux_manual_text = (ROOT / "helper/install/install-linux.sh").read_text()
if 'chrome-extension://$EXT_ID/' not in linux_manual_text or \
        'chrome-extension://$LEGACY_EXT_ID/' not in linux_manual_text:
    fail("Linux manual install must allow both extension origins")
if "pkill -f" not in linux_manual_text or "vless-eevee-updater" not in linux_manual_text:
    fail("Linux manual install must stop old processes and remove old binaries")
windows_manual_text = (ROOT / "helper/install/install-windows.ps1").read_text()
if 'chrome-extension://$ExtensionId/' not in windows_manual_text or \
        'chrome-extension://$LegacyExtensionId/' not in windows_manual_text:
    fail("Windows manual install must allow both extension origins")
inno_text = (ROOT / "helper/install/KitsuRay.iss").read_text()
if '#include "extension-ids.issinc"' not in inno_text or \
        'chrome-extension://{#CurrentExtensionId}/' not in inno_text or \
        'chrome-extension://{#LegacyExtensionId}/' not in inno_text:
    fail("Inno Setup must use the canonical IDs for both allowed origins")
for path in (
    ROOT / "helper/install/install-linux.sh",
    ROOT / "helper/install/install-macos.sh",
    ROOT / "helper/install/install-windows.ps1",
    ROOT / "helper/install/KitsuRay.iss",
    *scripts,
    ROOT / "helper/packaging/linux/postinst",
    ROOT / "helper/packaging/linux/prerm",
):
    if path != ID_SOURCE and LEGACY_EXTENSION_ID in path.read_text():
        fail(f"legacy extension ID must only be defined in {ID_SOURCE.relative_to(ROOT)}: {path.relative_to(ROOT)}")
if "remove after migration is complete" not in ID_TEXT:
    fail("legacy extension ID must be marked for removal after migration")

updater_module = ROOT / "helper/updater/go.mod"
if not updater_module.is_file():
    fail("standalone updater Go module is missing")
for path in (
    ROOT / "helper/install/install-linux.sh",
    ROOT / "helper/install/install-macos.sh",
    ROOT / "helper/install/install-windows.ps1",
    ROOT / "helper/install/KitsuRay.iss",
    *scripts,
):
    if "kitsuray-updater" not in path.read_text():
        fail(f"{path.name} does not install the updater")
if "components.json" not in windows_text or "kitsuray-updater.exe" not in wix_text:
    fail("Windows MSI must install updater metadata and binary")
if "components.json" not in linux_text or "kitsuray-updater" not in linux_text:
    fail("Linux package must install updater metadata and binary")
if "components.json" not in mac_text or "kitsuray-updater" not in mac_text:
    fail("macOS package must install updater metadata and binary")

workflow = (ROOT / ".github/workflows/build-installers.yml").read_text()
if ".crx" in workflow.lower() or "KitsuRay-updates.xml" in workflow:
    fail("release workflow must not build or publish CRX assets")
for expected in (
    'target="dist/kitsuray.${TAG}.linux.${architecture}.deb"',
    'target="dist/kitsuray.${TAG}.windows.x64.msi"',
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
store_url = "https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff"
if store_url not in readme or store_url not in (ROOT / "PRIVACY.md").read_text():
    fail("README and privacy policy must link to the Chrome Web Store listing")
if "Расширение скачивается отдельно из ZIP" in readme or \
        "На всех платформах расширение загружается вручную из ZIP" in readme:
    fail("README must not describe manual ZIP installation as the normal extension installation")
tray_main = ROOT / "helper/trayapp/main.go"
tray_dir = ROOT / "helper/trayapp"
about_icon = tray_dir / "assets/about.png"
tray_icon = tray_dir / "icon.png"
windows_icon = tray_dir / "icon.ico"
if not about_icon.is_file() or "go:embed assets/about.png" not in tray_main.read_text():
    fail("tray app is missing its embedded About window icon")
if not tray_icon.is_file():
    fail("tray app is missing its embedded PNG icon")
if tray_icon.read_bytes() != (ROOT / "extension/icons/icon128.png").read_bytes():
    fail("tray app icon must match the KitsuRay extension brand icon")
linux_tray_icon = tray_dir / "icon_linux.png"
linux_tray_source = (tray_dir / "tray_icon_linux.go").read_text()
if not linux_tray_icon.is_file() or "//go:embed icon_linux.png" not in linux_tray_source:
    fail("Linux tray is missing its alpha-safe embedded icon")
if "systray.SetIcon(linuxIcon)" not in linux_tray_source:
    fail("Linux tray does not use its alpha-safe icon")
if 'systray.SetIconName("/usr/share/pixmaps/kitsuray.png")' not in linux_tray_source:
    fail("Linux tray does not publish an icon path for Cinnamon's status applet")
linux_systray_source = (tray_dir / "vendor/github.com/energye/systray/systray_unix.go").read_text()
if "func SetIconName(iconName string)" not in linux_systray_source or \
        '"IconName": {' not in linux_systray_source or \
        "Value:    t.iconName" not in linux_systray_source:
    fail("Linux StatusNotifier item does not expose its configured icon name")
if "statusNotifierItemRegistered(conn)" not in linux_systray_source:
    fail("Linux tray does not re-register its icon when the panel watcher drops it")
linux_deb_builder = (ROOT / "helper/packaging/build-linux-deb.sh").read_text()
if 'extension/icons/icon128.png" "$PACKAGE_ROOT/usr/share/pixmaps/kitsuray.png"' not in linux_deb_builder:
    fail("Linux package does not install the tray icon at the path advertised to Cinnamon")
if not windows_icon.is_file() or windows_icon.read_bytes()[2:4] != b"\x01\x00":
    fail("tray app is missing a valid Windows ICO icon")
tray_text = tray_main.read_text()
if "systray.AddMenuItem(" in tray_text:
    fail("tray app still uses a native menu instead of opening the dashboard")
if "SetOnClick(" not in tray_text or "requestOpenDashboard(dashboardURL)" not in tray_text:
    fail("tray icon does not open the dashboard directly on click")
dashboard_text = (tray_dir / "dashboard_gtk.go").read_text()
for dashboard_action in ("Update manager", "About", "Logs", "Exit all services"):
    if dashboard_action not in dashboard_text:
        fail(f"tray dashboard is missing {dashboard_action}")
dashboard_position_text = (tray_dir / "dashboard_position.go").read_text()
if "const dashboardContentWidth = 357" not in dashboard_position_text or \
        "const dashboardContentHeight = 603" not in dashboard_position_text or \
        "SetDefaultSize(dashboardContentWidth, dashboardContentHeight)" not in dashboard_text:
    fail("tray dashboard does not define its reference-matched GTK window size")
if any((tray_dir / name).exists() for name in ("dashboard.html", "dashboard.css", "dashboard.js")):
    fail("tray dashboard still ships browser UI assets")
if "github.com/diamondburned/gotk4/pkg" not in (tray_dir / "go.mod").read_text():
    fail("tray dashboard is missing its GTK4 binding")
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
updater_ui_source = (ROOT / "helper/updater/ui_gtk.go").read_text()
if "gtk.NewApplication(" not in updater_ui_source or "gtk.NewApplicationWindow(" not in updater_ui_source:
    fail("updater UI is not implemented with native GTK4 widgets")
if store_url not in updater_ui_source:
    fail("updater UI is missing its Chrome Web Store link")
if "github.com/diamondburned/gotk4/pkg" not in (ROOT / "helper/updater/go.mod").read_text():
    fail("updater is missing its GTK4 binding")
if (ROOT / "helper/updater/ui/index.html").exists() or (ROOT / "helper/updater/ui_page.go").exists():
    fail("updater still ships browser UI assets")
updater_ui_source = (ROOT / "helper/updater/ui.go").read_text()
for endpoint in ("/api/status", "/api/check", "/api/apply", "/api/events", "/api/heartbeat", "/api/focus"):
    if endpoint not in updater_ui_source:
        fail(f"updater UI API is missing {endpoint}")
if "/api/settings" in updater_ui_source or "/api/pick-folder" in updater_ui_source:
    fail("updater UI still exposes removed extension settings endpoints")
updater_ui_source = (ROOT / "helper/updater/ui.go").read_text()
if 'flags.String("extension-dir"' not in updater_ui_source or "is ignored" not in updater_ui_source:
    fail("updater UI must warn that the deprecated --extension-dir flag is ignored")
if 'components["extension"] = extension_version' not in workflow or \
        'extension_version = json.loads(Path("dist/extension/manifest.json").read_text())["version"]' not in workflow:
    fail("release manifest must include the extension version from the built package")
if "kitsuray.extension.zip" not in workflow:
    fail("CI must continue producing the Chrome Web Store upload ZIP")
if not manifest.get("key") or 'manifest.pop("key"' in workflow or "manifest.pop('key'" in workflow:
    fail("release extension ZIP must preserve the stable extension key")
test_release_script = ROOT / "helper/updater/scripts/make-test-release.sh"
if not test_release_script.is_file():
    fail("updater test-release script is missing")
with tempfile.TemporaryDirectory(prefix="vless-test-release-") as temp_dir:
    temp = pathlib.Path(temp_dir)
    portable = temp / "kitsuray.linux.amd64.portable.tar.gz"
    payloads = {
        "helper": b"helper",
        "components.json": json.dumps({
            "helper": "1.0.0",
            "extension": "obsolete",
            "cores": {"xray": "1.0.0", "sing-box": "1.0.0", "mihomo": "1.0.0"},
            "geo": {"geoip": "1.0.0", "geosite": "1.0.0"},
        }).encode(),
        "extension/manifest.json": json.dumps({
            "manifest_version": 3,
            "version": "1.0.0",
        }).encode(),
    }
    with tarfile.open(portable, "w:gz") as archive:
        for name, data in payloads.items():
            member = tarfile.TarInfo(name)
            member.size = len(data)
            archive.addfile(member, io.BytesIO(data))
    original_hash = hashlib.sha256(portable.read_bytes()).hexdigest()
    output = temp / "release"
    subprocess.run(
        ["bash", str(test_release_script), str(portable), "9.9.9", str(output)],
        check=True, capture_output=True, text=True,
    )
    release_manifest = json.loads((output / "manifest.json").read_text())
    release_components = release_manifest["components"]
    if release_components.get("helper") != "9.9.9" or release_components.get("extension") != "9.9.9":
        fail("test release manifest must include helper and extension versions")
    with tarfile.open(output / portable.name, "r:gz") as archive:
        packed_components = json.load(archive.extractfile("components.json"))
        packed_extension_manifest = json.load(archive.extractfile("extension/manifest.json"))
    if "extension" in packed_components:
        fail("test portable archive metadata must omit the extension")
    if packed_extension_manifest["version"] != "9.9.9":
        fail("test portable extension manifest must match the test release version")
    checksum_line = (output / "checksums.txt").read_text().splitlines()[1]
    checksum, name = checksum_line.split(maxsplit=1)
    if name != portable.name or checksum != hashlib.sha256((output / name).read_bytes()).hexdigest():
        fail("test release checksums do not match the generated portable archive")
    if hashlib.sha256(portable.read_bytes()).hexdigest() != original_hash:
        fail("test release generation must not modify its source archive")
    corrupt_output = temp / "corrupt-release"
    subprocess.run(
        ["bash", str(test_release_script), "--corrupt-hash", str(portable), "9.9.9", str(corrupt_output)],
        check=True, capture_output=True, text=True,
    )
    corrupt_line = (corrupt_output / "checksums.txt").read_text().splitlines()[1]
    corrupt_checksum, corrupt_name = corrupt_line.split(maxsplit=1)
    if corrupt_name != portable.name or \
            corrupt_checksum == hashlib.sha256((corrupt_output / corrupt_name).read_bytes()).hexdigest():
        fail("--corrupt-hash must deliberately generate an invalid portable checksum")
if "update manager" not in readme.lower() or "exit" not in readme.lower():
    fail("README must document the tray menu and update manager")
if "kitsuray-updater ui --dir" not in readme:
    fail("README must document the updater UI debug command")

print("Packaging integration checks passed")
