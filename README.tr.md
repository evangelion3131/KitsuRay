[English](README.md) · [Русский](REAME.ru.md) · [简体中文](README.zh_CN.md) · **Türkçe** · [Español](README.es.md) · [Português (Brasil)](README.pt_BR.md) · [Tiếng Việt](README.vi.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="KitsuRay logosu">

# KitsuRay

**Yalnızca tarayıcı trafiği için özel proxy**

Chrome, Brave ve Chromium için hafif proxy istemcisi. Diğer uygulamaların bağlantısını değiştirmez.

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square)](https://github.com/evangelion3131/vless-extension/releases/latest) · [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)

<img src="public/screenshot.png" width="720" alt="KitsuRay ekran görüntüsü">
</div>

## Özellikler

- Abonelik URL'si veya proxy bağlantısıyla sunucu ekleyin.
- VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S), Hysteria, TUIC, AnyTLS ve daha fazlası.
- Xray, sing-box veya Mihomo kullanın; gecikme ve indirme hızını ölçün.
- Site bazlı bypass kuralları ve DNS/WebRTC sızıntı koruması.
- Yalnızca tarayıcı proxy ayarlarını değiştirir; sistem ağını etkilemez.
- Arka plan Worker'ı, sistem tepsisi ve güncelleme yöneticisi.

## Kurulum

Masaüstü Helper/Worker ve tarayıcı eklentisi birlikte gerekir.

1. [Son sürümden](https://github.com/evangelion3131/vless-extension/releases) Windows `.msi`, macOS `.pkg` veya Linux Mint/Ubuntu/Debian `.deb` paketini indirip kurun.
2. [Chrome Web Store'dan](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff) eklentiyi yükleyin.
3. Tarayıcıyı tamamen kapatıp yeniden açın ve KitsuRay'i eklentiler menüsünden çalıştırın.

## Kullanım

Abonelik URL'si veya tek bir proxy bağlantısı ekleyin, sunucuyu seçin ve **Bağlan**'a tıklayın. Tarayıcının çıkış IP'sini kontrol etmek için **IP'mi kontrol et** seçeneğini kullanın. Bir siteyi doğrudan açmak için bypass listesine ekleyin.

Protokol ve taşıma desteği seçilen çekirdeğe bağlıdır; uyumsuz ayarlar açıkça reddedilir. Koruma açıkken WebRTC UDP doğrudan bağlantısı kısıtlanır ve bazı aramalar çalışmayabilir. Bypass edilen siteler proxy kullanmadan bağlanır.

## Güvenlik

Abonelik URL'leri ve proxy yapılandırmaları erişim bilgileri içerir; bunları paylaşmayın. Koruma yalnızca tarayıcı trafiği içindir ve sistem ağını kapsamaz. Chrome 116 veya üzeri gerekir. Kurulum paketleri imzasız olabilir; indirmeleri yalnızca resmi Releases sayfasından alın.

## Geliştirme

[Teknik belgelere](docs/README.md) bakın. Derleme için [Go 1.21+](https://go.dev/dl/) gerekir:

```bash
cd helper
go test ./...
```

[Kaynak kodu](https://github.com/evangelion3131/vless-extension) · [Sürümler](https://github.com/evangelion3131/vless-extension/releases) · [Lisans](LICENSE)
