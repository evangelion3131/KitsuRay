# Сборка и тестирование

## Browser extension

Установите зависимости и соберите локальный MV3-пакет:

```bash
npm ci
npm run build:extension
```

Для ручной проверки загрузите `dist/extension/` как unpacked extension в Chrome/Chromium. Установщики и release ZIP используют ту же собранную папку.

## Go-модули

Проект содержит три Go-модуля:

```bash
cd helper && go test ./...
cd helper/trayapp && go test ./...
cd helper/updater && go test ./...
```

Для сборки tray и updater нужны GTK4 development libraries и C toolchain. Для Linux также нужны `libx11-dev` и `libxcb1-dev` для X11-позиционирования. Linux `.deb` устанавливает GTK4 runtime dependency; Windows installer включает runtime из MSYS2 MINGW64, а macOS package собирает runtime из Homebrew GTK4. Для локальной Windows-сборки установите `mingw-w64-x86_64-gcc`, `mingw-w64-x86_64-pkgconf` и `mingw-w64-x86_64-gtk4`; для macOS — Xcode Command Line Tools и `brew install gtk4`. В ручной проверке убедитесь, что tray-панель, About и Update Manager открываются как отдельные GTK окна, а не в браузере.

For the sysproxy state and platform command tests:

```bash
cd helper
go test ./sysproxy
```

## Ручная проверка системного прокси в Linux Mint

Пакет для Linux Mint 22.3 x64: `dist/linux-mint-22.3-amd64/kitsuray.v2.2.6.linux.amd64.deb`.

1. До установки запишите текущие настройки Cinnamon/GSettings:

   ```bash
   gsettings list-recursively org.gnome.system.proxy
   gsettings list-recursively org.gnome.system.proxy.http
   gsettings list-recursively org.gnome.system.proxy.https
   gsettings list-recursively org.gnome.system.proxy.socks
   ```

2. Установите пакет: `sudo apt install ./dist/linux-mint-22.3-amd64/kitsuray.v2.2.6.linux.amd64.deb`. Перезапустите Chromium, если он уже был открыт, чтобы он перечитал Native Messaging host.
3. Подключитесь к серверу в KitsuRay. В режиме «Только браузер» убедитесь, что браузер использует подключение, а системный режим не включён.
4. Включите «Системный прокси». Убедитесь, что подпись изменилась на «Весь трафик системы» и GSettings показывает активный ручной proxy:

   ```bash
   gsettings get org.gnome.system.proxy mode
   gsettings get org.gnome.system.proxy.http host
   gsettings get org.gnome.system.proxy.http port
   gsettings get org.gnome.system.proxy.socks host
   gsettings get org.gnome.system.proxy.socks port
   ```

   Адрес должен быть loopback, а порт — порт активной сессии KitsuRay. Для проверки стороннего приложения используйте приложение, настроенное на системный proxy. `curl` сам по себе не читает настройки GSettings; явный `curl --proxy socks5h://127.0.0.1:<порт> https://api.ipify.org` проверяет SOCKS-туннель, но не чтение desktop-настроек самим curl.

5. Выключите системный режим. Сверьте все значения GSettings с записью шага 1: должны восстановиться именно прежние значения, включая `mode`, адреса, порты и `ignore-hosts`.
6. Повторите включение и отключите соединение кнопкой KitsuRay. Системные значения также должны вернуться к исходным. Проверьте переключение сервера в режиме «Система»: proxy должен указывать на новый активный порт без разрыва соединения.
7. Ошибка helper/неподдерживаемая среда или отсутствие прав должны оставить переключатель в прежнем положении и показать сообщение. Проверяйте после теста, что `gsettings get org.gnome.system.proxy mode` снова совпадает с исходным значением.

Не проводите проверку на рабочей сети, если не можете восстановить её исходные proxy-настройки вручную.

## Ручная проверка tray-панели

1. После установки или обновления пакета щёлкните значок tray: панель должна открыться сразу, без нативного меню и браузера, в компактном GTK окне. Проверьте, что при обновлении старый процесс tray заменяется новой версией.
2. Откройте KitsuRay в нескольких Chromium-профилях и добавьте подписки/серверы. Серверы должны появиться в панели, повторяющиеся по адресу узлы — отображаться одной записью.
3. Выберите сервер и включите системный proxy в панели. Убедитесь, что переключатель в расширении обновился, а GSettings указывает на loopback и порт активного tray core. Выключите proxy в расширении и проверьте, что панель тоже показывает отключённое состояние и GSettings восстановил исходные значения. Повторите наоборот: включите из расширения, выключите в панели.
4. Включите proxy снова, выберите другой узел и убедитесь, что системный proxy переключился на порт новой tray-сессии. Дождитесь автоматического теста выбранного сервера, затем выполните «Проверить все»; проверьте прогресс и сохранённые ping/speed после повторного открытия панели.
5. Настройте интервал автопроверки (5–240 минут, по умолчанию 15) и проверьте отдельное отключение автопроверки.
6. При включённом proxy нажмите «Выход» в панели. Исходные системные proxy-настройки должны восстановиться, worker/service и core-процессы остановиться; регистрация автозапуска остаётся. Новое подключение из браузера должно быть заблокировано до ручного повторного запуска tray. Если ОС запросит права для остановки systemd/launchd службы, подтвердите запрос; отказ должен быть показан как ошибка.
7. Повторно запустите tray и проверьте, что worker и подключение снова доступны, а серверы и кэш измерений сохранены.
8. Нажмите значок трея: GTK-панель должна открыться рядом с ним. Переключитесь в другое окно: панель должна остаться открытой; закройте её крестиком окна.
9. Сверьте панель с макетом: статус прокси, сервер, ping/speed, время последней проверки, автопроверка, интервал, действия и версия должны быть видны в компактном окне.
10. Проверьте соседнее с треем размещение на Linux/X11, Windows и macOS. На Wayland координаты задаёт композитор, поэтому точное положение не гарантируется.
11. Проверьте About и Update Manager, сохранение языка/темы, выбор папки распакованного расширения и показ ошибки при отказе в правах.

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
