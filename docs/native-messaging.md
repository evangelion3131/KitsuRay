# Native Messaging

Связь между browser extension и helper использует Chrome Native Messaging.

## Протокол

Сообщения имеют переменный JSON payload длиной в 4 байта little-endian. Подключение идентифицируется именем:

```text
com.kitsuray.helper
```

Поле `protocolVersion` равно `1`. Несовместимый protocol version отклоняется на стороне extension.

Основные команды:

| Команда | Назначение |
|---|---|
| `start` | Запустить выбранное ядро |
| `stop` | Остановить ядро |
| `status` | Получить состояние worker |
| `fetchSub` | Скачать подписку через helper |
| `latency` | Измерить задержку |
| `speed` | Запустить тест скорости |
| `componentVersions` | Получить версии helper и core-компонентов |

## Worker daemon

Установленная служба запускает helper с `-daemon`. Daemon слушает только loopback HTTP:

```text
127.0.0.1:17837
```

Команды Native Messaging сначала пытаются попасть в daemon. Если daemon недоступен, helper может выполнить локальный fallback для короткоживущего native process. Долгоживущие команды отправляются асинхронно, чтобы не блокировать service worker.

Daemon изолирует состояние по `clientId`, который создается на время Native Messaging-подключения. Каждый клиент запускает и управляет собственным core-процессом и локальным SOCKS5-портом; `stop`, `release` и истечение таймаута затрагивают только его сессию.

## Fail-closed behavior

При потере helper extension сохраняет уже установленный локальный SOCKS5 proxy. Это мешает браузеру незаметно переключиться на прямое соединение при сбое worker.
