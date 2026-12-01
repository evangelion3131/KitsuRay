[English](README.md) · [Русский](REAME.ru.md) · **简体中文** · [Türkçe](README.tr.md) · [Español](README.es.md) · [Português (Brasil)](README.pt_BR.md) · [Tiếng Việt](README.vi.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="KitsuRay 标志">

# KitsuRay

**仅代理浏览器流量，不影响其他应用**

适用于 Chrome、Brave 和 Chromium 的轻量代理客户端。

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square)](https://github.com/evangelion3131/vless-extension/releases/latest) · [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)

<img src="public/screenshot.png" width="720" alt="KitsuRay 截图">
</div>

## 功能

- 通过订阅或代理链接添加服务器。
- 支持 VLESS、VMess、Trojan、Shadowsocks、SOCKS5、HTTP(S)、Hysteria、TUIC、AnyTLS 等协议。
- 使用 Xray、sing-box 或 Mihomo 连接；可测量延迟和速度。
- 按网站设置直连例外，并提供 DNS/WebRTC 防泄漏保护。
- 仅修改浏览器代理设置，不更改系统网络。
- 后台 Worker、系统托盘和更新管理器。

## 安装

需要安装桌面 Helper/Worker 和浏览器扩展两部分。

1. 从[最新版本](https://github.com/evangelion3131/vless-extension/releases)下载 Windows `.msi`、macOS `.pkg` 或 Linux Mint/Ubuntu/Debian `.deb` 并安装。
2. 从 [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)安装扩展。
3. 完全重启浏览器，然后从扩展栏打开 KitsuRay。

## 使用

添加订阅 URL 或单个代理链接，选择服务器并点击“连接”。“检查我的 IP”可查看浏览器的出口 IP。要让某个网站直连，请使用“将此网站加入例外”。

协议支持和传输方式因核心而异；不兼容的配置会明确提示。启用防护时，WebRTC UDP 直连会受限，部分通话可能无法使用。网站例外会直接连接，不经过代理。

## 安全

订阅 URL 和代理配置包含连接凭据，请勿分享。防护仅适用于浏览器流量，不影响系统级网络。Chrome 116 或更高版本。Windows/macOS 安装包可能显示未签名警告；请仅从官方 Releases 下载。

## 开发

参见[技术文档](docs/README.md)。构建需要 [Go 1.21+](https://go.dev/dl/)：

```bash
cd helper
go test ./...
```

[源代码](https://github.com/evangelion3131/vless-extension) · [所有版本](https://github.com/evangelion3131/vless-extension/releases) · [许可证](LICENSE)
