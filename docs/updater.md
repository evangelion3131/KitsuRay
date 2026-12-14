# Tray и обновления

## Tray

`helper/trayapp/` содержит desktop-tray application и нативную GTK4-панель управления:

- Linux: D-Bus StatusNotifierItem;
- macOS: tray icon и LaunchDaemon integration;
- Windows: native tray и elevated flow.

Щелчок по значку сразу открывает панель без нативного меню или браузера. В панели доступны системный proxy, список серверов и измерения, менеджер обновлений, «О программе», логи и временная остановка служб. Оформление окон задаётся через `GtkCssProvider`, без libadwaita.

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

Updater поддерживает CLI и GTK4-окно. Окно обращается к backend через loopback HTTP с одноразовым токеном; backend не отдаёт HTML, CSS или JavaScript.

Linux-пакет объявляет GTK4 runtime dependency. Windows installer и macOS package включают нужные GTK библиотеки и ресурсы.

## Повышение прав

Для системной установки updater запрашивает OS elevation. Реализация разделена build tags по platform.

Если повышение прав отменено или недоступно, update operation завершается с ошибкой и не должна оставлять частично заменённый компонент.
