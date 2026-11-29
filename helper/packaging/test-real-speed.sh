#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
ARCH="$(go env GOARCH)"
case "$ARCH" in
  amd64) XRAY_ARCHIVE="Xray-linux-64.zip" ;;
  arm64) XRAY_ARCHIVE="Xray-linux-arm64-v8a.zip" ;;
  *)
    echo "Real-core speed integration supports Linux amd64 and arm64; got $ARCH" >&2
    exit 2
    ;;
esac

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
CORE_DIR="$TMP_DIR/cores"
mkdir -p "$CORE_DIR"
python3 "$SCRIPT_DIR/download-cores.py" linux "$ARCH" "$CORE_DIR"
curl --fail --silent --show-error --location --retry 3 \
  "https://github.com/XTLS/Xray-core/releases/latest/download/$XRAY_ARCHIVE" \
  --output "$TMP_DIR/xray.zip"
unzip -j -o "$TMP_DIR/xray.zip" xray -d "$CORE_DIR"
chmod 755 "$CORE_DIR/xray"

cd "$REPO_ROOT/helper"
VLESS_EEVEE_REAL_CORES="$CORE_DIR" go test -run '^TestRealCoreSpeedMeasurement$' -count=1 -v
