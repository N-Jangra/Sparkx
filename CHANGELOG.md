# Changelog

All notable changes to SparkX are documented in this file.

## [0.4.0] - 2026-12-23

### Added

- **Android app** that runs SparkX on the phone and saves received files to `Downloads/SparkX`.
- **Desktop window**, `sparkx gui`: GTK/WebKit on Linux, an Edge or Chrome app window on Windows.
- **Device-to-device transfers** between SparkX installs, with an accept prompt on the receiver.
- **Hotspot support** for phone-to-phone and phone-to-computer transfers.
- **`sparkx send --compress`** and a matching "Compress transfers" setting.
- **Save folder** and gallery folder choice on the host, remembered between runs.
- **Packaging**: `make package-deb`, `-rpm`, `-linux`, `-windows`, `-macos`, `-android` and `-all`; a desktop menu entry and app icon.
- [docs/CLI.md](docs/CLI.md): every command with examples.
- **Device identity:** each device has a code; check it once to trust the device. Its key is then required on every request, and `sparkx send --code` refuses any other.
- **Add by address**, for networks where discovery fails.
- **QR code** of the address other devices open.
- **`sparkx tui`**, a terminal interface.
- **Smaller Android APK** (11 MB): phone processors only, stripped and compressed.
- **Android background service** with a notification, so transfers continue when you switch apps.
- **Homebrew formula** (`make package-homebrew`) and an MIT `LICENSE` file.

### Changed

- `make` now puts binaries in `bin/` and packages in `dist/`.
- `sparkx send` waits for the receiver to accept, and reports the bytes the receiver has stored.
- `sparkx receive` saves incoming transfers without a prompt.
- Received files go straight to their destination (`Downloads/SparkX` by default) instead of a staging folder first.
- Files for this device no longer show as done before they are saved.
- Many small files are saved in parallel, which is much faster.
- Auto-accept now only applies to trusted devices.
- The write buffer adapts to the speed of the storage, replacing the "Chunk Size" setting, which had no effect.
- Web UI: settings on one page per entry, a full transfer screen with per-file progress, history cards, larger radar and buttons, animations.

### Fixed

- Devices did not find each other over a phone hotspot.
- The shared address could be a mobile-data, VM or VPN address, and did not update when the network changed.
- Two phones with the same name ignored each other.
- A text sent from the command line showed no prompt and blocked later requests.
- Android's Back button closed the app from any page.
- Copying text on Android.

### Security

- Other websites can no longer call SparkX from your browser (origin and host checks, content security policy).
- Removed the older file and text API, through which anyone on the network could write files.
- Settings, app downloads and guest management only work on the host itself.
- Only the intended receiver can accept or reject a transfer.
- File names and sizes are validated.
- Updated Go toolchain and libraries to fix known vulnerabilities.

### Removed

- Unused code: chunked and resumable transfers, QUIC, the old trust store and AES code, and the older `/send`, `/text`, `/receive`, `/accept`, `/transfer/*` API and `POST /peers`.
- `--chunk-size` and `SPARKX_CHUNK_SIZE`.
- The "AES-256-GCM Encryption" switch. It did not encrypt anything. Transfers are protected by TLS.

## [0.3.0] - 2026-02-24

### Added

- **Web UI overhaul** with mobile-first layout, bottom nav, and dedicated views for Receive, Send, History, Transfer, Tunnel, and Settings.
- **Radar-based device selection** flow for Send: file selection step → radar scan step → click device to send.
- **Transfer view** with always-available Cancel, Done enabled on completion, live speed/progress, and file list.
- **Text transfers** in the web UI (no `.txt` file): receive as text with copy button, sender also sees text + copy.
- **Apps picker**: list installed apps (best-effort) and stage for transfer, plus file-picker fallback for APK/IPA/EXE/DMG/AppImage.
- **Tunnel management**: view connected tunnel devices and block/end connections.
- **Settings expansion**: auto-accept, PIN protection, media gallery folder, protocol/chunk selects, themes, language select, server port + discovery timeout, and firewall help modal.
- **Server control APIs**: `/api/server-info`, `/api/server-settings`, `/api/tls-toggle`, `/api/tunnel/*`, `/api/apps`.

### Changed

- **Send flow** restructured to staged files list (remove individual items / clear all) and a two-step UI.
- **History** consolidated into a single list with Send/Receive tags and Clear All.
- **Server info** now includes port and discovery timeout; fingerprint population improved.

