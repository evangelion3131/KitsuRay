# Сборка и тестирование

## Go-модули

Проект содержит три Go-модуля:

```bash
cd helper && go test ./...
cd helper/trayapp && go test ./...
cd helper/updater && go test ./...
```

Одиночный тест:

```bash
cd helper
go test . -run '^TestBuildXrayConfigFromLink$' -count=1 -v
```

## Python checks

```bash
python3 helper/packaging/test-download-cores.py
python3 helper/packaging/test-packaging.py
python3 scripts/check-extension-theme-flow.py
python3 scripts/check-extension-theme-tokens.py
```

Theme-token check проверяет, что каждая тема предоставляет все CSS-переменные popup. Реестр тем является source of truth.

## Real-core integration

На Linux amd64/arm64 доступны реальные замеры через:

```bash
helper/packaging/test-real-speed.sh
```

Скрипт скачивает корк-файлы во временную папку и запускает Go real-core тест.
