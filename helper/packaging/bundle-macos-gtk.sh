#!/usr/bin/env bash
set -euo pipefail

APP_DIR="${1:?application data directory is required}"
TRAY_APP="${2:?tray application bundle is required}"
GTK_PREFIX="$(brew --prefix gtk4)"
BREW_PREFIX="$(brew --prefix)"
TEMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TEMP_DIR"' EXIT

resolve_dylib() {
  local dependency="$1"
  local name="${dependency##*/}"
  if [ -f "$dependency" ]; then
    printf '%s\n' "$dependency"
    return
  fi
  local resolved
  resolved="$(find "$BREW_PREFIX/Cellar" -type f -name "$name" -print -quit)"
  if [ -z "$resolved" ]; then
    echo "Could not resolve GTK dependency: $dependency" >&2
    return 1
  fi
  printf '%s\n' "$resolved"
}

add_rpath() {
  local path="$1"
  local image="$2"
  if ! otool -l "$image" | grep -Fq "path $path "; then
    install_name_tool -add_rpath "$path" "$image"
  fi
}

bundle_image() {
  local image="$1"
  local destination="$2"
  local marker="$TEMP_DIR/$(printf '%s' "$image" | shasum -a 256 | cut -d' ' -f1)"
  if [ -e "$marker" ]; then
    return
  fi
  touch "$marker"

  while IFS= read -r dependency; do
    [ -n "$dependency" ] || continue
    case "$dependency" in
      /System/Library/*|/usr/lib/*) continue ;;
    esac
    local name="${dependency##*/}"
    local bundled="$destination/$name"
    if [ ! -f "$bundled" ]; then
      local source
      source="$(resolve_dylib "$dependency")"
      cp "$source" "$bundled"
      install_name_tool -id "@rpath/$name" "$bundled"
      add_rpath "@loader_path" "$bundled"
      bundle_image "$bundled" "$destination"
    fi
    if [ "$dependency" != "@rpath/$name" ]; then
      install_name_tool -change "$dependency" "@rpath/$name" "$image"
    fi
  done < <(otool -L "$image" | tail -n +2 | sed -E 's/[[:space:]]+\(.*$//')
}

copy_gtk_resources() {
  local destination="$1"
  mkdir -p "$destination/share"
  for relative in gtk-4.0 glib-2.0/schemas icons/Adwaita icons/hicolor; do
    local source="$GTK_PREFIX/share/$relative"
    if [ -d "$source" ]; then
      mkdir -p "$destination/share/$(dirname "$relative")"
      cp -R "$source" "$destination/share/$relative"
    fi
  done
  local schemas="$destination/share/glib-2.0/schemas"
  if [ ! -d "$schemas" ]; then
    echo "GTK4 GSettings schemas are missing from $GTK_PREFIX" >&2
    return 1
  fi
}

mkdir -p "$APP_DIR/lib" "$TRAY_APP/Contents/Frameworks"
bundle_image "$APP_DIR/kitsuray-updater" "$APP_DIR/lib"
add_rpath "@executable_path/lib" "$APP_DIR/kitsuray-updater"
bundle_image "$TRAY_APP/Contents/MacOS/tray" "$TRAY_APP/Contents/Frameworks"
add_rpath "@executable_path/../Frameworks" "$TRAY_APP/Contents/MacOS/tray"
copy_gtk_resources "$APP_DIR"
copy_gtk_resources "$TRAY_APP/Contents/Resources"
