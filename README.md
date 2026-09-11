# SparkX

**Fast, secure, peer-to-peer file transfer over your local network.**

SparkX transfers files directly between devices on the same LAN — no cloud, no internet, no accounts. Built in Go with a built-in web UI, TLS encryption, automatic peer discovery, chunked parallel transfers, and optional QUIC transport.

---

## Architecture

```text
┌─────────────────────────────────────────────────────────────────┐
│                          cmd/sparkx                             │
│               (CLI: server / send / receive / --version)        │
├──────────┬───────────┬───────────┬────────────┬────────┬────────┤
│  config  │  logging  │  server   │  transfer  │ security│  web  │
│          │           │  (HTTPS)  │  (client)  │  (trust)│ (SPA) │
│  flags   │  slog     │  TLS/QUIC │  chunked   │  AES-GCM│ embed │
│  env     │  text/json│  REST API │  parallel  │  TOFU   │ WS hub│
├──────────┴───────────┴───────────┴────────────┴────────┴────────┤
│                          discovery                               │
│                mDNS (zeroconf) + UDP broadcast                   │
└─────────────────────────────────────────────────────────────────┘
```

## Features

| Feature | Description |
|---------|-------------|
| **Web UI** | Built-in browser frontend with Receive/Send/History/Transfer views, radar device picker, drag & drop, live progress |
| **Auto-discovery** | Finds peers via mDNS (zeroconf) + UDP broadcast fallback |
| **SparkX Tunnel** | Any device on your network can connect via a URL — no install needed |
| **Two-phase transfer** | Receiver sees file details and accepts/rejects before upload begins |
| **Live progress** | Real-time progress bar, percentage, speed, and size on both sender and receiver |
| **Auto-save** | Files auto-download on completion; optional custom save folder (browser: File System Access API) |
| **TLS by default** | Self-signed ECDSA certificates, trust-on-first-use |
| **File & text transfer** | Send files or clipboard text to any discovered peer |
| **Chunked parallel transfer** | Splits large files into chunks, sends via 8 goroutines |
| **Resumable transfers** | Tracks received chunks; resends only missing ones |
| **Compression** | Auto-gzip for text-based files; skips already-compressed formats |
| **QUIC transport** | Optional QUIC server/client for lower latency |
| **E2E encryption** | Optional AES-256-GCM layer on top of TLS |
| **Fingerprint trust** | SHA-256 certificate fingerprints stored in `~/.sparkx/trusted.json` |

## Quick Start

### Prerequisites

- Go 1.24+

### Build & Run

```bash
make build
./sparkx
# or: make run
```

On startup you'll see:

```
  ⚡ SparkX is running

  Server:    https://localhost:53317
  Tunnel:    https://192.168.1.42:53317
  Device:    sparkx

  Open the tunnel URL in any browser on your network to share files.
  Press Ctrl+C to stop.
```

Open the **Tunnel URL** in any browser on your network to start sharing files.

### Send a file (CLI)

```bash
./sparkx send myfile.zip 192.168.1.42:53317
```

### Send text (CLI)

```bash
./sparkx send --text "Hello from SparkX" 192.168.1.42:53317
```

### Receive mode (CLI)

```bash
./sparkx receive --save-dir ./downloads
```

### Check version

```bash
./sparkx --version
```

## Web UI

The web UI is served automatically when SparkX starts. Open the tunnel URL in any browser — no installation needed on the other device.

Highlights:
- **Send flow**: pick files/text/apps → staged list (remove individual items) → radar view to select a device.
- **Receive flow**: incoming request modal, live progress, and a dedicated **Transfer** screen with Cancel/Done.
- **History**: single combined history list with Send/Receive tags and Clear All.
- **Settings**: protocol/chunk size, auto-accept + PIN, media gallery folder, themes, language, server port, discovery timeout.

### Layout

The interface is split into two distinct panels:

| Panel | Contents |
|-------|----------|
| **Send** (left, purple) | Drop zone for file selection, outgoing transfer list with progress |
| **Receive** (right, green) | Incoming transfer list with progress, received files with download/save |

### Transfer flow

1. **Select a peer** from the sidebar (SparkX devices or connected browsers).
2. **Drop files** onto the Send panel drop zone (or click to browse).
3. The receiver gets a **pop-up prompt** with file name, size, and type.
4. On **Accept**, the upload begins with live progress on both sides.
5. On **100% completion**, files are **auto-saved** to the browser's Downloads folder.

### Receive path & auto-save

