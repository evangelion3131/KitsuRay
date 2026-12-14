#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
ARCH="${1:-}"
HOST_NAME="com.kitsuray.helper"
LEGACY_HOST_NAME="com.vless.eevee.helper"
VERSION="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$REPO_ROOT/extension/manifest.json")"
EXTENSION_PACKAGE="$REPO_ROOT/dist/extension"
if [ ! -f "$EXTENSION_PACKAGE/manifest.json" ]; then
  echo "Build the extension package first: npm ci && npm run build:extension" >&2
  exit 1
fi
BUILT_EXTENSION_VERSION="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$EXTENSION_PACKAGE/manifest.json")"
if [ "$BUILT_EXTENSION_VERSION" != "$VERSION" ]; then
  echo "Built extension version $BUILT_EXTENSION_VERSION does not match source version $VERSION; rebuild it." >&2
  exit 1
fi
ID_DEFINITIONS="$REPO_ROOT/helper/extension-ids.issinc"
EXTENSION_ID="$(sed -n 's/^#define CurrentExtensionId "\([^"]*\)"/\1/p' "$ID_DEFINITIONS")"
LEGACY_EXTENSION_ID="$(sed -n 's/^#define LegacyExtensionId "\([^"]*\)"/\1/p' "$ID_DEFINITIONS")"
if [ -z "$EXTENSION_ID" ] || [ -z "$LEGACY_EXTENSION_ID" ]; then
  echo "Could not read extension IDs from $ID_DEFINITIONS" >&2
  exit 1
fi

case "$ARCH" in
  amd64)
    GOARCH="amd64"
    CLANG_ARCH="x86_64"
    XRAY_ARCHIVE="Xray-macos-64.zip"
    PACKAGE_ARCH="x64"
    PORTABLE_ARCH="x64"
    ;;
  arm64)
    GOARCH="arm64"
    CLANG_ARCH="arm64"
    XRAY_ARCHIVE="Xray-macos-arm64-v8a.zip"
    PACKAGE_ARCH="arm64"
    PORTABLE_ARCH="arm64"
    ;;
  *)
    echo "Usage: $0 <amd64|arm64>" >&2
    exit 2
    ;;
esac

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
PAYLOAD="$TMP_DIR/payload"
APP_DIR="$PAYLOAD/Library/Application Support/kitsuray"
HOST_DIR="$PAYLOAD/Library/Google/Chrome/NativeMessagingHosts"
TRAY_APP="$PAYLOAD/Applications/KitsuRay.app"
LAUNCH_AGENT_DIR="$PAYLOAD/Library/LaunchAgents"
mkdir -p "$APP_DIR" "$HOST_DIR" "$TRAY_APP/Contents/MacOS" "$LAUNCH_AGENT_DIR"
mkdir -p "$TMP_DIR/scripts"

cat > "$TMP_DIR/scripts/postinstall" << 'EOF'
#!/bin/sh
set -eu
APP_DIR="/Library/Application Support/kitsuray"
LEGACY_DATA_DIR="/Library/Application Support/vless-eevee"

launchctl bootout system/com.vless.eevee.worker >/dev/null 2>&1 || true
GUI_UID="$(/usr/bin/stat -f '%u' /dev/console)"
if [ "$GUI_UID" -gt 0 ]; then
  launchctl bootout "gui/$GUI_UID" /Library/LaunchAgents/com.vless.eevee.tray.plist >/dev/null 2>&1 || true
fi
pkill -f '(^|/)vless-eevee/(helper|tray|vless-eevee-updater|xray|sing-box|mihomo)([[:space:]]|$)|(^|/)vless-eevee\.app/Contents/MacOS/tray([[:space:]]|$)' >/dev/null 2>&1 || true
install -d -m 755 "$APP_DIR"
if [ -d "$LEGACY_DATA_DIR" ]; then
  cp -Rn "$LEGACY_DATA_DIR/." "$APP_DIR/"
fi
rm -f \
  "$LEGACY_DATA_DIR/helper" \
  "$LEGACY_DATA_DIR/tray" \
  "$LEGACY_DATA_DIR/vless-eevee-updater" \
  "$LEGACY_DATA_DIR/kitsuray-updater" \
  "$LEGACY_DATA_DIR/xray" \
  "$LEGACY_DATA_DIR/sing-box" \
  "$LEGACY_DATA_DIR/mihomo" \
  "$APP_DIR/com.vless.eevee.helper.json.template" \
  "$APP_DIR/com.kitsuray.helper.json.template"
rmdir "$LEGACY_DATA_DIR" 2>/dev/null || true
rm -rf /Applications/vless-eevee.app
install -d -m 755 /Library/Google/Chrome/NativeMessagingHosts \
  "/Library/Application Support/Chromium/NativeMessagingHosts" \
  "/Library/BraveSoftware/Brave-Browser/NativeMessagingHosts"

cat > "$APP_DIR/com.kitsuray.helper.json.template" <<'MANIFEST'
{
  "name": "com.kitsuray.helper",
  "description": "KitsuRay helper",
  "path": "/Library/Application Support/kitsuray/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://__CURRENT_EXTENSION_ID__/", "chrome-extension://__LEGACY_EXTENSION_ID__/"]
}
MANIFEST
cat > "$APP_DIR/com.vless.eevee.helper.json.template" <<'MANIFEST'
{
  "name": "com.vless.eevee.helper",
  "description": "KitsuRay helper (legacy host name)",
  "path": "/Library/Application Support/kitsuray/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://__CURRENT_EXTENSION_ID__/", "chrome-extension://__LEGACY_EXTENSION_ID__/"]
}
MANIFEST
if [ -d "/Applications/Google Chrome.app" ]; then
  cp "$APP_DIR/com.kitsuray.helper.json.template" \
    "/Library/Google/Chrome/NativeMessagingHosts/com.kitsuray.helper.json"
  cp "$APP_DIR/com.vless.eevee.helper.json.template" \
    "/Library/Google/Chrome/NativeMessagingHosts/com.vless.eevee.helper.json"
