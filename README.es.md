[English](README.md) · [Русский](REAME.ru.md) · [简体中文](README.zh_CN.md) · [Türkçe](README.tr.md) · **Español** · [Português (Brasil)](README.pt_BR.md) · [Tiếng Việt](README.vi.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="Logotipo de KitsuRay">

# KitsuRay

**Proxy privado solo para el navegador**

Cliente proxy ligero para Chrome, Brave y Chromium. No modifica la conexión de otras aplicaciones.

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square)](https://github.com/evangelion3131/vless-extension/releases/latest) · [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)

<img src="public/screenshot.png" width="720" alt="Captura de KitsuRay">
</div>

## Funciones

- Añade servidores mediante una URL de suscripción o un enlace proxy.
- Compatible con VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S), Hysteria, TUIC, AnyTLS y más.
- Usa Xray, sing-box o Mihomo; mide latencia y velocidad de descarga.
- Reglas de bypass por sitio y protección contra fugas DNS/WebRTC.
- Solo cambia el proxy del navegador; no modifica la red del sistema.
- Worker en segundo plano, bandeja del sistema y gestor de actualizaciones.

## Instalación

Necesitas instalar el Helper/Worker de escritorio y la extensión del navegador.

1. Descarga e instala el `.msi` para Windows, `.pkg` para macOS o `.deb` para Linux Mint/Ubuntu/Debian desde [la última versión](https://github.com/evangelion3131/vless-extension/releases).
2. Instala la extensión desde [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff).
3. Cierra completamente y vuelve a abrir el navegador; después abre KitsuRay desde la barra de extensiones.

## Uso

Añade una URL de suscripción o un enlace proxy, selecciona un servidor y pulsa **Conectar**. Usa **Comprobar mi IP** para ver la IP de salida del navegador. Añade un sitio a las excepciones para conectarte directamente.

La compatibilidad de protocolos y transportes depende del núcleo seleccionado; las configuraciones incompatibles se rechazan explícitamente. Con la protección activa, WebRTC UDP directo queda restringido y algunas llamadas podrían no funcionar. Los sitios excluidos se conectan directamente.

## Seguridad

Las URLs de suscripción y las configuraciones proxy incluyen credenciales: no las compartas. La protección solo cubre el tráfico del navegador, no el del sistema. Se requiere Chrome 116 o posterior. Los instaladores pueden no estar firmados; descárgalos solo desde las versiones oficiales.

## Desarrollo

Consulta la [documentación técnica](docs/README.md). Para compilar se requiere [Go 1.21+](https://go.dev/dl/):

```bash
cd helper
go test ./...
```

[Código fuente](https://github.com/evangelion3131/vless-extension) · [Versiones](https://github.com/evangelion3131/vless-extension/releases) · [Licencia](LICENSE)
