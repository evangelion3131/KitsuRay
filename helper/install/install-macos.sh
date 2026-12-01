#!/bin/bash
# Установка KitsuRay helper на macOS.
# Использование: ./install-macos.sh
set -e

HOST_NAME="com.kitsuray.helper"
LEGACY_HOST_NAME="com.vless.eevee.helper"
APP_DIR="$HOME/Library/Application Support/kitsuray"
LEGACY_APP_DIR="$HOME/Library/Application Support/vless-eevee"
NM_DIR="$HOME/Library/Application Support/Google/Chrome/NativeMessagingHosts"
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
ID_DEFINITIONS="$REPO_ROOT/helper/extension-ids.issinc"
EXT_ID="$(sed -n 's/^#define CurrentExtensionId "\([^"]*\)"/\1/p' "$ID_DEFINITIONS")"
LEGACY_EXT_ID="$(sed -n 's/^#define LegacyExtensionId "\([^"]*\)"/\1/p' "$ID_DEFINITIONS")"
if [ -z "$EXT_ID" ] || [ -z "$LEGACY_EXT_ID" ]; then
  echo "Не удалось прочитать ID расширений из $ID_DEFINITIONS." >&2
  exit 1
fi
VERSION="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$REPO_ROOT/extension/manifest.json")"

pkill -f '(^|/)vless-eevee/(helper|tray|vless-eevee-updater|xray|sing-box|mihomo)([[:space:]]|$)|(^|/)vless-eevee\.app/Contents/MacOS/tray([[:space:]]|$)' >/dev/null 2>&1 || true
if [ -d "$LEGACY_APP_DIR" ] && [ ! -e "$APP_DIR" ]; then
  mv "$LEGACY_APP_DIR" "$APP_DIR"
fi
mkdir -p "$APP_DIR" "$NM_DIR"

# Бинарники должны лежать рядом со скриптом: helper и xray.
cp "$SCRIPT_DIR/helper" "$APP_DIR/helper"
cp "$SCRIPT_DIR/xray" "$APP_DIR/xray"
if [ ! -f "$SCRIPT_DIR/kitsuray-updater" ]; then
  echo "Не найден kitsuray-updater рядом с установщиком." >&2
  exit 1
fi
cp "$SCRIPT_DIR/kitsuray-updater" "$APP_DIR/kitsuray-updater"
chmod +x "$APP_DIR/helper" "$APP_DIR/xray" "$APP_DIR/kitsuray-updater"

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64) CORE_ARCH=amd64 ;;
  arm64) CORE_ARCH=arm64 ;;
  *) echo "Неподдерживаемая архитектура: $ARCH" >&2; exit 1 ;;
esac
XRAY_VERSION="$(curl --fail --silent --show-error --location \
  https://api.github.com/repos/XTLS/Xray-core/releases/latest |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["tag_name"].lstrip("v"))')"
python3 "$SCRIPT_DIR/../packaging/download-cores.py" darwin "$CORE_ARCH" "$APP_DIR" \
  --helper-version "$VERSION" --xray-version "$XRAY_VERSION"
for binary in helper tray vless-eevee-updater kitsuray-updater xray sing-box mihomo; do
  rm -f "$LEGACY_APP_DIR/$binary"
done
rmdir "$LEGACY_APP_DIR" 2>/dev/null || true

# Базы geoip/geosite нужны xray для routing-правил вида geosite:category-ru /
# geoip:ru — без них конфиг из подписки не загрузится. Кладём рядом с xray.
for dat in geoip.dat geosite.dat; do
  if [ -f "$SCRIPT_DIR/$dat" ]; then
    cp "$SCRIPT_DIR/$dat" "$APP_DIR/$dat"
  else
    echo "ВНИМАНИЕ: $dat не найден рядом со скриптом — конфиги с geosite/geoip правилами не заработают."
  fi
done

# Ad-hoc подпись предотвращает проблемы macOS с запуском заменённых бинарников.
for binary in helper kitsuray-updater xray sing-box mihomo; do
  codesign --force --sign - "$APP_DIR/$binary" 2>/dev/null || true
done

cat > "$NM_DIR/$HOST_NAME.json" << EOF
{
  "name": "$HOST_NAME",
  "description": "KitsuRay helper",
  "path": "$APP_DIR/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://$EXT_ID/", "chrome-extension://$LEGACY_EXT_ID/"]
}
EOF
cat > "$NM_DIR/$LEGACY_HOST_NAME.json" << EOF
{
  "name": "$LEGACY_HOST_NAME",
  "description": "KitsuRay helper (legacy host name)",
  "path": "$APP_DIR/helper",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://$EXT_ID/", "chrome-extension://$LEGACY_EXT_ID/"]
}
EOF

echo "Готово. KitsuRay helper установлен в $APP_DIR"
echo "Перезапустите Chrome, если он был открыт."
