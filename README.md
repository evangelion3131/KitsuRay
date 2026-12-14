[**English**](README.md) · [Русский](REAME.ru.md) · [简体中文](README.zh_CN.md) · [Türkçe](README.tr.md) · [Español](README.es.md) · [Português (Brasil)](README.pt_BR.md) · [Tiếng Việt](README.vi.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="KitsuRay logo">

# KitsuRay

**A private proxy for your browser or entire system**

A lightweight proxy client for Chrome, Brave, and Chromium.<br>
Connect to your proxy servers from Chromium, or route all desktop traffic through the system proxy mode.

<br>

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square&color=047857&labelColor=1F2937&label=release)](https://github.com/evangelion3131/vless-extension/releases/latest)
[![Platform](https://img.shields.io/badge/platform-Windows%20%C2%B7%20macOS%20%C2%B7%20Linux-047857?style=flat-square&labelColor=1F2937)](#installation)
[![Browser](https://img.shields.io/badge/Chromium-116%2B-047857?style=flat-square&labelColor=1F2937&logo=googlechrome&logoColor=white)](#installation)
[![Protocols](https://img.shields.io/badge/VLESS%20%C2%B7%20VMess%20%C2%B7%20Trojan%20%C2%B7%20SS-047857?style=flat-square&labelColor=1F2937&label=protocols)](#supported-protocols)
[![License](https://img.shields.io/badge/license-open%20source-047857?style=flat-square&labelColor=1F2937)](LICENSE)

<br>

| Platform | Downloads |
|---|---|
| Linux | [DEB x64 / ARM64](https://github.com/evangelion3131/vless-extension/releases/latest) · [Portable x64 / ARM64](https://github.com/evangelion3131/vless-extension/releases/latest) |
| Windows | [MSI x64](https://github.com/evangelion3131/vless-extension/releases/latest) · [Portable x64](https://github.com/evangelion3131/vless-extension/releases/latest) |
| macOS | [PKG Intel / Apple Silicon](https://github.com/evangelion3131/vless-extension/releases/latest) |
| Browser extension | [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff) · [ZIP](https://github.com/evangelion3131/vless-extension/releases/latest) |

[All releases](https://github.com/evangelion3131/vless-extension/releases) · [Installation](#installation) · [Usage](#usage) · [FAQ](#faq) · [Development](#development)

<br>

<img src="public/screenshot.png" width="720" alt="KitsuRay screenshot">

</div>

---

## About

`KitsuRay` routes browser traffic through your chosen proxy server. The optional **System proxy** switch can also route traffic from other desktop applications through the active core on Windows, macOS, and Linux.

**Quick start:** add a subscription link → choose a server → click **Connect**.

## Features

| Feature | Description |
|---|---|
| Browser-only proxy | Does not route traffic from other apps |
| Subscriptions | Add a subscription URL or an individual proxy link |
| Multiple protocols | VLESS, VMess, Trojan, Shadowsocks, SOCKS, HTTP, Hysteria, TUIC, AnyTLS, and more |
| Latency and speed tests | Compare servers; test up to 8 concurrently |
| Website bypass | Open selected sites directly without disconnecting other tabs |
| Multiple cores | Xray, sing-box, and Mihomo |
| DNS/WebRTC leak protection | Limits browser DNS prefetch and direct WebRTC UDP while connected |
| Fail-closed | If the Helper disconnects, the browser does not silently switch to a direct connection |
| Background operation | Worker runs in the background; no app window needs to stay open |
| System tray | Dashboard, Update Manager, About Project, Logs, and Exit |

## Installation

KitsuRay has two components:

| Component | Purpose |
|---|---|
| Browser extension | UI, subscriptions, server list, and connection controls |
| KitsuRay Helper / Worker | Connects to servers using Xray, sing-box, or Mihomo |

The desktop installer includes the Helper, Worker, updater, and proxy cores. Install the browser extension separately.

### 1. Install the desktop component

Download the latest installer from [GitHub Releases](https://github.com/evangelion3131/vless-extension/releases):

| OS | Package |
|---|---|
| Windows 10/11 (64-bit) | `.msi` |
| macOS (Intel / Apple Silicon) | `.pkg` |
| Linux Mint / Ubuntu / Debian (amd64 / ARM64) | `.deb` |

- **Windows:** run the downloaded `.msi` and approve the installer prompt.
- **macOS:** open the `.pkg` and follow the installer steps. Packages may not be signed; verify you downloaded them from the official releases page.
- **Linux:** from the download directory, run `sudo apt install ./kitsuray.v*.linux.$(dpkg --print-architecture).deb`, or open the DEB with your package manager.

Portable archives are also available on the releases page.

### 2. Install the browser extension

Install [KitsuRay from the Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff). The browser updates the extension automatically.

### 3. Restart the browser

Completely exit and reopen Chrome/Chromium, then open KitsuRay from the extensions toolbar. The Helper starts in the background with the operating system.

## Usage

1. **Add a subscription:** paste your provider's subscription URL, or add an individual proxy URL such as:

   ```text
   vless://uuid@server.example.com:443?security=tls&type=tcp#MyServer
   ```

2. **Choose a server:** use the latency and speed buttons to compare servers. Tests can be configured in **Settings**.
3. **Connect:** click **Connect** next to a server. Browser traffic will use that proxy.
4. **Check the route:** use **Check my IP** to see the browser's external IP.
5. **Disconnect:** click **Disconnect** to return browser traffic to the regular connection.

Use **Add this website to bypass** to route a site and its subdomains directly. Manage the list in **Settings → Bypass rules**.

### Supported protocols

Supported subscription links include VLESS, VMess, Trojan, Shadowsocks (`ss://`, `shadowsocks://`), SOCKS5, HTTP(S), ShadowsocksR (`ssr://`, `shadowsocksr://`), Hysteria, Hysteria2/Hy2, TUIC, and AnyTLS.

Core support differs:

| Format | Xray | sing-box | Mihomo |
|---|---|---|---|
| VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S) links | Yes | Yes | Yes |
| ShadowsocksR links | No | No | Yes |
| Hysteria/Hysteria2, TUIC, AnyTLS links | No | Yes | Yes |
| Xray JSON profiles | Uses the profile with its local inbound adapted | Converts supported VLESS and Hysteria v2 outbounds | Converts supported VLESS and Hysteria v1/v2 outbounds |

Xray JSON profiles can contain other outbounds that only Xray can run. XHTTP support in sing-box is provided by the Hiddify fork. Transports and optional parameters vary by core; unsupported configurations are explicitly rejected.

### DNS and WebRTC protection

Protection is enabled by default. While connected, the extension disables Chrome DNS prefetch and prevents WebRTC from sending UDP directly; browser settings are restored on disconnect. DNS requests for proxied sites use the local SOCKS5 proxy. Bypass-listed sites intentionally connect directly.

Protection applies only to browser traffic and does not change system network settings. A page may explicitly request DNS prefetch, which can bypass Chrome's prefetch setting. Some WebRTC calls may not work while protection is enabled.

## How it works

```mermaid
flowchart TD
    A["Browser<br/>Chrome / Brave"] -->|"Local SOCKS5"| B["KitsuRay Worker<br/>+ selected core"]
    B -->|"Proxy tunnel"| C["Your server"]
```

KitsuRay changes only the browser's proxy settings; it does not route system-wide traffic.

## FAQ

<details>
<summary><b>The extension cannot connect</b></summary>

- Confirm the desktop Helper is installed and its background service is running.
- Restart the browser after installing the Helper.
- Try another server.

</details>

<details>
<summary><b>Subscriptions do not load</b></summary>

- Check the URL and confirm the subscription is available and not expired.
- Try opening the URL in a regular browser tab.
- Use the refresh button.

</details>

<details>
<summary><b>Connected, but websites do not load</b></summary>

Check the server and port, try another server, and verify your system clock. Time affects TLS and REALITY.

</details>

<details>
<summary><b>Internet stops working after disconnecting</b></summary>

If the Helper connection is lost, the proxy intentionally remains pointed at the local SOCKS5 endpoint to prevent a silent direct-connection fallback. Open KitsuRay and disconnect explicitly; restart the browser if it is unresponsive.

</details>

<details>
<summary><b>Does the app window or terminal need to stay open?</b></summary>

No. The Worker runs in the background as an operating-system service.

</details>

## Limitations and security

- Requires Chrome/Chromium 116 or later.
- Does not automatically select the fastest server.
- Malformed or unknown subscription entries are skipped.
- Xray JSON profiles may contain outbounds that cannot be converted to sing-box or Mihomo; those profiles require Xray.
- sing-box does not support ShadowsocksR; use Mihomo for those links.
- Website bypass rules connect directly; protection does not cover system traffic.
- DNS/WebRTC protection reduces leak risks but cannot guarantee protection in every website/browser scenario.
- WebRTC UDP is restricted while protection is enabled, which may affect calls.
- Windows and macOS installers may show an unsigned-app warning.

KitsuRay is open source. Review or build the code from the [repository](https://github.com/evangelion3131/vless-extension); get official packages from [Releases](https://github.com/evangelion3131/vless-extension/releases).

> **Keep your credentials private:** subscription URLs and proxy configurations contain credentials that may allow others to access your servers.

## Development

See the [technical documentation](docs/README.md) for architecture, packaging, native messaging, proxy cores, and tests.

To open the updater UI for a local installation during development, run:

```bash
kitsuray-updater ui --dir <install-directory>
```

### Project layout

```text
KitsuRay/
├── extension/       # Chrome Extension (Manifest V3)
└── helper/          # Go Native Messaging Worker
    ├── updater/     # Standalone update manager
    ├── install/     # Installers and scripts
    └── trayapp/     # System tray app
```

### Build the Worker

Requires [Go 1.21+](https://go.dev/dl/). The tray dashboard and updater use GTK4 through `gotk4`; Linux builds need GCC, GTK4 development files, and Ayatana AppIndicator development packages.

```bash
cd helper
GOOS=linux GOARCH=amd64 go build -o install/helper .
GOOS=linux GOARCH=arm64 go build -o install/helper .
GOOS=darwin GOARCH=amd64 go build -o install/helper .
GOOS=darwin GOARCH=arm64 go build -o install/helper .
GOOS=windows GOARCH=amd64 go build -ldflags -H=windowsgui -o install/helper.exe .
```

### Tests

Run tests from each Go module:

```bash
(cd helper && go test ./...)
(cd helper/trayapp && go test ./...)
(cd helper/updater && go test ./...)
```

Python source checks:

```bash
python3 helper/packaging/test-download-cores.py
python3 helper/packaging/test-packaging.py
python3 scripts/check-extension-theme-flow.py
python3 scripts/check-extension-theme-tokens.py
```

### Platform services and uninstall

| OS | Background service / data |
|---|---|
| Linux | systemd `kitsuray-worker.service`; data in `/var/lib/kitsuray` |
| macOS | LaunchDaemon `com.kitsuray.worker` |
| Windows | Worker starts at login; data in `%LOCALAPPDATA%\kitsuray` |

Uninstall via your package manager on Linux, run `sudo helper/packaging/uninstall-macos.sh` on macOS, or use **Installed Apps** / the MSI uninstaller on Windows. Linux user data is preserved.

---

<div align="center">

**License:** see [`LICENSE`](LICENSE)

</div>

---

## Star History

<a href="https://www.star-history.com/?repos=evangelion3131%2Fkitsuray&type=date&legend=top-left">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=evangelion3131/kitsuray&type=date&theme=dark&legend=top-left" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=evangelion3131/kitsuray&type=date&legend=top-left" />
   <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=evangelion3131/kitsuray&type=date&legend=top-left" />
 </picture>
</a>
