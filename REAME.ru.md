[English](README.md) · **Русский** · [简体中文](README.zh_CN.md) · [Türkçe](README.tr.md) · [Español](README.es.md) · [Português (Brasil)](README.pt_BR.md) · [Tiếng Việt](README.vi.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="KitsuRay logo">

# KitsuRay

**Приватный прокси только для вашего браузера**

Лёгкий прокси-клиент для Chrome, Brave и Chromium.<br>
Подключайтесь к своим серверам прямо из браузера, остальные приложения не затрагиваются.

<br>

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square&color=047857&labelColor=1F2937&label=release)](https://github.com/evangelion3131/vless-extension/releases/latest)
[![Platform](https://img.shields.io/badge/platform-Windows%20%C2%B7%20macOS%20%C2%B7%20Linux-047857?style=flat-square&labelColor=1F2937)](#-установка)
[![Browser](https://img.shields.io/badge/Chromium-116%2B-047857?style=flat-square&labelColor=1F2937&logo=googlechrome&logoColor=white)](#-установка)
[![Protocols](https://img.shields.io/badge/VLESS%20%C2%B7%20VMess%20%C2%B7%20Trojan%20%C2%B7%20SS-047857?style=flat-square&labelColor=1F2937&label=protocols)](#-использование)
[![License](https://img.shields.io/badge/license-open%20source-047857?style=flat-square&labelColor=1F2937)](LICENSE)

<br>

<table>
  <thead>
    <tr>
      <th align="left">Платформа</th>
      <th align="left">Скачать</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td><b>Linux</b></td>
      <td>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.v2.1.1.linux.amd64.deb"><img src="https://img.shields.io/badge/deb-x64-B91C1C?style=flat-square&logo=debian&logoColor=white&labelColor=1F2937" alt="deb x64"></a>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.v2.1.1.linux.arm64.deb"><img src="https://img.shields.io/badge/deb-arm64-B91C1C?style=flat-square&logo=debian&logoColor=white&labelColor=1F2937" alt="deb arm64"></a>
        <br>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.linux.amd64.portable.tar.gz"><img src="https://img.shields.io/badge/portable-x64-475569?style=flat-square&logo=linux&logoColor=white&labelColor=1F2937" alt="portable x64"></a>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.linux.arm64.portable.tar.gz"><img src="https://img.shields.io/badge/portable-arm64-475569?style=flat-square&logo=linux&logoColor=white&labelColor=1F2937" alt="portable arm64"></a>
      </td>
    </tr>
    <tr>
      <td><b>Windows</b></td>
      <td>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.v2.1.1.windows.x64.msi"><img src="https://img.shields.io/badge/MSI-x64-0B5CAD?style=flat-square&logo=windows&logoColor=white&labelColor=1F2937" alt="MSI x64"></a>
        <br>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.windows.x64.portable.zip"><img src="https://img.shields.io/badge/portable-x64-475569?style=flat-square&logo=windows&logoColor=white&labelColor=1F2937" alt="portable x64"></a>
      </td>
    </tr>
    <tr>
      <td><b>macOS</b></td>
      <td>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.v2.1.1.macos.x64.pkg"><img src="https://img.shields.io/badge/pkg-x64-3F3F46?style=flat-square&logo=apple&logoColor=white&labelColor=1F2937" alt="pkg x64"></a>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.v2.1.1.macos.arm64.pkg"><img src="https://img.shields.io/badge/pkg-arm64-3F3F46?style=flat-square&logo=apple&logoColor=white&labelColor=1F2937" alt="pkg arm64"></a>
      </td>
    </tr>
    <tr>
      <td><b>Расширение</b></td>
      <td>
        <a href="https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff"><img src="https://img.shields.io/badge/Chrome_Web_Store-установить-1D4ED8?style=flat-square&logo=googlechrome&logoColor=white&labelColor=1F2937" alt="Chrome Web Store"></a>
        <a href="https://github.com/evangelion3131/vless-extension/releases/latest/download/kitsuray.extension.zip"><img src="https://img.shields.io/badge/zip-распакованное-047857?style=flat-square&logo=googlechrome&logoColor=white&labelColor=1F2937" alt="Расширение из архива"></a>
      </td>
    </tr>
  </tbody>
</table>

<sub><a href="https://github.com/evangelion3131/vless-extension/releases">Все релизы</a></sub>

<br>

[Установка](#-установка) &nbsp;·&nbsp; [Использование](#-использование) &nbsp;·&nbsp; [FAQ](#-faq) &nbsp;·&nbsp; [Разработка](#-разработка)

<br>

<img src="public/screenshot_ru.png" width="720" alt="Скриншот KitsuRay">

</div>

---

## 📖 О проекте

`KitsuRay` позволяет использовать proxy-серверы прямо в браузере, не затрагивая интернет-соединение остальных приложений.

> **Как это выглядит:** добавьте ссылку на подписку → выберите сервер → нажмите «Подключить». Весь трафик браузера пойдёт через выбранный прокси.

## ✨ Возможности

| | Возможность | Описание |
|:-:|---|---|
| 🌐 | **Только для браузера** | Telegram, Discord, игры и другие приложения используют обычное соединение |
| 🔗 | **Подписки** | Ссылка на подписку или отдельная ссылка на proxy-сервер |
| 📋 | **Единый список** | VLESS, VMess, Trojan, Shadowsocks, SOCKS, HTTP, Hysteria, TUIC, AnyTLS и другие ссылки из подписки |
| 📊 | **Пинг и скорость** | Проверяйте до 8 серверов одновременно, сравнивайте задержку и скорость скачивания |
| 🛡 | **Исключения по сайтам** | Откройте текущий сайт напрямую, не отключая прокси для остальных вкладок |
| ⚡ | **Быстрое переключение** | Нажмите на другой сервер — подключение переключится автоматически |
| 🧩 | **Несколько ядер** | Xray выбран по умолчанию; доступны также sing-box и Mihomo |
| 🎨 | **Темы оформления** | Восемь тем с выбором системного, светлого или тёмного режима |
| 🛡️ | **Защита от DNS/WebRTC утечек** | Ограничивает браузерные DNS-предзагрузки и WebRTC UDP в обход прокси |
| 👥 | **Несколько профилей** | Профили браузера используют общий туннель; отключение в одном не отключает остальные |
| 🔍 | **Проверка IP** | Посмотрите внешний IP-адрес браузера в один клик |
| 🛟 | **Fail-closed при сбое** | Если helper пропал, браузер не переключается напрямую; отключение выполняется явно |
| 🌙 | **Работа в фоне** | Worker стартует вместе с системой, открытое окно не нужно |
| 🧰 | **Значок в трее** | Панель управления, менеджер обновлений, «О программе», логи и выход |

---

## 📥 Установка

Для работы нужны **две части**:

| Компонент | Что делает |
|---|---|
| 🧩 **Расширение браузера** | Интерфейс: подписки, список серверов, управление подключением |
| ⚙️ **VLESS Worker** | Фоновая программа, подключающаяся через Xray, sing-box или Mihomo |

Установщик ставит helper, Worker и все три ядра. Расширение устанавливается отдельно из Chrome Web Store и обновляется браузером.

### 1️⃣ Скачайте установщик

👉 **[Последняя версия KitsuRay](https://github.com/evangelion3131/vless-extension/releases)**

| Система | Файл |
|---|:-:|
| Windows 10/11 (64-bit) | `.msi` |
| macOS (Intel / Apple Silicon) | `.pkg` |
| Linux Mint / Ubuntu / Debian (amd64, ARM64) | `.deb` |

### 2️⃣ Установите программу

<details open>
<summary><b>🪟 Windows</b></summary>

<br>

1. Запустите скачанный `.msi`.
2. Если появится запрос контроля учётных записей — разрешите установку.
3. Дождитесь завершения.

</details>

<details>
<summary><b>🍎 macOS</b></summary>

<br>

1. Откройте скачанный `.pkg`.
2. Следуйте инструкциям установщика.

> [!NOTE]
> Установщики проекта могут быть без подписи разработчика. Если macOS предупредит о неизвестном разработчике — проверьте источник файла.

</details>

<details>
<summary><b>🐧 Linux Mint / Ubuntu / Debian</b></summary>

<br>

В папке со скачанным файлом выполните:

```bash
sudo apt install ./kitsuray.v*.linux.$(dpkg --print-architecture).deb
```

Либо откройте `.deb` через менеджер пакетов.

</details>

### 3️⃣ Установите расширение из Chrome Web Store

Откройте [страницу KitsuRay в Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff) и нажмите **Установить**. Chrome Web Store автоматически устанавливает обновления расширения.

### 4️⃣ Перезапустите браузер

Полностью закройте браузер и откройте снова, затем нажмите на значок **KitsuRay** в панели расширений.

✅ **Готово!**

После установки helper запускается вместе с системой, а его значок появляется в системном трее. Щелчок по значку сразу открывает панель без промежуточного меню: в ней собраны серверы профилей браузера, управление системным proxy и измерениями, менеджер обновлений, окно «О программе», логи и полный временный выход. Менеджер обновляет Worker, ядра и geo-файлы. Для системной папки при необходимости запрашиваются права администратора; если запрос отменён или недоступен, менеджер покажет, какие компоненты не удалось обновить. Расширение Chrome Web Store обновляется отдельно браузером.

Portable-архивы содержат Worker, ядра, geo-файлы и копию расширения с `extension/manifest.json` для совместимости с updater 2.0.0. Updater 2.0.1 и новее не изменяет расширение: оно обновляется через Chrome Web Store. Release `manifest.json` содержит версии Worker, расширения, ядер и geo-файлов, `checksums.txt` — SHA-256 файлов релиза. Пакеты macOS собираются локально и добавляются в релиз отдельно. `kitsuray.extension.zip` остаётся отдельным архивом для загрузки новых версий в Chrome Web Store.

Для отладки окна запустите `kitsuray-updater ui --dir <папка-установки>`. Команда напечатает JSON с локальным URL и запустит сервер на `127.0.0.1`; после закрытия окна сервер завершится через 60 секунд без heartbeat (но не во время обновления). Поддерживаются `--data-dir` и `--config-dir`; устаревший `--extension-dir` принимается для совместимости и игнорируется с предупреждением. Режимы CLI для скриптов остаются доступны: `kitsuray-updater --dir <папка-установки> --check` или `--apply` (с подтверждением), `--apply --yes` — без подтверждения.

Для проверки обновлений без публикации релиза updater принимает `--release-url` или `KITSURAY_RELEASE_URL`. HTTPS разрешён для обычных источников, а HTTP — только для `127.0.0.1`, `localhost` и `::1`. Скрипт ниже создаёт локальный тестовый релиз из Linux amd64 portable-архива; он меняет версии helper и расширения в копии архива, создаёт release manifest и SHA-256 суммы:

```bash
mkdir -p ~/vless-test ~/vless-test-releases
helper/updater/scripts/make-test-release.sh \
  dist/kitsuray.linux.amd64.portable.tar.gz 9.9.9 ~/vless-test-releases
tar -xzf dist/kitsuray.linux.amd64.portable.tar.gz -C ~/vless-test
```

В первом терминале запустите сервер каталога релиза:

```bash
cd ~/vless-test-releases
python3 -m http.server 8765 --bind 127.0.0.1
```

Во втором терминале запустите менеджер, затем откройте URL из выведенного JSON:

```bash
~/vless-test/kitsuray-updater ui \
  --dir ~/vless-test \
  --data-dir ~/vless-test/data \
  --config-dir ~/vless-test/config \
  --release-url http://127.0.0.1:8765
```

Для проверки отказа по хешу добавьте `--corrupt-hash` к вызову `make-test-release.sh`.

---

## 🚀 Использование

### 🔗 1. Добавьте подписку

Подписка — это ссылка от вашего VPN-провайдера со списком серверов.

1. Откройте расширение.
2. Вставьте ссылку в поле ввода.
3. Нажмите **«+»** и дождитесь загрузки серверов.

```text
https://provider.com/sub/xxxxxxxx
```

Или добавьте отдельную proxy-ссылку, например VLESS:

```text
vless://uuid@server.example.com:443?security=tls&type=tcp#MyServer
```

> [!IMPORTANT]
> Поддерживаются ссылки proxy-схем, перечисленных ниже; используйте ссылку, полученную от своего провайдера.

### 🖥 2. Выберите сервер

Выберите сервер из списка. Если провайдер изменил список — нажмите **↻**, чтобы обновить подписку.
Для сравнения серверов используйте кнопки пинга и скорости или запустите замер для всего списка. Размер и таймаут теста скорости настраиваются в разделе **Настройки**.
Кнопка **«Добавить текущий сайт в исключения»** направит сайт и его поддомены напрямую. Список можно изменить в **Настройки → Исключения**.

В **Настройки → Подключение** можно выбрать ядро; по умолчанию используется sing-box. Поддерживаются VLESS, VMess, Trojan, Shadowsocks (`ss://` и `shadowsocks://`), SOCKS5, HTTP(S), ShadowsocksR (`ssr://` и `shadowsocksr://`), Hysteria, Hysteria2/Hy2, TUIC и AnyTLS. Xray принимает VLESS/VMess/Trojan/SS и готовые Xray JSON-профили; sing-box принимает перечисленные схемы, кроме SSR, и поддерживает VLESS XHTTP благодаря форку Hiddify; Mihomo принимает перечисленные схемы, включая SSR и VLESS XHTTP, и конвертирует поддерживаемые Xray JSON-профили. У разных ядер отличаются поддерживаемые транспорты и параметры.

Защита от утечек включена по умолчанию. Пока прокси подключён, расширение отключает DNS-предзагрузку Chrome и запрещает WebRTC отправлять UDP напрямую; настройки браузера восстанавливаются при отключении. DNS запросы для проксируемых сайтов проходят через SOCKS5-прокси. Сайты, добавленные в исключения, намеренно идут напрямую; защита ограничена браузерным трафиком и не меняет системные настройки сети. DNS-prefetch, явно запрошенный веб-страницей, может обходить настройку предзагрузки Chrome. WebRTC может быть недоступен при включённой защите.

### ⚡ 3. Подключитесь

Нажмите **«Подключить»** рядом с сервером. Браузер начнёт использовать выбранный прокси.

### 🔍 4. Проверьте подключение

Нажмите **«IP?»** — расширение покажет внешний IP-адрес. Если он изменился на адрес вашего сервера, всё работает.

Для дополнительной проверки: [2ip.io](https://2ip.io/) · [browserleaks.com/ip](https://browserleaks.com/ip)

### 🔌 5. Отключитесь

Нажмите **«Отключить»** — браузер вернётся к обычному соединению. Остальные приложения всё это время работают напрямую.

---

## 🌐 Как это работает

```mermaid
flowchart TD
    A["🌍 Браузер<br/>Chrome / Brave"] -->|"локальный SOCKS5"| B["⚙️ VLESS Worker<br/>+ выбранное ядро"]
    B -->|"Proxy-туннель"| C["🖥 Ваш сервер"]
```

Программа **не перенаправляет системный трафик**. Прокси включается только в настройках самого браузера.

---

## ❓ FAQ

<details>
<summary><b>Расширение не подключается</b></summary>

<br>

- Убедитесь, что VLESS Worker установлен
- Проверьте, что фоновая служба запущена
- Перезапустите браузер
- Попробуйте другой сервер

</details>

<details>
<summary><b>Список серверов не загружается</b></summary>

<br>

- Проверьте правильность ссылки
- Убедитесь, что подписка доступна и не просрочена
- Попробуйте открыть ссылку в обычном браузере
- Нажмите кнопку обновления **↻**

</details>

<details>
<summary><b>Подключение есть, но сайты не открываются</b></summary>

<br>

- Проверьте работоспособность сервера и его портов
- Попробуйте другой сервер
- Убедитесь, что системное время выставлено правильно — оно влияет на TLS и REALITY

</details>

<details>
<summary><b>После установки расширение не появляется</b></summary>

<br>

- Установите расширение из [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)
- Убедитесь, что helper установлен и браузер перезапущен после установки helper

</details>

<details>
<summary><b>После отключения прокси интернет не работает</b></summary>

<br>

При потере связи с helper прокси намеренно остаётся направленным на локальный SOCKS5, чтобы браузер не переключился незаметно на прямое соединение. Откройте расширение и отключитесь явно; если браузер не отвечает, перезапустите его.

</details>

<details>
<summary><b>Нужно ли держать терминал или окно программы открытым?</b></summary>

<br>

Нет. Worker работает в фоне и запускается средствами операционной системы.

</details>

---

## ⚠️ Известные ограничения

- Требуется **Chrome 116** или новее
- Нет автоматического выбора самого быстрого сервера
- В текстовых подписках распознаются VLESS, VMess, Trojan, SS, SSR, Hysteria/Hysteria2, TUIC и AnyTLS; повреждённые или неизвестные ссылки учитываются как пропущенные
- В JSON-конфигурациях Xray могут быть outbound’ы, которые нельзя преобразовать для sing-box или Mihomo; такие профили требуют Xray
- sing-box не поддерживает SSR; для такой ссылки выберите Mihomo
- Не каждый транспорт или дополнительный параметр поддерживается всеми ядрами; несовместимые варианты явно отклоняются
- Некоторые провайдеры ограничивают загрузку подписок по User-Agent и другим параметрам
- Исключения по сайтам идут напрямую; защита не охватывает системный трафик
- Chrome не позволяет расширению отключить DNS-prefetch, явно запрошенный самой страницей; включённая защита снижает риск утечек, но не гарантирует их отсутствие во всех сценариях
- Установщики Windows и macOS могут показывать предупреждения — они не подписаны сертификатами разработчика

> [!WARNING]
> При включённой защите WebRTC не сможет отправлять UDP напрямую и некоторые звонки могут не работать. DNS/WebRTC защита относится только к Chrome/Chromium и не заменяет проверку утечек на используемых сайтах.

## 🔒 Безопасность и открытый код

`KitsuRay` — проект с открытым исходным кодом. Вы можете изучить код расширения и Worker, собрать всё из исходников или проверить отдельные компоненты.

- 📦 [Исходный код](https://github.com/evangelion3131/vless-extension)
- 🏷 [Готовые версии (Releases)](https://github.com/evangelion3131/vless-extension/releases)

> [!CAUTION]
> Не передавайте посторонним ссылку на подписку и proxy-конфигурацию: они содержат учётные данные, которые позволяют подключиться к вашим серверам.

---

## 🛠 Разработка

> Раздел для разработчиков и тех, кто хочет собрать проект самостоятельно.

Дополнительная техническая документация: [docs/README.md](docs/README.md).

### 🗂 Структура проекта

```text
KitsuRay/
├── extension/       # Chrome Extension (Manifest V3)
└── helper/          # Native Messaging Worker на Go
    ├── updater/     # Отдельный менеджер обновлений
    ├── install/     # Установочные файлы и скрипты
    └── ...
```

### 🧱 Архитектура

| Компонент | Роль |
|---|---|
| `extension/` | Интерфейс, список серверов, включение/отключение прокси через `chrome.proxy` |
| `helper/` | Нативный компонент на Go: принимает команды через Native Messaging и управляет выбранным ядром |
| `helper/trayapp/` | Значок helper и локальная панель управления proxy, серверами и замерами |
| `helper/updater/` | Проверяет релизные версии и обновляет файлы Worker, ядер и geo-базы |
| Xray / sing-box / Mihomo | Подключаются к proxy-серверам поддерживаемых схем и поднимают локальный SOCKS5-прокси |

### 📄 Поддерживаемые форматы подписок

Подписки обрабатываются автоматически.

**1. Готовая конфигурация Xray (JSON)**

Конфигурации с `outbounds` — одним объектом или массивом. Используются почти без изменений: сохраняются routing-правила, DNS и другие настройки провайдера. Заменяется только блок `inbounds`, чтобы использовать свободный локальный SOCKS-порт.
Для sing-box VLESS (TCP, WS, gRPC, HTTP/2, HTTPUpgrade и XHTTP) и Hysteria v2 outbound’ы преобразуются в нативную конфигурацию; XHTTP работает на форке sing-box от Hiddify, а несколько поддерживаемых outbound’ов объединяются в балансируемую группу. Для Mihomo Xray VLESS-профили, включая XHTTP, преобразуются в YAML с настройками выбранного узла; также конвертируются Xray Hysteria v1/v2 outbound’ы. Другие Xray outbound’ы и неподдерживаемые параметры требуют ядро Xray.
Профили, содержащие только Hysteria v2 outbound’ы, отображаются одним узлом; sing-box объединяет их в балансируемую группу.

**2. Список proxy-ссылок**

Base64, Base64 URL-safe или обычный текст (по одной ссылке в строке): VLESS, VMess, Trojan, SS/Shadowsocks, SSR/ShadowsocksR, SOCKS5, HTTP(S), Hysteria, Hysteria2/Hy2, TUIC и AnyTLS.

| Формат | Xray | sing-box | Mihomo |
|---|---|---|---|
| Ссылки VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S) | Да | Да | Да |
| Ссылки ShadowsocksR | Нет | Нет | Да |
| Ссылки Hysteria/Hysteria2, TUIC, AnyTLS | Нет | Да | Да |
| Xray JSON-профили | Используются почти без изменений; заменяется локальный inbound | Конвертируются поддерживаемые VLESS и Hysteria v2 outbound’ы | Конвертируются поддерживаемые VLESS и Hysteria v1/v2 outbound’ы |

В Xray JSON-профилях могут быть другие outbound’ы, которые нельзя преобразовать в sing-box или Mihomo; такие профили требуют Xray. XHTTP в sing-box доступен в форке Hiddify. Поддержка транспортов и параметров зависит от ядра; неподдерживаемые варианты явно отклоняются.

### 🔨 Сборка Worker

Нужен [Go 1.21+](https://go.dev/dl/). Панель трея и менеджер обновлений используют GTK4 через `gotk4`; для Linux-сборки нужны GCC, GTK4 и Ayatana AppIndicator (`libgtk-4-dev`, `libayatana-appindicator3-dev`).

```bash
cd helper
```

| Платформа | Команда |
|---|---|
| macOS Apple Silicon | `GOOS=darwin GOARCH=arm64 go build -o install/helper .` |
| macOS Intel | `GOOS=darwin GOARCH=amd64 go build -o install/helper .` |
| Linux x64 | `GOOS=linux GOARCH=amd64 go build -o install/helper .` |
| Linux ARM64 | `GOOS=linux GOARCH=arm64 go build -o install/helper .` |
| Windows x64 | `GOOS=windows GOARCH=amd64 go build -ldflags -H=windowsgui -o install/helper.exe .` |

### 📦 Ядра прокси

Скачайте релиз с [XTLS/Xray-core](https://github.com/XTLS/Xray-core/releases):

| ОС | Архив |
|---|---|
| macOS Apple Silicon | `Xray-macos-arm64-v8a.zip` |
| macOS Intel | `Xray-macos-64.zip` |
| Linux x64 | `Xray-linux-64.zip` |
| Linux ARM64 | `Xray-linux-arm64-v8a.zip` |
| Windows x64 | `Xray-windows-64.zip` |

Установщики включают Xray и его geo-базы. Форк Hiddify sing-box с поддержкой XHTTP и Mihomo загружаются с GitHub Releases по точной архитектуре ОС; перед установкой скрипт проверяет SHA-256 по метаданным релиза.

Для ручной установки скрипты требуют Python 3 и доступ к GitHub Releases. Поместите Xray и geo-базы рядом с helper:

```text
helper/install/
├── helper
├── xray
├── geoip.dat
└── geosite.dat
```

> [!NOTE]
> `geoip.dat` и `geosite.dat` нужны для routing-правил вроде `geoip:ru` и `geosite:category-ru`. Без них некоторые конфигурации Xray не запустятся.

### 🧪 Ручная установка Worker

Для локальной разработки распакованного расширения:

<details>
<summary><b>🐧 Linux</b></summary>

```bash
cd helper/install
chmod +x install-linux.sh
./install-linux.sh
```

Скрипт регистрирует Native Messaging host для Chrome, Chromium и Brave.

</details>

<details>
<summary><b>🍎 macOS</b></summary>

```bash
cd helper/install
chmod +x install-macos.sh
./install-macos.sh
```

</details>

<details>
<summary><b>🪟 Windows (PowerShell)</b></summary>

```powershell
cd helper\install
powershell -ExecutionPolicy Bypass -File install-windows.ps1
```

</details>

ID расширения передавать не нужно — он уже указан в конфигурации проекта.

### 🏗 Сборка установщиков

Установщики **MSI** (Windows) и **DEB** (Debian / Ubuntu / Mint), а также переносимые архивы Linux/Windows собираются через GitHub Actions. Пакеты **PKG** для macOS собираются локально и загружаются отдельно: GitHub-hosted macOS runners могут слишком долго ждать запуска.

- При пуше Git-тега, начинающегося с `v` (например `v0.1.0`), установщики прикрепляются к GitHub Release
- При ручном запуске workflow файлы доступны в разделе **Artifacts**
- Установщики включают Worker, updater, Xray, sing-box, Mihomo и Geo-базы

### 🖥 Особенности по ОС

| ОС | Как устроено |
|---|---|
| 🐧 **Linux** | Системная служба `kitsuray-worker.service` (systemd, перезапуск при сбое) и Native Messaging manifests. Рабочие данные: `/var/lib/kitsuray` |
| 🍎 **macOS** | LaunchDaemon `com.kitsuray.worker` и системные Native Messaging manifests |
| 🪟 **Windows** | Worker запускается установщиком и добавляется в автозапуск через реестр. Рабочие данные: `%LOCALAPPDATA%\kitsuray` |

Для локальной разработки расширение можно загрузить вручную в режиме разработчика. Обычная установка выполняется через Chrome Web Store; updater расширение не изменяет.

### 🗑 Удаление

| ОС | Как удалить |
|---|---|
| 🐧 Linux | Удалите пакет через менеджер пакетов. Служба, политики и manifests удалятся, данные в `/var/lib/kitsuray` сохранятся |
| 🍎 macOS | `sudo helper/packaging/uninstall-macos.sh` |
| 🪟 Windows | «Установленные приложения» или MSI-деинсталлятор |

---

## 🗺 Планы развития

- [x] Поддержка URL подписок
- [x] Поддержка JSON-конфигураций Xray
- [x] Установщики для Windows, macOS и Linux
- [x] Проверка пинга и скорости серверов
- [x] Автоматическое обновление подписок
- [x] Защита от WebRTC-утечек
- [x] Публикация в Chrome Web Store

---

<div align="center">

**Лицензия:** см. файл [`LICENSE`](LICENSE)

</div>
