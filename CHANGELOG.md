# Changelog

All notable changes to SparkX are documented in this file.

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

1. Update this CHANGELOG.
2. Run `make test` to ensure all tests pass.
3. Tag the release: `git tag v0.2.0`
4. Cross-compile: `make cross`
5. (Optional) Package: `make package`
