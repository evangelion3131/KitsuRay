[English](README.md) · [Русский](REAME.ru.md) · [简体中文](README.zh_CN.md) · [Türkçe](README.tr.md) · [Español](README.es.md) · [Português (Brasil)](README.pt_BR.md) · [Tiếng Việt](README.vi.md) · **Bahasa Indonesia** · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="Logo KitsuRay">

# KitsuRay

**Proxy privat khusus untuk browser**

Klien proxy ringan untuk Chrome, Brave, dan Chromium. Aplikasi lain tetap menggunakan koneksi sistem seperti biasa.

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square)](https://github.com/evangelion3131/vless-extension/releases/latest) · [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)

<img src="public/screenshot.png" width="720" alt="Tangkapan layar KitsuRay">
</div>

## Fitur

- Tambahkan server melalui URL langganan atau tautan proxy.
- Mendukung VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S), Hysteria, TUIC, AnyTLS, dan lainnya.
- Gunakan Xray, sing-box, atau Mihomo; ukur latensi dan kecepatan unduh.
- Aturan bypass per situs dan perlindungan kebocoran DNS/WebRTC.
- Hanya mengubah proxy browser, tidak mengubah jaringan sistem.
- Worker latar belakang, baki sistem, dan pengelola pembaruan.

## Instalasi

Pasang Helper/Worker desktop dan ekstensi browser.

1. Unduh dan pasang `.msi` untuk Windows, `.pkg` untuk macOS, atau `.deb` untuk Linux Mint/Ubuntu/Debian dari [rilis terbaru](https://github.com/evangelion3131/vless-extension/releases).
2. Pasang ekstensi dari [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff).
3. Tutup browser sepenuhnya, buka kembali, lalu jalankan KitsuRay dari bilah ekstensi.

## Penggunaan

Tambahkan URL langganan atau tautan proxy, pilih server, lalu klik **Hubungkan**. Gunakan **Periksa IP saya** untuk melihat IP eksternal browser. Tambahkan situs ke daftar pengecualian agar terhubung langsung.

Dukungan protokol dan transport bergantung pada core yang dipilih; konfigurasi yang tidak kompatibel akan ditolak dengan jelas. Saat perlindungan aktif, WebRTC UDP langsung dibatasi sehingga beberapa panggilan mungkin tidak berfungsi. Situs yang dikecualikan terhubung langsung.

## Keamanan

URL langganan dan konfigurasi proxy berisi kredensial; jangan bagikan. Perlindungan hanya mencakup lalu lintas browser, bukan sistem. Membutuhkan Chrome 116 atau lebih baru. Installer mungkin belum ditandatangani; unduh hanya dari halaman rilis resmi.

## Pengembangan

Lihat [dokumentasi teknis](docs/README.md). Build membutuhkan [Go 1.21+](https://go.dev/dl/):

```bash
cd helper
go test ./...
```

[Kode sumber](https://github.com/evangelion3131/vless-extension) · [Rilis](https://github.com/evangelion3131/vless-extension/releases) · [Lisensi](LICENSE)
