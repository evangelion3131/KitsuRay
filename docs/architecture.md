# Архитектура проекта

KitsuRay состоит из встроенной панели браузера и service worker, native helper, одного из трех proxy-cores и платформенного UI для обновлений.

## Основные контуры

```text
Chrome/Brave/Chromium
  -> MV3 service worker
  -> Chrome Native Messaging
  -> helper process или system daemon
  -> Xray / sing-box / Mihomo
  -> локальный SOCKS5 на 127.0.0.1
```

Браузер получает настройки proxy только через `chrome.proxy`.

Каждое Native Messaging-подключение получает отдельную сессию worker: собственный процесс core, SOCKS5-порт и временный каталог. Поэтому переключение или остановка сервера в одном профиле браузера не меняет соединение других профилей или Chromium-оболочек.

## Компоненты

| Компонент | Ответственность |
|---|---|
| `extension/background.js` | Native Messaging, Chrome proxy/privacy, подписки, ping/speed и фоновые задания |
| `extension/panel-content.js` | Встраивание панели в активную вкладку, сворачивание и статусная точка |
| `extension/popup-entry.jsx` | React/Glisse controls and glass surfaces for the popup |
| `extension/popup.js` | Popup behavior, navigation, measurement state, and settings |
| `extension/store.js` | Схема `chrome.storage.local`, блокировки Web Locks и ключи серверов |
| `helper/main.go` | Native Messaging protocol и HTTP daemon на `127.0.0.1:17837` |
| `helper/cores.go` | Адаптеры Xray, sing-box и Mihomo |
| `helper/sysproxy/` | Сохранение и восстановление системных proxy-настроек на Windows, macOS и Linux |
| `helper/trayapp/` | Значок в трее и нативная GTK4-панель управления proxy, измерениями и службами |
| `helper/traycatalog/` | Объединённый локальный каталог серверов профилей браузера |
| `helper/updater/` | Проверка релиза, транзакции обновления и повышение прав |
| `helper/packaging/` | Сборка пакетов, portable-архивов и core-компонентов |

Tray-панель, окно «О проекте» и Update Manager используют GTK4 widgets и `GtkCssProvider`; браузер, WebView и libadwaita для этих окон не используются. Linux-пакет зависит от GTK4 runtime, Windows installer включает необходимые GTK DLL и ресурсы, а macOS package вкладывает GTK библиотеки и ресурсы в установку.

## Состояние и хранилища

- `chrome.storage.local` содержит подписки, ручные серверы, избранное, настройки и UI-состояние.
- `chrome.storage.session` содержит результаты ping/speed и статус фоновых замеров.
- `chrome.storage.sync` и локальный storage используются для синхронизации темы.
- Рабочие данные helper/daemon находятся в platform-specific data directory.
- Каталог tray хранит серверы, переданные каждым browser profile через Native Messaging, и объединяет дубликаты по `looseKey`. Конфиги остаются в пользовательском каталоге с ограниченными правами.
- Tray-панель обслуживается локальным случайным loopback-портом и короткоживущим session token. Собственный стабильный `clientId` отделяет tray core-сессию от соединений браузера.

Параллельные изменения popup и service worker выполняются через `mutate()` и Web Locks.

## Tray и остановка служб

Tray-панель запускает выбранный сервер в отдельной worker-сессии. Сначала ожидается готовый локальный SOCKS5-порт, затем настраивается системный proxy. Выход восстанавливает сохранённые системные настройки, останавливает все worker core-сессии и daemon/service, не удаляя регистрацию автозапуска. Shutdown latch блокирует новые старты из Native Messaging до следующего ручного запуска tray.

GTK tray dashboard старается открываться рядом с иконкой на Linux/X11, Windows и macOS. На Wayland размещение окна задаёт композитор. Потеря фокуса не закрывает панель; пользователь закрывает её явно.