### Fixed

- Web UI now updates after protocol changes without manual URL edits.
- Transfer text handling in web UI now displays and is copyable.

## [0.2.0] - 2026-02-18

### Added

- **Web Frontend**: Built-in browser-based SPA served at the tunnel URL. No installation needed on client devices.
  - Split **Send/Receive panels** with distinct visual identity (purple = send, green = receive).
  - Sidebar with discovered devices, connected browsers, and save settings.
  - Drag & drop file sending with peer selection.
  - Real-time **transfer progress** with progress bar, percentage, speed, and size on both sender and receiver sides.
  - Transfer request **modal** showing file name, size, type, and sender — accept or reject before upload begins.
  - **Auto-save**: Files automatically download on completion. Configurable via toggle in sidebar (persisted in localStorage).
  - **File System Access API** support: Choose a custom save folder on Chrome/Edge. Files write directly to the chosen directory.
  - Received files list with "Saved" badge and re-download button.
  - WebSocket-based real-time communication (peer list, transfer orchestration, progress broadcast).
  - Toast notifications and audio notification on incoming transfer.
- **Two-phase transfer flow**: Sender sends metadata first, receiver reviews and accepts/rejects, then upload begins.
- **Web API endpoints**: `POST /api/request-transfer/{peerID}`, `POST /api/upload/{transferID}`, `GET /api/download/{transferID}/{fileName}`, `GET /ws`.
- **Embedded assets**: Web frontend bundled into the binary via `go:embed`.

### Fixed

- **FileList bug**: Fixed a critical bug where `FileList` references became stale after clearing the file input. Files are now copied into a stable Array before the async upload flow, preventing 0-byte uploads.
- **Upload validation**: Server now rejects uploads with 0 bytes instead of falsely marking them complete.
- **Multipart parsing**: Switched from manual `mime.ParseMediaType` + `multipart.NewReader` to `r.MultipartReader()` for more reliable form handling.

### Changed

- Updated architecture diagram to include `web` package.
- Updated project structure documentation to include `internal/web/`.
- Improved CSS with refined dark theme, better spacing, and responsive design.

---

## [0.1.0] - 2026-02-18

### Added

- **Bootstrap**: Go module, CLI entry point, config from flags/env, structured logging, HTTP server, `/health` endpoint.
- **Discovery**: mDNS announcer and browser via zeroconf (`_sparkx._tcp`), UDP broadcast fallback, in-memory peer registry with TTL cleanup, `GET /peers` and `POST /peers` endpoints.
- **TLS**: Self-signed ECDSA certificate generation, HTTPS-only server, SHA-256 fingerprint display.
- **Transfer API**: `POST /send` (multipart file upload), `POST /text` (text transfer), `GET /receive/{id}` (download), `POST /accept/{id}` (accept transfer), `GET /info` (device info and fingerprint).
- **Security**: Trust store (`~/.sparkx/trusted.json`), fingerprint verification on connect, TOFU prompt, optional AES-256-GCM end-to-end encryption, `docs/SECURITY.md`.
- **Chunked transfers**: `POST /transfer/session` to create sessions, `POST /transfer/chunk/{sid}/{fid}/{idx}` for parallel chunk upload, pre-allocated files with `WriteAt`, `GET /transfer/progress/{sid}`, `GET /transfer/meta/{sid}`.
- **Resume**: Persistent transfer metadata (`.transfer-meta.json`), `GET /transfer/missing/{sid}` returns missing chunks, sender resends only missing chunks.
- **Compression**: Auto-detect compressible files by extension, gzip for text-based files, skip for media/archives.
- **Cancellation**: `DELETE /transfer/{sid}` cancels session and cleans up partial files.
- **QUIC**: Optional QUIC server and client for low-latency transfer.
- **CLI**: `sparkx send <file|--text "msg"> <host:port>`, `sparkx receive --save-dir ./downloads`, `sparkx --version`.
- **Build**: Makefile with `build`, `run`, `test`, `clean`, `cross`, `lint`, `package` targets, cross-compilation for 5 platforms, version injection via ldflags.

---

## Release Process

1. Update this CHANGELOG and `VERSION` in the Makefile, and `versionName`/`versionCode` in `android/app/build.gradle.kts`.
2. Run `make test`.
3. Run `make package-all`.
4. Tag the release: `git tag v0.4.0`.
