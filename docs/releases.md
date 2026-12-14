# Релизы и сборка

Версия расширения является источником версии компонента в `extension/manifest.json`. Поле `version` автоматически попадает в Chrome extension package и передаётся helper через build scripts.

## GitHub Actions

Workflow `.github/workflows/build-installers.yml` запускается:

- при push-теге вида `v*`;
- вручную через `workflow_dispatch`.

Он собирает Linux amd64/arm64 и Windows x64. macOS packages собираются локально, как указано в workflow.

## Процесс релиза

Workflow собирает React/Glisse popup в `dist/extension`, затем создаёт portable archives, extension ZIP, `manifest.json` и `checksums.txt` из собранного пакета и публикует релиз через GitHub CLI.

Тексты release notes генерируются внутри workflow. Перед выпуском необходимо проверить соответствие тега и версии helper:

```text
tag vX.Y.Z == helper component version X.Y.Z
```

## Компоненты релиза

Релиз включает:

- helper для Linux и Windows;
- tray-приложение и updater;
- Xray, sing-box и Mihomo;
- geoip/geosite базы;
- Chrome extension ZIP;
- portable archives;
- manifest и SHA-256 checksums.
