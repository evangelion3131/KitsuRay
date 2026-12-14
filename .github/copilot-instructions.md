# KitsuRay repository guidance

## Project layout and architecture

- `extension/` is the Chromium Manifest V3 browser extension. `background.js` is the service worker, `popup.html`/`popup.js` implement the popup, and `store.js` owns the `chrome.storage.local` schema and shared mutations. The extension changes Chrome proxy settings only with `scope: "regular"`; it must not route or configure system-wide networking.
- Browser and native-helper communication uses Chrome Native Messaging with a small framed JSON protocol. The primary host name is `com.kitsuray.helper`; `com.vless.eevee.helper` remains as an upgrade-compatibility alias. Protocol compatibility is enforced by `protocolVersion` (`1` in both the extension and helper). The service worker sends commands such as `start`, `stop`, `status`, `fetchSub`, `latency`, and `speed`.
- `helper/` is the main Go Native Messaging host. It can handle requests directly or forward them to the system worker daemon on `127.0.0.1:17837`. The daemon is the background process used by installed packages; direct helper execution is mainly for the native-messaging/browser process.
- `helper/cores.go` and `core_process_*` files isolate Xray, sing-box, and Mihomo differences behind core adapters. Core binaries receive generated configs and a local SOCKS5 inbound on `127.0.0.1`. Xray may consume provider JSON profiles directly; sing-box and Mihomo have separate conversion paths.
- `helper/trayapp/` is the desktop tray application. It starts/opens the updater UI and exposes About/Exit actions. `helper/updater/` is a separate Go module that verifies release metadata and checksums, performs transactional component updates, restarts the worker, and handles OS elevation.
- `helper/packaging/` builds Linux/macOS/Windows installers and portable archives. It also downloads and verifies the sing-box and Mihomo release assets. OS-specific service, native-host, and installer behavior lives in `helper/install/` and `helper/packaging/`.
- There is no JavaScript package manifest or Node build step. The browser extension and packaging/source checks are plain JavaScript and Python.

The browser extension writes proxy, subscription, and ping/speed state to Chrome storage, then applies a local SOCKS5 proxy to the browser only. The native helper starts or forwards to the daemon, which starts the selected core and reports a loopback port. Keep the data flow and OS boundary intact: popup/service worker -> Native Messaging -> helper/daemon -> core -> `127.0.0.1` SOCKS5.

Detailed repository docs live in `docs/`: `architecture.md`, `native-messaging.md`, `proxy-cores.md`, `testing.md`, `themes.md`, `updater.md`, `packaging.md`, and `releases.md`.

## Build, test, and source checks

Go is 1.21+ for all modules. There is no JavaScript package manifest or Node build step.

Run tests from the module containing the code:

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

cd helper/trayapp
go test . -run '^TestName$' -count=1 -v

cd helper/updater
go test . -run '^TestSemver' -count=1 -v
```

Name and package paths differ by module: use `go test . -run '^TestName$'` for package-root tests and `go test ./... -run '^TestName$'` when searching nested packages.

For nested package tests, combine the package path with a focused test name:

```bash
cd helper/updater
go test ./... -run '^TestVerifyChecksum$' -count=1 -v

