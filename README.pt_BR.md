[English](README.md) · [Русский](REAME.ru.md) · [简体中文](README.zh_CN.md) · [Türkçe](README.tr.md) · [Español](README.es.md) · **Português (Brasil)** · [Tiếng Việt](README.vi.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="Logotipo do KitsuRay">

# KitsuRay

**Proxy privado somente para o navegador**

Cliente proxy leve para Chrome, Brave e Chromium. Os outros aplicativos continuam usando a conexão normal.

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square)](https://github.com/evangelion3131/vless-extension/releases/latest) · [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)

<img src="public/screenshot.png" width="720" alt="Captura de tela do KitsuRay">
</div>

## Recursos

- Adicione servidores por URL de assinatura ou link proxy.
- Compatível com VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S), Hysteria, TUIC, AnyTLS e outros.
- Use Xray, sing-box ou Mihomo; meça latência e velocidade de download.
- Exceções por site e proteção contra vazamentos de DNS/WebRTC.
- Altera somente o proxy do navegador, sem modificar a rede do sistema.
- Worker em segundo plano, bandeja do sistema e gerenciador de atualizações.

## Instalação

Instale o Helper/Worker para desktop e a extensão do navegador.

1. Baixe e instale o `.msi` para Windows, `.pkg` para macOS ou `.deb` para Linux Mint/Ubuntu/Debian na [versão mais recente](https://github.com/evangelion3131/vless-extension/releases).
2. Instale a extensão pela [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff).
3. Feche o navegador completamente, abra novamente e inicie o KitsuRay na barra de extensões.

## Uso

Adicione uma URL de assinatura ou link proxy, escolha um servidor e clique em **Conectar**. Use **Verificar meu IP** para conferir o IP externo do navegador. Para acessar um site diretamente, adicione-o às exceções.

A compatibilidade de protocolos e transportes varia conforme o núcleo; configurações incompatíveis são recusadas explicitamente. Com a proteção ativa, o UDP direto do WebRTC é restringido e algumas chamadas podem não funcionar. Sites nas exceções conectam-se diretamente.

## Segurança

URLs de assinatura e configurações proxy contêm credenciais; não as compartilhe. A proteção vale somente para o tráfego do navegador, não para o sistema. Requer Chrome 116 ou superior. Os instaladores podem não ter assinatura; baixe-os somente nas versões oficiais.

## Desenvolvimento

Consulte a [documentação técnica](docs/README.md). A compilação requer [Go 1.21+](https://go.dev/dl/):

```bash
cd helper
go test ./...
```

[Código-fonte](https://github.com/evangelion3131/vless-extension) · [Versões](https://github.com/evangelion3131/vless-extension/releases) · [Licença](LICENSE)
