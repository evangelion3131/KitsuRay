# vless-eevee repository guidance

## Project layout and architecture

- `extension/` is the Chromium Manifest V3 browser extension. `background.js` is the service worker, `popup.html`/`popup.js` implement the popup, and `store.js` owns the `chrome.storage.local` schema and shared mutations. The extension changes Chrome proxy settings only with `scope: "regular"`; it must not route or configure system-wide networking.
- Browser and native-helper communication uses Chrome Native Messaging with a small framed JSON protocol. The stable host name is `com.vless.eevee.helper`, and protocol compatibility is enforced by `protocolVersion` (`1` in both the extension and helper). The service worker sends commands such as `start`, `stop`, `status`, `fetchSub`, `latency`, and `speed`.
- `helper/` is the main Go Native Messaging host. It can handle requests directly or forward them to the system worker daemon on `127.0.0.1:17837`. The daemon is the background process used by installed packages; direct helper execution is mainly for the native-messaging/browser process.
- `helper/cores.go` and `core_process_*` files isolate Xray, sing-box, and Mihomo differences behind core adapters. Core binaries receive generated configs and a local SOCKS5 inbound on `127.0.0.1`. Xray may consume provider JSON profiles directly; sing-box and Mihomo have separate conversion paths.
- `helper/trayapp/` is the desktop tray application. It starts/opens the updater UI and exposes About/Exit actions. `helper/updater/` is a separate Go module that verifies release metadata and checksums, performs transactional component updates, restarts the worker, and handles OS elevation.
- `helper/packaging/` builds Linux/macOS/Windows installers and portable archives. It also downloads and verifies the sing-box and Mihomo release assets. OS-specific service, native-host, and installer behavior lives in `helper/install/` and `helper/packaging/`.
- There is no JavaScript package manifest or Node build step. The browser extension and packaging/source checks are plain JavaScript and Python.

## Build, test, and source checks

Go is 1.21+ for all modules. Run tests from the module containing the code:

```bash
cd helper
go test ./...

cd helper/trayapp
go test ./...

cd helper/updater
go test ./...
```

Run one Go test instead of the full module suite:

```bash
cd helper
go test . -run '^TestBuildXrayConfigFromLink$' -count=1 -v

cd helper/updater
go test . -run '^TestSemver' -count=1 -v
```

Name and package paths differ by module; use `go test . -run '^TestName$'` for package-root tests and `go test ./... -run '^TestName$'` when searching nested packages.

Optional real-core integration test (Linux amd64/arm64, downloads cores):

```bash
helper/packaging/test-real-speed.sh
```

Python source/unit checks:

```bash
python3 helper/packaging/test-download-cores.py
python3 helper/packaging/test-download-cores.py CoreReleaseAssetTests.test_normalizes_hiddify_release_tag_for_semver
python3 helper/packaging/test-packaging.py
python3 scripts/check-extension-theme-flow.py
python3 scripts/check-extension-theme-tokens.py
```

Format Go code with `gofmt -w` on changed `.go` files. There is no repository-configured JavaScript, Python, or Go linter; `go vet ./...` can be run separately inside each Go module.

Installer builds are network-dependent and platform-specific:

```bash
helper/packaging/build-linux-deb.sh amd64
helper/packaging/build-linux-deb.sh arm64
helper/packaging/build-macos-pkg.sh amd64
helper/packaging/build-macos-pkg.sh arm64
pwsh -File helper/packaging/build-windows-msi.ps1
```

The Linux build script also creates a portable archive and writes `dist/components-linux-<arch>.json`. The Windows and macOS scripts similarly write release artifacts under `dist/`. GitHub Actions builds Linux amd64/arm64 and Windows x64; macOS packages are intentionally built locally.

## Repository conventions

- Preserve the Chrome/MV3 constraint: direct extension fetches are intentionally limited. Subscription downloads go through `background.js -> callHelper("fetchSub") -> helper HTTP fetch`; only the IP-check flow should use direct `fetch()`.
- Shared popup/service-worker mutations in `chrome.storage.local` must use `loadAll()` and `mutate()` from `store.js`, and cross-context reads/writes must preserve the `schemaVersion: 2` shape. `mutate()` uses Web Locks to serialize these changes.
- The server identity is split by full and loose keys: `serverKey()` identifies a server exactly, while `looseKey()` survives provider renaming. Do not replace or merge these identities casually.
- Keep the native protocol and its current host name aligned across `extension/background.js`, `helper/main.go`, packaging manifests, and installer native-host files. When changing protocol fields, update protocol/version checks on both sides.
- Keep provider JSON/YAML and subscription parsing behavior separate from core launch code. Adapter implementations in `helper/cores.go` should validate unsupported transports explicitly rather than silently omitting parameters.
- Config/profile metadata uses `outboundTag`, `outboundIndex`, `nodeKey`, `nodeIndex`, and `configProfile`. Preserve these fields when selecting or minimizing an Xray profile for a latency/speed measurement.
- OS-specific Go implementations use build tags (for example `//go:build windows` or `//go:build !windows`) for process, elevation, replacement, tray, and folder-picker behavior. Match the existing split when adding platform behavior.
- Runtime binaries, geo databases, generated core configs, logs, `dist/`, and local key material are ignored. Do not add credentials or proxy subscriptions to source. The signing PEM and downloaded `*.dat`/core binaries belong only in local or release workflows.
- Theme support is data-driven through `extension/themes/registry.js`. Adding or changing themes requires updating theme CSS and running both theme checks. Theme persistence must remain usable across `chrome.storage.sync` and `chrome.storage.local`.
- `extension/manifest.json` is the source of the helper/extension release version. Packaging scripts read that version and pass it into Go builds with `main.appVersion`; release tag and component versions must remain consistent.
