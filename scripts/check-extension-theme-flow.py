#!/usr/bin/env python3
"""Source-level checks for immediate theme persistence and storage fallback."""

from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
EXTENSION = ROOT / "extension"
registry = (EXTENSION / "themes" / "registry.js").read_text(encoding="utf-8")
popup = (EXTENSION / "popup.js").read_text(encoding="utf-8")
initializer = (EXTENSION / "theme-init.js").read_text(encoding="utf-8")
background = (EXTENSION / "background.js").read_text(encoding="utf-8")
errors = []


def require(condition, message):
    if not condition:
        errors.append(message)


require('const THEME_STORAGE_KEY = "uiTheme"' in registry, "storage key must remain uiTheme")
require('name: "macos", mode: "light"' in registry, "macOS light must be the no-choice default")
require("readStoredTheme(globalThis.chrome?.storage?.sync" in registry, "theme load must read sync storage")
require("readStoredTheme(globalThis.chrome?.storage?.local" in registry, "theme load must read local storage")
require("Number(local.revision || 0) > Number(synced?.revision || 0)" in registry,
        "theme load must choose the newest stored revision")
require("revision: Math.max(Date.now()" in registry,
        "theme storage writes must carry a monotonically increasing revision")
require("await syncArea.set" in registry, "theme save must attempt sync storage")
require("await localArea.set" in registry, "theme save must persist the local fallback")
require("chrome.storage.sync недоступно" in registry and "if (!syncSaved) throw error" in registry,
        "unavailable or failing sync storage must fall back to local")
require("await window.vlessThemeReady" in popup and "loadTheme()" in initializer,
        "popup must wait for the storage-backed initial theme")
require('await send({ cmd: "persistTheme", theme })' in popup and "function saveSelectedTheme()" in popup,
        "theme changes must immediately queue background persistence")
require("saveSelectedTheme();" in popup,
        "choosing a theme or mode must persist it immediately")
require('theme: await saveTheme(theme)' in popup and 'result.error === "unknown cmd"' in popup,
        "an older active service worker must fall back to direct storage persistence")
require('const themeResult = await send({ cmd: "saveTheme", theme: selectedTheme })' in popup,
        "startup helper synchronization must use the existing helper-only command")
require("const theme = await persistTheme(req.theme)" in background,
        "background must finish storage persistence before replying")
require("themeName: req.theme?.name, themeMode: req.theme?.mode" in background,
        "helper synchronization must receive a copy of the normalized stored theme")

choice_handler = popup.split('choice.addEventListener("click",', 1)[-1].split("return choice;", 1)[0]
require("selectedTheme = normalizeTheme" in choice_handler and "saveSelectedTheme()" in choice_handler,
        "choosing a card must immediately save the selected theme")

if errors:
    raise SystemExit("\n".join(errors))

print("OK: theme choice → immediate background storage → helper sync; sync/local fallback is wired.")