fi
if [ -d "/Applications/Chromium.app" ]; then
  cp "$APP_DIR/com.kitsuray.helper.json.template" \
    "/Library/Application Support/Chromium/NativeMessagingHosts/com.kitsuray.helper.json"
  cp "$APP_DIR/com.vless.eevee.helper.json.template" \
    "/Library/Application Support/Chromium/NativeMessagingHosts/com.vless.eevee.helper.json"
fi
if [ -d "/Applications/Brave Browser.app" ]; then
  cp "$APP_DIR/com.kitsuray.helper.json.template" \
    "/Library/BraveSoftware/Brave-Browser/NativeMessagingHosts/com.kitsuray.helper.json"
  cp "$APP_DIR/com.vless.eevee.helper.json.template" \
    "/Library/BraveSoftware/Brave-Browser/NativeMessagingHosts/com.vless.eevee.helper.json"
fi

rm -f /Library/LaunchDaemons/com.vless.eevee.worker.plist
rm -f /Library/LaunchAgents/com.vless.eevee.tray.plist

cat > /Library/LaunchDaemons/com.kitsuray.worker.plist <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.kitsuray.worker</string>
  <key>ProgramArguments</key>
  <array>
    <string>/Library/Application Support/kitsuray/helper</string>
    <string>-daemon</string>
    <string>-data-dir</string>
    <string>/Library/Application Support/kitsuray</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>2</integer>
</dict>
</plist>
PLIST
chmod 644 /Library/LaunchDaemons/com.kitsuray.worker.plist
launchctl bootout system/com.kitsuray.worker >/dev/null 2>&1 || true
launchctl bootstrap system /Library/LaunchDaemons/com.kitsuray.worker.plist
GUI_UID="$(/usr/bin/stat -f '%u' /dev/console)"
if [ "$GUI_UID" -gt 0 ]; then
  launchctl bootstrap "gui/$GUI_UID" /Library/LaunchAgents/com.kitsuray.tray.plist >/dev/null 2>&1 || true
fi
EOF
chmod 755 "$TMP_DIR/scripts/postinstall"
python3 - "$TMP_DIR/scripts/postinstall" "$EXTENSION_ID" "$LEGACY_EXTENSION_ID" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
text = path.read_text()
text = text.replace("__CURRENT_EXTENSION_ID__", sys.argv[2])
text = text.replace("__LEGACY_EXTENSION_ID__", sys.argv[3])
path.write_text(text)
PY

ICONSET_DIR="$TMP_DIR/kitsuray.iconset"
mkdir -p "$ICONSET_DIR" "$TRAY_APP/Contents/Resources"
ICON_SOURCE="$REPO_ROOT/helper/trayapp/assets/about.png"
sips -z 16 16 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_16x16.png" >/dev/null
sips -z 32 32 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_16x16@2x.png" >/dev/null
sips -z 32 32 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_32x32.png" >/dev/null
sips -z 64 64 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_32x32@2x.png" >/dev/null
sips -z 128 128 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_128x128.png" >/dev/null
sips -z 256 256 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_128x128@2x.png" >/dev/null
sips -z 256 256 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_256x256.png" >/dev/null
sips -z 512 512 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_256x256@2x.png" >/dev/null
sips -z 512 512 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_512x512.png" >/dev/null
sips -z 1024 1024 "$ICON_SOURCE" --out "$ICONSET_DIR/icon_512x512@2x.png" >/dev/null
iconutil -c icns -o "$TRAY_APP/Contents/Resources/KitsuRay.icns" "$ICONSET_DIR"

