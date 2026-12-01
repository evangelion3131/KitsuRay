[English](README.md) · [Русский](REAME.ru.md) · [简体中文](README.zh_CN.md) · [Türkçe](README.tr.md) · [Español](README.es.md) · [Português (Brasil)](README.pt_BR.md) · **Tiếng Việt** · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md)

---

<div align="center">

<img src="extension/icons/icon128.png" width="112" height="112" alt="Logo KitsuRay">

# KitsuRay

**Proxy riêng chỉ dành cho trình duyệt**

Ứng dụng proxy gọn nhẹ cho Chrome, Brave và Chromium. Các ứng dụng khác vẫn dùng kết nối hệ thống bình thường.

[![Release](https://img.shields.io/github/v/release/evangelion3131/vless-extension?style=flat-square)](https://github.com/evangelion3131/vless-extension/releases/latest) · [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff)

<img src="public/screenshot.png" width="720" alt="Ảnh chụp KitsuRay">
</div>

## Tính năng

- Thêm máy chủ bằng URL đăng ký hoặc liên kết proxy.
- Hỗ trợ VLESS, VMess, Trojan, Shadowsocks, SOCKS5, HTTP(S), Hysteria, TUIC, AnyTLS và các giao thức khác.
- Dùng Xray, sing-box hoặc Mihomo; đo độ trễ và tốc độ tải xuống.
- Quy tắc bỏ qua proxy theo trang web và bảo vệ rò rỉ DNS/WebRTC.
- Chỉ thay đổi proxy của trình duyệt, không thay đổi mạng hệ thống.
- Worker chạy nền, khay hệ thống và trình quản lý cập nhật.

## Cài đặt

Cần cài Helper/Worker trên máy tính và tiện ích mở rộng trình duyệt.

1. Tải và cài `.msi` cho Windows, `.pkg` cho macOS hoặc `.deb` cho Linux Mint/Ubuntu/Debian từ [bản phát hành mới nhất](https://github.com/evangelion3131/vless-extension/releases).
2. Cài tiện ích từ [Chrome Web Store](https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff).
3. Thoát hoàn toàn rồi mở lại trình duyệt, sau đó mở KitsuRay từ thanh tiện ích.

## Sử dụng

Thêm URL đăng ký hoặc liên kết proxy, chọn máy chủ rồi nhấn **Kết nối**. Dùng **Kiểm tra IP** để xem IP bên ngoài của trình duyệt. Thêm trang web vào danh sách ngoại lệ để truy cập trực tiếp.

Giao thức và phương thức truyền được hỗ trợ tùy thuộc vào lõi đã chọn; cấu hình không tương thích sẽ bị từ chối rõ ràng. Khi bật bảo vệ, WebRTC UDP trực tiếp bị hạn chế nên một số cuộc gọi có thể không hoạt động. Trang nằm trong danh sách ngoại lệ sẽ kết nối trực tiếp.

## Bảo mật

URL đăng ký và cấu hình proxy có chứa thông tin xác thực; không chia sẻ chúng. Bảo vệ chỉ áp dụng cho lưu lượng trình duyệt, không bao gồm lưu lượng hệ thống. Yêu cầu Chrome 116 trở lên. Trình cài đặt có thể chưa được ký; chỉ tải từ trang phát hành chính thức.

## Phát triển

Xem [tài liệu kỹ thuật](docs/README.md). Cần [Go 1.21+](https://go.dev/dl/) để biên dịch:

```bash
cd helper
go test ./...
```

[Mã nguồn](https://github.com/evangelion3131/vless-extension) · [Bản phát hành](https://github.com/evangelion3131/vless-extension/releases) · [Giấy phép](LICENSE)