cd helper/trayapp
go test ./... -run '^TestTrayMenuHasExactlyThreeItems$' -count=1 -v
```

Build the native helper from `helper/`:

```bash
GOOS=linux GOARCH=amd64 go build -o install/helper .
GOOS=linux GOARCH=arm64 go build -o install/helper .
GOOS=darwin GOARCH=amd64 go build -o install/helper .
GOOS=darwin GOARCH=arm64 go build -o install/helper .
GOOS=windows GOARCH=amd64 go build -ldflags -H=windowsgui -o install/helper.exe .
```

Linux tray and updater builds additionally require GCC, GTK4, and Ayatana AppIndicator development libraries:

```bash
sudo apt-get install -y libgtk-4-dev libayatana-appindicator3-dev
```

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

The package and theme checks are source-level checks; run the smallest relevant check while iterating, then the full module or source-check set for cross-cutting changes.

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

For browser-extension-only changes, load `extension/` as an unpacked MV3 extension in Chrome/Chromium. Native-Messaging and proxy behavior require the installed helper or a compatible local helper setup.

## Release preparation and publishing

Only prepare or publish a release when the user asks. If they request a release but do not specify a version, ask which exact `MAJOR.MINOR.PATCH` version to use; do not infer a patch/minor/major bump. Check `extension/manifest.json` and existing tags/releases, then keep the selected version aligned in:

- `extension/manifest.json` (`version` is the extension and helper release-version source);
- `helper/install/KitsuRay.iss` (`AppVersion` is maintained separately);
- the Git tag `vX.Y.Z`, which must equal the helper component version `X.Y.Z`.

Before tagging, update the release-note text in `.github/workflows/build-installers.yml` to describe the actual highlights and improvements in this release. Remove stale bullets, preserve the installation guidance, and do not invent changes. Run relevant tests/build checks, review the final diff, and commit source changes in logical groups; keep generated packages in ignored `dist/`.

The workflow `.github/workflows/build-installers.yml` is triggered by pushing a `v*` tag. It builds Linux amd64/arm64 and Windows x64, creates the GitHub release, and uploads its standard assets and `checksums.txt`. It does not build macOS. Check that the tag/release does not already exist before publishing; for a new release, push the committed branch and then the matching tag:

```bash
git push origin main
git tag -a "v${VERSION}" -m "KitsuRay v${VERSION}"
git push origin "v${VERSION}"
```

Wait for the Actions run to complete successfully and confirm the release assets with `gh release view "v${VERSION}"`. Do not assume macOS artifacts are included just because the release exists.

Build the four macOS release artifacts using the local Mac builder script:

```bash
bash /home/evie/mac_share/build-mac-from-linux.sh
```

The script transfers `helper/` and `extension/` to the Mac build host and places the outputs in `/home/evie/mac_share/`. The four release artifacts are:

```text
kitsuray.v<VERSION>.macos.x64.pkg
kitsuray.v<VERSION>.macos.arm64.pkg
kitsuray.macos.x64.portable.tar.gz
kitsuray.macos.arm64.portable.tar.gz
```

The script also creates component metadata and its own extension archive; do not confuse that archive with the Chrome Web Store package. Check both `components-macos-*.json` files against the release `manifest.json` before attaching the packages.

Create a separate Chrome Web Store ZIP at `dist/kitsuray.extension.chrome_web_store.zip`. Put the contents of `extension/` at the ZIP root, copy `extension/manifest.json` into the archive after removing only its top-level `key` property, and leave the source manifest unchanged. Validate that the archived manifest is version `X.Y.Z`, has no `key`, and is at the ZIP root. The workflow's `kitsuray.extension.zip` is a different asset for manual installation and intentionally retains the key; never replace it with the Chrome Web Store ZIP.

After Actions succeeds, upload the four macOS artifacts and the Chrome Web Store ZIP to the same GitHub release. Update `checksums.txt` as well: start from the current published file, append SHA-256 entries for every newly uploaded artifact using each asset's basename, then upload the updated checksum file with `gh release upload ... --clobber`. Verify that the release lists all five added assets and that the published checksums match the local file. Keep the local build outputs and release ZIP under `dist/` or `/home/evie/mac_share/`; do not commit generated binaries or archives.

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
- Subscription and provider parsing belong in `extension/subscription.js`, `extension/vless.js`, or the helper's proxy/profile parsers, not in core process launch code.
- Runtime state is distinct from durable state: `chrome.storage.local` holds schema-v2 data, `chrome.storage.session` holds transient ping/speed measurements, and helper/daemon data belongs in platform-specific data directories.
- Native protocol changes require matching updates in `extension/background.js`, `helper/main.go`, packaging/native-host manifests, and installer files. A response must remain compatible with protocol version `1` unless the entire versioned protocol is intentionally migrated.
- Release automation verifies that the Git tag matches the helper and manifest component versions, and publishes Linux amd64/arm64 plus Windows x64 artifacts. macOS `.pkg` builds are local because the workflow excludes macOS runners.
- The only intentional direct browser fetch is the IP-check flow. Subscription fetching belongs in `background.js -> callHelper("fetchSub") -> helper`.
- Native-host and proxy-state changes must preserve fail-closed behavior: a local SOCKS5 endpoint remains in the browser if the helper disconnects, and the proxy must never fall back silently to a direct system route.
- The worker daemon owns one core session per Native Messaging `clientId`; each session has its own process, SOCKS5 port, and temporary runtime directory. Start/stop/status/timeout handling must remain isolated by client.
- When changing themes, update `extension/themes/registry.js` and all theme CSS required by the registry, then run both `scripts/check-extension-theme-flow.py` and `scripts/check-extension-theme-tokens.py`.
- Keep OS process, elevation, replacement, tray, and folder-picker code behind the repository's build-tag split. Do not duplicate platform branches in shared files.
