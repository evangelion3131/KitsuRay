# Tray и обновления

## Tray

`helper/trayapp/` содержит desktop-tray application и platform-specific реализации:

- Linux: GTK/Ayatana;
- macOS: tray icon и LaunchDaemon integration;
- Windows: native tray и elevated flow.

Tray предоставляет три действия:

- открытие менеджера обновлений;
- окно «О программе»;
- выход.

## Updater

Updater находится в отдельном Go-модуле `helper/updater/`.

Основные функции:

- загрузка release manifest;
- проверка SHA-256 checksums;
- сравнение семантических версий компонентов;
- backup/replace/rollback;
- блокировка параллельных обновлений;
- перезапуск worker daemon;
- обновление распакованного browser-extension при необходимости.

Updater поддерживает CLI и локальный UI server на loopback.

## Повышение прав

Для системной установки updater запрашивает OS elevation. Реализация разделена build tags по platform.

Если повышение прав отменено или недоступно, update operation завершается с ошибкой и не должна оставлять частично заменённый компонент.
