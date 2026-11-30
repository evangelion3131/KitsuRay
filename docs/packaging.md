# Установщики и сборка

## Скрипты

| Платформа | Скрипт |
|---|---|
| Linux | `helper/packaging/build-linux-deb.sh` |
| macOS | `helper/packaging/build-macos-pkg.sh` |
| Windows | `helper/packaging/build-windows-msi.ps1` |

Скрипты собирают helper, tray, updater, Xray, sing-box, Mihomo и geo-файлы. Результат помещается в `dist/`.

## Платформенные данные

- Linux: systemd worker service и Native Messaging manifests.
- macOS: LaunchDaemon, system Native Messaging manifests и `.pkg`.
- Windows: MSI, registry autostart и Native Messaging manifest.

## Core download

`helper/packaging/download-cores.py` выбирает архитектурно совместимые assets sing-box и Mihomo, проверяет SHA-256 digest и записывает `components.json`.

Сборка должна фиксировать версии:

- helper;
- browser extension;
- Xray;
- sing-box;
- Mihomo;
- geoip;
- geosite.
