# Архитектура проекта

KitsuRay состоит из браузерного popup/service worker, native helper, одного из трех proxy-cores и платформенного UI для обновлений.

## Основные контуры

```text
Chrome/Brave/Chromium
  -> MV3 service worker
  -> Chrome Native Messaging
  -> helper process или system daemon
  -> Xray / sing-box / Mihomo
  -> локальный SOCKS5 на 127.0.0.1
```

Браузер получает настройки proxy только через `chrome.proxy`; системные сетевые настройки операционной системы не изменяются.

Каждое Native Messaging-подключение получает отдельную сессию worker: собственный процесс core, SOCKS5-порт и временный каталог. Поэтому переключение или остановка сервера в одном профиле браузера не меняет соединение других профилей или Chromium-оболочек.

## Компоненты

| Компонент | Ответственность |
|---|---|
| `extension/background.js` | Native Messaging, Chrome proxy/privacy, подписки, ping/speed и фоновые задания |
| `extension/popup.js` | UI popup, навигация, состояние замеров и настройки |
| `extension/store.js` | Схема `chrome.storage.local`, блокировки Web Locks и ключи серверов |
| `helper/main.go` | Native Messaging protocol и HTTP daemon на `127.0.0.1:17837` |
| `helper/cores.go` | Адаптеры Xray, sing-box и Mihomo |
| `helper/trayapp/` | Значок в трее, About и запуск updater |
| `helper/updater/` | Проверка релиза, транзакции обновления и повышение прав |
| `helper/packaging/` | Сборка пакетов, portable-архивов и core-компонентов |

## Состояние и хранилища

- `chrome.storage.local` содержит подписки, ручные серверы, избранное, настройки и UI-состояние.
- `chrome.storage.session` содержит результаты ping/speed и статус фоновых замеров.
- `chrome.storage.sync` и локальный storage используются для синхронизации темы.
- Рабочие данные helper/daemon находятся в platform-specific data directory.

Параллельные изменения popup и service worker выполняются через `mutate()` и Web Locks.
