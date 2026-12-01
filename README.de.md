[English](README.md) · [Русский](REAME.ru.md) · [简体中文](README.zh_CN.md) · [Türkçe](README.tr.md) · [Español](README.es.md) · [Português (Brasil)](README.pt_BR.md) · [Tiếng Việt](README.vi.md) · [Bahasa Indonesia](README.id.md) · **Deutsch**

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="KitsuRay-Logo">

# KitsuRay

**Privater Proxy nur für den Browser**

Schlanker Proxy-Client für Chrome, Brave und Chromium. Andere Apps verwenden weiterhin die normale Systemverbindung.

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square)](https://github.com/evangelion3131/vless-extension/releases/latest) · [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)

<img src="public/screenshot.png" width="720" alt="KitsuRay-Screenshot">
</div>

## Funktionen

- Server per Abo-URL oder Proxy-Link hinzufügen.
- Unterstützt VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S), Hysteria, TUIC, AnyTLS und mehr.
- Xray, sing-box oder Mihomo verwenden; Latenz und Downloadgeschwindigkeit messen.
- Website-Ausnahmen und Schutz vor DNS-/WebRTC-Leaks.
- Ändert nur den Browser-Proxy, nicht die Systemnetzwerkeinstellungen.
- Hintergrund-Worker, Taskleistensymbol und Update-Manager.

## Installation

Installiere den Desktop-Helper/Worker und die Browser-Erweiterung.

1. Lade das passende Paket von den [neuesten Releases](https://github.com/evangelion3131/vless-extension/releases): `.msi` für Windows, `.pkg` für macOS oder `.deb` für Linux Mint/Ubuntu/Debian.
2. Installiere die Erweiterung aus dem [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff).
3. Beende den Browser vollständig, starte ihn neu und öffne KitsuRay über die Erweiterungsleiste.

## Verwendung

Füge eine Abo-URL oder einen Proxy-Link hinzu, wähle einen Server und klicke auf **Verbinden**. Mit **Meine IP prüfen** kannst du die externe Browser-IP anzeigen. Füge eine Website zu den Ausnahmen hinzu, wenn sie direkt verbunden werden soll.

Protokolle und Transports hängen vom gewählten Kern ab; inkompatible Konfigurationen werden ausdrücklich abgelehnt. Bei aktivem Schutz ist direktes WebRTC-UDP eingeschränkt, wodurch manche Anrufe nicht funktionieren können. Ausnahmen verbinden sich direkt.

## Sicherheit

Abo-URLs und Proxy-Konfigurationen enthalten Zugangsdaten – teile sie nicht. Der Schutz gilt nur für Browserverkehr, nicht für das System. Erfordert Chrome 116 oder neuer. Installer können unsigniert sein; lade sie nur von den offiziellen Releases herunter.

## Entwicklung

Weitere Informationen findest du in der [technischen Dokumentation](docs/README.md). Für den Build wird [Go 1.21+](https://go.dev/dl/) benötigt:

```bash
cd helper
go test ./...
```

[Quellcode](https://github.com/evangelion3131/vless-extension) · [Releases](https://github.com/evangelion3131/vless-extension/releases) · [Lizenz](LICENSE)
