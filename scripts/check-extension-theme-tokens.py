#!/usr/bin/env python3
"""Verify that every registered theme provides every token used by popup CSS."""

import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
THEMES = ROOT / "extension" / "themes"
REFERENCE = re.compile(r"var\(\s*(--[\w-]+)")
DECLARATION = re.compile(r"(--[\w-]+)\s*:")

registry = (THEMES / "registry.js").read_text(encoding="utf-8")
themes = re.findall(r'^\s*"?([\w-]+)"?\s*:\s*\{[^\n]*stylesheet:\s*"([^"]+)"', registry, re.MULTILINE)
if not themes:
    raise SystemExit("registry.js: no registered theme stylesheets found")

common_css = (ROOT / "extension" / "popup.css").read_text(encoding="utf-8")
common_references = set(REFERENCE.findall(common_css))
common_declarations = set(DECLARATION.findall(common_css))
theme_sources = {
    name: (ROOT / "extension" / stylesheet).read_text(encoding="utf-8")
    for name, stylesheet in themes
}
all_declared = set().union(*(set(DECLARATION.findall(source)) for source in theme_sources.values()))
errors = []

for name, source in theme_sources.items():
    declared = set(DECLARATION.findall(source))
    missing = sorted(all_declared - declared)
    if missing:
        errors.append(f"{name}: missing theme tokens: {', '.join(missing)}")
    unresolved = sorted(
        (common_references - common_declarations | set(REFERENCE.findall(source))) - declared
    )
    if unresolved:
        errors.append(f"{name}: undefined CSS variables: {', '.join(unresolved)}")

if errors:
    raise SystemExit("\n".join(errors))

print(f"OK: all {len(all_declared)} tokens are defined in each of {len(themes)} themes.")
