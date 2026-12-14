#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
ARCH="${1:-}"
HOST_NAME="com.kitsuray.helper"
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
OUTPUT_DIR="${2:-$REPO_ROOT/dist}"

case "$ARCH" in
  amd64)
    GOARCH="amd64"
    XRAY_ARCHIVE="Xray-linux-64.zip"
    ;;
  arm64)
    GOARCH="arm64"
    XRAY_ARCHIVE="Xray-linux-arm64-v8a.zip"
    ;;
  *)
    echo "Usage: $0 <amd64|arm64>" >&2
    exit 2
    ;;
esac

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
PACKAGE_ROOT="$TMP_DIR/package"
APP_DIR="$PACKAGE_ROOT/opt/kitsuray"
mkdir -p "$APP_DIR"

(
  cd "$REPO_ROOT/helper"
  # Use libc/NSS DNS resolution so Linux follows the system resolver configuration.
  CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" go build \
    -ldflags "-X main.appVersion=$VERSION" \
    -o "$APP_DIR/helper" .
)
(
  cd "$REPO_ROOT/helper/trayapp"
  CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" go build \
    -ldflags "-X main.appVersion=$VERSION" \
    -o "$APP_DIR/tray" .
)
(
  cd "$REPO_ROOT/helper/updater"
  CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" go build \
    -o "$APP_DIR/kitsuray-updater" .
)

XRAY_VERSION="$(curl --fail --silent --show-error --location \
  https://api.github.com/repos/XTLS/Xray-core/releases/latest |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["tag_name"].lstrip("v"))')"
curl --fail --location --retry 3 \
  "https://github.com/XTLS/Xray-core/releases/latest/download/$XRAY_ARCHIVE" \
  --output "$TMP_DIR/xray.zip"
unzip -j -o "$TMP_DIR/xray.zip" xray geoip.dat geosite.dat -d "$APP_DIR"
python3 "$SCRIPT_DIR/download-cores.py" linux "$GOARCH" "$APP_DIR" \
  --helper-version "$VERSION" --xray-version "$XRAY_VERSION"
chmod 755 "$APP_DIR/helper" "$APP_DIR/tray" "$APP_DIR/kitsuray-updater" \
  "$APP_DIR/xray" "$APP_DIR/sing-box" "$APP_DIR/mihomo"

mkdir -p "$PACKAGE_ROOT/lib/systemd/system"
cat > "$PACKAGE_ROOT/lib/systemd/system/kitsuray-worker.service" << 'EOF'
[Unit]
Description=KitsuRay background worker
After=network.target

[Service]
Type=simple
ExecStart=/opt/kitsuray/helper -daemon -data-dir /var/lib/kitsuray
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
EOF

mkdir -p "$PACKAGE_ROOT/etc/xdg/autostart"
mkdir -p "$PACKAGE_ROOT/usr/share/pixmaps"
cp "$REPO_ROOT/extension/icons/icon128.png" "$PACKAGE_ROOT/usr/share/pixmaps/kitsuray.png"
cat > "$PACKAGE_ROOT/etc/xdg/autostart/kitsuray-tray.desktop" << 'EOF'
[Desktop Entry]
Type=Application
Name=KitsuRay
Comment=KitsuRay update helper
Exec=/opt/kitsuray/tray -data-dir /var/lib/kitsuray
Icon=kitsuray
Terminal=false
Categories=Network;
EOF
mkdir -p "$PACKAGE_ROOT/usr/share/applications"
cat > "$PACKAGE_ROOT/usr/share/applications/kitsuray.desktop" << 'EOF'
[Desktop Entry]
Type=Application
Name=KitsuRay
Comment=VLESS helper and update tray
Exec=/opt/kitsuray/tray -data-dir /var/lib/kitsuray
Icon=kitsuray
Terminal=false
Categories=Network;
EOF

for host_dir in \
  "$PACKAGE_ROOT/etc/opt/chrome/native-messaging-hosts" \
  "$PACKAGE_ROOT/etc/chromium/native-messaging-hosts"; do
  mkdir -p "$host_dir"
  cat > "$host_dir/$HOST_NAME.json" << EOF
{
  "name": "$HOST_NAME",
  "description": "KitsuRay helper",
  "path": "/opt/kitsuray/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://$EXTENSION_ID/", "chrome-extension://$LEGACY_EXTENSION_ID/"]
}
EOF
  cat > "$host_dir/com.vless.eevee.helper.json" << EOF
{
  "name": "com.vless.eevee.helper",
  "description": "KitsuRay helper (legacy host name)",
  "path": "/opt/kitsuray/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://$EXTENSION_ID/", "chrome-extension://$LEGACY_EXTENSION_ID/"]
}
EOF
done

mkdir -p "$PACKAGE_ROOT/DEBIAN"
sed \
  -e "s/@CURRENT_EXTENSION_ID@/$EXTENSION_ID/g" \
  -e "s/@LEGACY_EXTENSION_ID@/$LEGACY_EXTENSION_ID/g" \
  "$SCRIPT_DIR/linux/postinst" > "$PACKAGE_ROOT/DEBIAN/postinst"
sed \
  -e "s/@CURRENT_EXTENSION_ID@/$EXTENSION_ID/g" \
  -e "s/@LEGACY_EXTENSION_ID@/$LEGACY_EXTENSION_ID/g" \
  "$SCRIPT_DIR/linux/prerm" > "$PACKAGE_ROOT/DEBIAN/prerm"
chmod 755 "$PACKAGE_ROOT/DEBIAN/postinst" "$PACKAGE_ROOT/DEBIAN/prerm"
cat > "$PACKAGE_ROOT/DEBIAN/control" << EOF
Package: kitsuray
Version: $VERSION
Section: net
Priority: optional
Architecture: $ARCH
Maintainer: KitsuRay
Depends: libgtk-4-1, libayatana-appindicator3-1
Provides: vless-eevee
Conflicts: vless-eevee
Replaces: vless-eevee
Description: Native messaging helper for the KitsuRay browser extension
 Installs the KitsuRay helper and Xray, sing-box and Mihomo cores for Chromium browsers.
EOF
find "$PACKAGE_ROOT" -type d -exec chmod 755 {} +
find "$PACKAGE_ROOT" -type f -exec chmod 644 {} +
chmod 755 "$APP_DIR/helper" "$APP_DIR/tray" "$APP_DIR/kitsuray-updater" \
  "$APP_DIR/xray" "$APP_DIR/sing-box" "$APP_DIR/mihomo" \
  "$PACKAGE_ROOT/DEBIAN/postinst" "$PACKAGE_ROOT/DEBIAN/prerm"

mkdir -p "$OUTPUT_DIR"
OUTPUT="$OUTPUT_DIR/kitsuray.v${VERSION}.linux.${ARCH}.deb"
dpkg-deb --build --root-owner-group "$PACKAGE_ROOT" "$OUTPUT"

PORTABLE_DIR="$TMP_DIR/portable"
mkdir -p "$PORTABLE_DIR"
cp -a "$APP_DIR/." "$PORTABLE_DIR/"
mkdir -p "$PORTABLE_DIR/extension"
cp -a "$EXTENSION_PACKAGE/." "$PORTABLE_DIR/extension/"
cp "$APP_DIR/components.json" "$OUTPUT_DIR/components-linux-${ARCH}.json"
tar -C "$PORTABLE_DIR" -czf "$OUTPUT_DIR/kitsuray.linux.${ARCH}.portable.tar.gz" .
echo "Created $OUTPUT"