- **Server receive path** — Where the server saves files it receives. Set at startup with `--receive-dir` or `SPARKX_RECEIVE_DIR`; shown in web UI **Settings → Connection Info**.
- **Browser receive path** — In the sidebar under **Receive path (this device)**: where *your* browser saves received files. On Chrome/Edge click **Change** to pick a folder (File System Access API). **Firefox does not support this API**, so it always uses the Downloads folder there.
- **Auto-save toggle** — On by default; files download automatically when a transfer completes.

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/health` | Health check |
| `GET` | `/info` | Device name, port, fingerprint, version |
| `GET` | `/peers` | List discovered peers |
| `POST` | `/peers` | Add peer manually (`{"ip":"...","port":...}`) |
| `POST` | `/send` | Upload file(s) via multipart form |
| `POST` | `/text` | Send text (`{"text":"..."}`) |
| `GET` | `/receive/{id}` | Download a transfer |
| `POST` | `/accept/{id}` | Accept a pending transfer |
| `POST` | `/transfer/session` | Create chunked transfer session |
| `POST` | `/transfer/chunk/{sid}/{fid}/{idx}` | Upload a chunk |
| `GET` | `/transfer/meta/{sid}` | Get session metadata |
| `GET` | `/transfer/progress/{sid}` | Get transfer progress |
| `GET` | `/transfer/missing/{sid}` | Get missing chunk indices |
| `DELETE` | `/transfer/{sid}` | Cancel a transfer |
| `GET` | `/ws` | WebSocket endpoint for web UI |
| `POST` | `/api/request-transfer/{peerID}` | Request transfer (metadata only) |
| `POST` | `/api/upload/{transferID}` | Upload file data (after acceptance) |
| `GET` | `/api/download/{transferID}/{filePath...}` | Download received file (supports nested paths) |
| `GET` | `/api/peers` | List discovered peers (web UI) |
| `GET` | `/api/server-info` | Server info (device name, TLS, receive path, port, etc.) |
| `POST` | `/api/tls-toggle` | Restart server with TLS on/off |
| `POST` | `/api/server-settings` | Apply server settings (port, discovery timeout, TLS) |
| `GET` | `/api/apps` | List installed apps (best-effort) |
| `GET` | `/api/apps/download/{appID}` | Download an app package by ID |
| `POST` | `/api/tunnel/close/{clientID}` | Close a tunnel client connection |
| `POST` | `/api/tunnel/block/{clientID}` | Block a tunnel client connection |

## Configuration

**Flags:**

| Flag | Default | Description |
|------|---------|-------------|
| `--port` | `53317` | Server port |
| `--device-name` | hostname or random | Device display name |
| `--chunk-size` | `2097152` (2MB) | Chunk size in bytes |
| `--debug` | `false` | Enable debug logging |
| `--log-format` | `text` | Log format: `text` or `json` |
| `--no-tls` | `false` | Use HTTP instead of HTTPS (e.g. for trusted LAN) |
| `--receive-dir` | `~/.sparkx/web-transfers` | Directory where received files are saved (web uploads) |

**Environment variables:** `SPARKX_PORT`, `SPARKX_DEVICE_NAME`, `SPARKX_CHUNK_SIZE`, `SPARKX_DEBUG`, `SPARKX_LOG_FORMAT`, `SPARKX_RECEIVE_DIR`

## Performance

| Scenario | Method | Speed |
|----------|--------|-------|
| Small files (<10MB) | Single stream (`/send`) | ~network speed |
| Large files (>100MB) | Chunked parallel (8 workers, 2MB chunks) | 2-5x faster |
| Text/code files | Gzip compressed | ~30-70% smaller |
| QUIC transport | UDP-based, lower latency | Better on lossy networks |

## Makefile targets

| Target | Description |
|--------|-------------|
| `make build` | Build CLI binary `sparkx` |
| `make run` | Build and run `sparkx` |
| `make test` | Run tests |
| `make clean` | Remove `sparkx` and cross-build binaries |
| `make cross` | Cross-compile CLI for linux/darwin/windows |

## Cross-Compile

```bash
make cross
```

Produces CLI binaries for: `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`.

## Security

See [docs/SECURITY.md](docs/SECURITY.md) for the full threat model and trust documentation.

**Key points:**
- All traffic encrypted with TLS 1.2+
- Trust-on-first-use (TOFU) with SHA-256 fingerprints
- Optional AES-256-GCM end-to-end encryption
- Designed for LAN use only — do not expose to the internet

## Project Structure

```
sparkx/
├── cmd/
│   └── sparkx/          # CLI entry point (server, send, receive)
├── internal/
│   ├── config/          # Flags, env vars, validation
│   ├── logging/         # Structured logging (slog)
│   ├── server/          # HTTPS server, handlers, TLS, QUIC
│   ├── discovery/       # mDNS announcer/browser, UDP, registry
│   ├── transfer/        # Client, chunked sender, sessions, compression
│   ├── security/        # Trust store, fingerprint verification, AES encryption
│   └── web/             # Embedded web frontend
│       ├── embed.go     # go:embed for static assets
│       ├── hub.go       # WebSocket hub, transfer orchestration
│       ├── handler.go   # HTTP handlers (upload, download, WebSocket)
│       └── static/      # Frontend assets (HTML, CSS, JS)
├── docs/                # Usage guide, security documentation
├── pkg/                 # (reserved for public packages)
├── Makefile             # Build, test, cross-compile, package
└── go.mod
```

## License

MIT