(
  cd "$REPO_ROOT/helper"
  GOOS=darwin GOARCH="$GOARCH" go build \
    -ldflags "-X main.appVersion=$VERSION" \
    -o "$APP_DIR/helper" .
)
(
  cd "$REPO_ROOT/helper/trayapp"
  CGO_ENABLED=1 GOOS=darwin GOARCH="$GOARCH" CC="clang -arch $CLANG_ARCH" go build \
    -ldflags "-X main.appVersion=$VERSION" \
    -o "$TRAY_APP/Contents/MacOS/tray" .
)
(
  cd "$REPO_ROOT/helper/updater"
  CGO_ENABLED=1 GOOS=darwin GOARCH="$GOARCH" CC="clang -arch $CLANG_ARCH" go build \
    -o "$APP_DIR/kitsuray-updater" .
)
bash "$SCRIPT_DIR/bundle-macos-gtk.sh" "$APP_DIR" "$TRAY_APP"
cat > "$TRAY_APP/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>tray</string>
  <key>CFBundleIdentifier</key><string>com.kitsuray.tray</string>
  <key>CFBundleName</key><string>KitsuRay</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleIconFile</key><string>KitsuRay.icns</string>
  <key>LSUIElement</key><true/>
</dict>
</plist>
PLIST
cat > "$LAUNCH_AGENT_DIR/com.kitsuray.tray.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.kitsuray.tray</string>
  <key>ProgramArguments</key>
  <array>
    <string>/Applications/KitsuRay.app/Contents/MacOS/tray</string>
    <string>-data-dir</string>
    <string>/Library/Application Support/kitsuray</string>
  </array>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
PLIST

XRAY_VERSION="$(curl --fail --silent --show-error --location \
  https://api.github.com/repos/XTLS/Xray-core/releases/latest |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["tag_name"].lstrip("v"))')"
curl --fail --location --retry 3 \
  "https://github.com/XTLS/Xray-core/releases/latest/download/$XRAY_ARCHIVE" \
  --output "$TMP_DIR/xray.zip"
unzip -j -o "$TMP_DIR/xray.zip" xray geoip.dat geosite.dat -d "$APP_DIR"
python3 "$SCRIPT_DIR/download-cores.py" darwin "$GOARCH" "$APP_DIR" \
  --helper-version "$VERSION" --xray-version "$XRAY_VERSION"
chmod 755 "$APP_DIR/helper" "$APP_DIR/kitsuray-updater" "$APP_DIR/xray" "$APP_DIR/sing-box" "$APP_DIR/mihomo"
codesign --force --sign - "$APP_DIR/helper"
codesign --force --sign - "$APP_DIR/kitsuray-updater"
find "$APP_DIR/lib" "$TRAY_APP/Contents/Frameworks" -type f -name '*.dylib' \
  -exec codesign --force --sign - {} \;
codesign --force --sign - "$APP_DIR/xray"
codesign --force --sign - "$APP_DIR/sing-box"
codesign --force --sign - "$APP_DIR/mihomo"
codesign --force --sign - "$TRAY_APP/Contents/MacOS/tray"

cat > "$HOST_DIR/$HOST_NAME.json" << EOF
{
  "name": "$HOST_NAME",
  "description": "KitsuRay helper",
  "path": "/Library/Application Support/kitsuray/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://$EXTENSION_ID/", "chrome-extension://$LEGACY_EXTENSION_ID/"]
}
EOF
cat > "$HOST_DIR/$LEGACY_HOST_NAME.json" << EOF
{
  "name": "$LEGACY_HOST_NAME",
  "description": "KitsuRay helper (legacy host name)",
  "path": "/Library/Application Support/kitsuray/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://$EXTENSION_ID/", "chrome-extension://$LEGACY_EXTENSION_ID/"]
}
EOF

OUTPUT_DIR="${2:-$REPO_ROOT/dist}"
mkdir -p "$OUTPUT_DIR"
OUTPUT="$OUTPUT_DIR/kitsuray.v${VERSION}.macos.${PACKAGE_ARCH}.pkg"
PORTABLE_DIR="$TMP_DIR/portable"
mkdir -p "$PORTABLE_DIR"
cp -a "$APP_DIR/." "$PORTABLE_DIR/"
mkdir -p "$PORTABLE_DIR/extension"
cp -a "$EXTENSION_PACKAGE/." "$PORTABLE_DIR/extension/"
cp "$APP_DIR/components.json" "$OUTPUT_DIR/components-macos-${GOARCH}.json"
tar -C "$PORTABLE_DIR" -czf "$OUTPUT_DIR/kitsuray.macos.${PORTABLE_ARCH}.portable.tar.gz" .
pkgbuild \
  --root "$PAYLOAD" \
  --scripts "$TMP_DIR/scripts" \
  --identifier "com.kitsuray.helper" \
  --version "$VERSION" \
  --install-location / \
  "$OUTPUT"
echo "Created $OUTPUT"
