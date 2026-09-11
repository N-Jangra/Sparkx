# SparkX — Architecture & Internals

A deep-dive into how SparkX works under the hood: every layer, every goroutine, every byte.

---

## Table of Contents

1. [High-Level Architecture](#1-high-level-architecture)
2. [Startup Sequence](#2-startup-sequence)
3. [Package Map](#3-package-map)
4. [TLS & Certificate Management](#4-tls--certificate-management)
5. [Discovery System](#5-discovery-system)
6. [HTTP Server & Route Table](#6-http-server--route-table)
7. [Web Frontend & Embedded Assets](#7-web-frontend--embedded-assets)
8. [WebSocket Hub](#8-websocket-hub)
9. [Web Transfer Flow (Two-Phase)](#9-web-transfer-flow-two-phase)
10. [CLI Transfer Flow](#10-cli-transfer-flow)
11. [Chunked Parallel Transfer](#11-chunked-parallel-transfer)
12. [Resumable Transfers](#12-resumable-transfers)
13. [Compression](#13-compression)
14. [Security Layer](#14-security-layer)
15. [QUIC Transport](#15-quic-transport)
16. [Data Storage](#16-data-storage)
17. [Goroutine Map](#17-goroutine-map)
18. [Frontend Architecture](#18-frontend-architecture)
19. [Network Diagram](#19-network-diagram)

---

## 1. High-Level Architecture

```
                            ┌──────────────────────────────────────────┐
                            │               cmd/sparkx                 │
                            │         (CLI entry point: main.go)       │
                            │                                          │
                            │  Subcommands:                            │
                            │    (none)     → runServer()               │
                            │    send       → runSend()                 │
                            │    receive    → runReceive()              │
                            │    --version  → print & exit              │
                            └──────────────┬───────────────────────────┘
                                           │
                    ┌──────────────────────┼──────────────────────┐
                    │                      │                      │
           ┌────────▼────────┐   ┌────────▼────────┐   ┌────────▼────────┐
           │     config      │   │     logging      │   │    discovery    │
           │                 │   │                  │   │                 │
           │  Config struct  │   │  slog.Logger     │   │  Announcer     │
           │  Load(flags)    │   │  text/json       │   │  Browser       │
           │  Validate       │   │  debug mode      │   │  UDPBroadcaster│
           └─────────────────┘   └──────────────────┘   │  UDPListener   │
                                                         │  Registry      │
                                                         └────────┬───────┘
                                                                  │
           ┌──────────────────────────────────────────────────────┤
           │                                                      │
  ┌────────▼────────┐   ┌────────────────┐   ┌───────────────────▼───────┐
  │     server      │   │   transfer     │   │           web             │
  │                 │   │                │   │                           │
  │  Server struct  │   │  Client        │   │  Handler (HTTP routes)    │
  │  TLS (ECDSA)    │   │  SendFile()    │   │  Hub (WebSocket manager)  │
  │  HTTP/2         │   │  SendText()    │   │  Client (WS connection)   │
  │  Route table    │   │  Chunked       │   │  WebTransfer (state)      │
  │  TransferStore  │   │  Session       │   │  Embedded static files    │
  │  QUIC (optional)│   │  Compress      │   │                           │
  └─────────────────┘   │  Metadata      │   └───────────────────────────┘
                        │  Manager       │
                        └────────────────┘
                                │
                        ┌───────▼────────┐
                        │    security    │
                        │                │
                        │  TrustStore    │
                        │  Fingerprint   │
                        │  AES-256-GCM   │
                        └────────────────┘
```

SparkX is a single Go binary. When run with no subcommand, it starts the full server which includes:
- An HTTPS server serving both the REST API and the embedded web frontend
- A WebSocket hub for real-time browser communication
- mDNS + UDP discovery for automatic peer finding
- All state stored in-memory (transfers, peers, WebSocket clients)

---

## 2. Startup Sequence

When you run `./sparkx`, here is exactly what happens, in order:

```
./sparkx
  │
  ├─ 1. config.Load(args)
  │     Parse --port, --device-name, --chunk-size, --debug, --log-format
  │     Check env vars: SPARKX_PORT, SPARKX_DEVICE_NAME, etc.
  │     Validate port range (1-65535)
  │
  ├─ 2. logging.New(cfg)
  │     Create slog.Logger (text or JSON format, debug level if --debug)
  │     Set as global default logger
  │
  ├─ 3. Generate local peer ID
  │     Format: "{hostname}-{port}" (e.g. "my-laptop-53317")
  │
  ├─ 4. discovery.NewRegistry()
  │     Create empty in-memory peer store (map[string]Peer, protected by RWMutex)
  │
  ├─ 5. server.New(cfg, logger, peerRegistry)
  │     Create http.ServeMux
  │     Register all REST API routes
  │     Create TransferStore (in-memory pending transfers)
  │     Create TransferManager (chunked sessions)
  │     Create http.Server with 5s read header timeout
  │
  ├─ 6. buildTunnelURL(port)
  │     Enumerate network interfaces via net.InterfaceAddrs()
  │     Find first non-loopback IPv4 address
  │     Return "https://{ip}:{port}"
  │
  ├─ 7. web.NewHub(logger, serverName, tunnelURL, getPeers)
  │     Create Hub with channels: register, unregister, incoming
  │     Initialize empty clients map and transfers map
  │
  ├─ 8. go hub.Run()                              ← GOROUTINE: WebSocket hub event loop
  │     Runs forever, processing: register, unregister, incoming messages, peer broadcasts
  │
  ├─ 9. web.NewHandler(hub, logger).Register(mux)
  │     Mount: GET /ws, POST /api/request-transfer/{peerID}, POST /api/upload/{transferID},
  │            GET /api/download/{transferID}/{fileName}, GET /api/peers
  │     Mount: / → embedded static file server (index.html, style.css, app.js)
  │
  ├─ 10. go srv.Start()                           ← GOROUTINE: HTTPS server
  │      LoadOrGenerateTLS() → check ~/.sparkx/cert.pem & key.pem
  │        ├─ If exist: tls.LoadX509KeyPair()
  │        └─ If not: Generate ECDSA P-256 key, self-signed X.509 cert (10 year validity)
  │                   Include all local IPs as SANs, persist to ~/.sparkx/
  │      Compute SHA-256 fingerprint of cert
  │      Configure TLS 1.2 minimum
  │      http.ListenAndServeTLS("", "") → start accepting connections
  │
  ├─ 11. go peerRegistry.StartCleanup(ctx, 30s TTL, 10s interval)  ← GOROUTINE: peer cleanup
  │      Every 10 seconds, remove peers not seen in the last 30 seconds
  │
  ├─ 12. announcer.Start()
  │      zeroconf.Register("sparkx", "_sparkx._tcp", "local.", port, txt)
  │      Advertises via mDNS (Bonjour/Avahi) on the LAN
  │
  ├─ 13. go browser.Start(ctx, onPeerDiscovered)   ← GOROUTINE: mDNS browser
  │      zeroconf.Browse("_sparkx._tcp") → receives entries on channel
  │      For each entry: parse TXT records (id=, name=), extract IP, create Peer
  │      Call onPeerDiscovered(peer) → peerRegistry.Add(peer)
  │
  ├─ 14. go udpBroadcaster.Start(ctx)              ← GOROUTINE: UDP broadcaster
  │      Dial UDP broadcast address (255.255.255.255:53318)
  │      Every 5 seconds: send JSON { "id", "name", "port" }
  │
  ├─ 15. go udpListener.Start(ctx, onPeerDiscovered) ← GOROUTINE: UDP listener
  │      Listen on 0.0.0.0:53318
  │      On receive: parse JSON, skip self, call onPeerDiscovered(peer)
  │
  ├─ 16. Print startup banner
  │      "⚡ SparkX is running"
  │      Server URL, Tunnel URL, Device name
  │
  └─ 17. Wait for SIGINT/SIGTERM
         On signal: cancel discovery context, graceful HTTP shutdown (10s timeout)
```

---

## 3. Package Map

```
sparkx/
├── cmd/
│   ├── sparkx/main.go          # CLI entry point: server, send, receive, startup
│
│
├── internal/
│   ├── config/
│   │   ├── config.go           # Config struct: Port, DeviceName, ChunkSize, Debug, LogFormat
│   │   └── load.go             # Parse flags + env vars, validate, return Config
│   │
│   ├── logging/
│   │   └── logging.go          # Create slog.Logger from config (text/json, level)
│   │
│   ├── discovery/
│   │   ├── peer.go             # Peer struct: ID, Name, IP, Port, LastSeen
│   │   ├── announcer.go        # mDNS service registration via zeroconf
│   │   ├── browser.go          # mDNS service browsing, parse entries to Peers
│   │   ├── udp.go              # UDP broadcast (sender) and listener (receiver)
│   │   ├── registry.go         # Thread-safe in-memory peer store with TTL cleanup
│   │   └── registry_test.go    # Unit tests for add/remove/TTL
│   │
│   ├── server/
│   │   ├── server.go           # Server struct, route registration, Start/Stop, health/info/peers
│   │   ├── tls.go              # TLS cert generation (ECDSA P-256), loading, fingerprint
│   │   ├── transfers.go        # TransferStore: in-memory map for basic send/receive
│   │   ├── chunked.go          # HTTP handlers for chunked transfer sessions
│   │   └── quic.go             # Optional QUIC server and client
│   │
│   ├── transfer/
│   │   ├── types.go            # TransferRequest, TransferResponse
│   │   ├── client.go           # HTTP client: SendFile, SendText, ReceiveFile, progress reader
│   │   ├── session.go          # TransferSession: tracks chunks, files, offsets
│   │   ├── chunked.go          # ChunkedSender: split file, parallel goroutine upload
│   │   ├── manager.go          # TransferManager: active session tracking
│   │   ├── compress.go         # Smart compression: gzip for text, skip for media
│   │   ├── metadata.go         # .transfer-meta.json: persist/load chunk state for resume
│   │   ├── session_test.go     # Tests for session logic
│   │   └── compress_test.go    # Tests for compression detection
│   │
│   ├── security/
│   │   ├── trust.go            # TrustStore: ~/.sparkx/trusted.json, TOFU
│   │   ├── verify.go           # Fingerprint comparison and validation
│   │   ├── encrypt.go          # AES-256-GCM encryption/decryption
│   │   └── encrypt_test.go     # Tests for encryption
│   │
│   └── web/
│       ├── embed.go            # go:embed static/* → bundles frontend into binary
│       ├── hub.go              # WebSocket Hub: client management, transfer orchestration
│       ├── handler.go          # HTTP handlers: WebSocket upgrade, upload, download, static files
│       └── static/
│           ├── index.html      # SPA structure: header, sidebar, send/receive panels, modal
│           ├── style.css       # Dark theme, two-panel layout, progress bars, responsive
│           └── app.js          # SparkXApp class: WebSocket, peers, transfers, auto-save
│
├── docs/
│   ├── ARCHITECTURE.md         # This file
│   ├── USAGE.md                # User-facing usage guide
│   └── SECURITY.md             # Threat model and security documentation
│
├── Makefile                    # build, run, test, clean, cross, lint, package
├── go.mod                      # Module: github.com/estra/sparkx, Go 1.24
├── README.md                   # Project overview, quick start
├── CHANGELOG.md                # Version history
└── WORKFLOW.md                 # Sprint roadmap (all complete)
```

---

## 4. TLS & Certificate Management

All SparkX traffic is encrypted. There is no plain HTTP mode.

### Certificate generation (`internal/server/tls.go`)

On first run, `LoadOrGenerateTLS()` checks for `~/.sparkx/cert.pem` and `~/.sparkx/key.pem`:

- **If found**: Load with `tls.LoadX509KeyPair()`.
- **If not found**: Generate a new self-signed certificate:

```
Algorithm:    ECDSA with P-256 curve
Validity:     10 years
Subject CN:   "SparkX"
DNS SANs:     ["localhost"]
IP SANs:      [127.0.0.1, ::1, all local interface IPs]
Key Usage:    Digital Signature + Key Encipherment
Ext Usage:    Server Auth + Client Auth
```

The certificate and private key are PEM-encoded and written to `~/.sparkx/` with `0600` permissions.

### Fingerprint

`CertFingerprint()` computes `SHA-256(DER-encoded certificate)` and formats it as colon-separated hex:

```
ab:cd:ef:12:34:...
```

This fingerprint is displayed at startup and returned by `GET /info`.

### TLS configuration

```go
tls.Config{
    Certificates: []tls.Certificate{cert},
    MinVersion:   tls.VersionTLS12,
}
```

Go's `http.ListenAndServeTLS` automatically enables HTTP/2 when TLS is configured.

---

## 5. Discovery System

SparkX uses two parallel discovery mechanisms to find peers on the LAN.

### mDNS (primary) — `internal/discovery/announcer.go` + `browser.go`

**Announcer**: Registers a zeroconf service:

```
Service:  _sparkx._tcp
Domain:   local.
Port:     (from config)
TXT:      ["id={peerID}", "name={deviceName}"]
```

This uses multicast DNS (Bonjour on macOS, Avahi on Linux). Other SparkX instances on the same subnet automatically see this service.

**Browser**: Calls `zeroconf.Browse("_sparkx._tcp", "local.")`. For each discovered entry:

1. Extract IPv4 (or IPv6 fallback) from the entry
2. Parse TXT records for `id=` and `name=`
3. Create a `Peer{ID, Name, IP, Port}` struct
4. Call `onPeerDiscovered(peer)` which adds to the registry

### UDP broadcast (fallback) — `internal/discovery/udp.go`

For networks where mDNS is blocked:

**Broadcaster**: Every 5 seconds, sends a UDP packet to `255.255.255.255:53318`:

```json
{"id": "my-laptop-53317", "name": "sparkx", "port": 53317}
```

**Listener**: Binds to `0.0.0.0:53318`, reads incoming UDP packets, parses JSON, skips packets from self (matching local ID), and calls `onPeerDiscovered()`.

### Peer Registry — `internal/discovery/registry.go`

Thread-safe in-memory store:

```go
type Registry struct {
    mu    sync.RWMutex
    peers map[string]Peer  // keyed by peer ID
}
```

- `Add(peer)` — Updates `LastSeen` to `time.Now()` and inserts/overwrites.
- `List()` — Returns a copy of all peers.
- `StartCleanup(ctx, 30s, 10s)` — Every 10s, removes peers whose `LastSeen` is older than 30s.

This means peers disappear within ~40 seconds of going offline.

---

## 6. HTTP Server & Route Table

The server uses Go's standard `http.ServeMux` with method-based routing (Go 1.22+).

### Core API routes (`internal/server/server.go`)

| Method | Path | Handler | Description |
|--------|------|---------|-------------|
| `GET` | `/health` | `handleHealth` | Returns `{"status":"ok"}` |
| `GET` | `/info` | `handleInfo` | Device name, port, fingerprint, version |
| `GET` | `/peers` | `handleListPeers` | JSON array of discovered peers |
| `POST` | `/peers` | `handleAddPeer` | Manually add a peer `{"ip":"...","port":...}` |
| `POST` | `/send` | `handleSend` | Multipart file upload (CLI transfers) |
| `POST` | `/text` | `handleText` | Text transfer `{"text":"..."}` |
| `GET` | `/receive/{id}` | `handleReceive` | Download a completed transfer |
| `POST` | `/accept/{id}` | `handleAccept` | Accept a pending transfer |

### Chunked transfer routes (`internal/server/chunked.go`)

| Method | Path | Handler | Description |
|--------|------|---------|-------------|
| `POST` | `/transfer/session` | `handleCreateSession` | Create a chunked transfer session |
| `POST` | `/transfer/chunk/{sid}/{fid}/{idx}` | `handleChunk` | Upload a single chunk |
| `GET` | `/transfer/meta/{sid}` | `handleSessionMeta` | Session metadata (files, sizes, chunks) |
| `GET` | `/transfer/progress/{sid}` | `handleSessionProgress` | How many chunks received |
| `GET` | `/transfer/missing/{sid}` | `handleMissingChunks` | Which chunks are missing |
| `DELETE` | `/transfer/{sid}` | `handleCancelSession` | Cancel and clean up |

### Web frontend routes (`internal/web/handler.go`)

| Method | Path | Handler | Description |
|--------|------|---------|-------------|
| `GET` | `/ws` | `handleWebSocket` | WebSocket upgrade for real-time communication |
| `POST` | `/api/request-transfer/{peerID}` | `handleRequestTransfer` | Phase 1: send metadata only |
| `POST` | `/api/upload/{transferID}` | `handleUpload` | Phase 2: upload actual file data |
| `GET` | `/api/download/{transferID}/{fileName}` | `handleDownload` | Serve file for browser download |
| `GET` | `/api/peers` | `handlePeers` | All peers (SparkX + web clients) |
| `GET` | `/` (and all other paths) | Static file server | Serves embedded `index.html`, `style.css`, `app.js` |

---

## 7. Web Frontend & Embedded Assets

### How embedding works (`internal/web/embed.go`)

```go
//go:embed static/*
var StaticFS embed.FS
```

At compile time, Go reads every file in `internal/web/static/` and embeds them into the binary. At runtime, `StaticFS` is an `embed.FS` that can be used like a filesystem.

### Static file serving (`internal/web/handler.go`)

```go
staticSub, _ := fs.Sub(StaticFS, "static")   // strip "static/" prefix
fileServer := http.FileServer(http.FS(staticSub))
```

The catch-all route at `/` checks if the requested path exists in the embedded filesystem:
- If found (e.g. `/style.css`, `/app.js`): serve the file.
- If not found: serve `index.html` (SPA fallback).

This means the entire frontend is a single-page application. The binary contains everything — no external files needed.

---

## 8. WebSocket Hub

The Hub is the central nervous system of the web UI. It manages all browser connections and orchestrates transfers between them.

### Architecture (`internal/web/hub.go`)

```
                        ┌─────────────────────┐
                        │        Hub           │
                        │                      │
    register ──────────►│  clients map         │
    unregister ────────►│  [sessionID]*Client  │
    incoming ──────────►│                      │
                        │  transfers map       │
    peerTicker ────────►│  [transferID]*WT     │
                        └──────────┬───────────┘
                                   │
                    ┌──────────────┼──────────────┐
                    │              │              │
              ┌─────▼─────┐ ┌─────▼─────┐ ┌─────▼─────┐
              │  Client A  │ │  Client B  │ │  Client C  │
              │  (browser) │ │  (browser) │ │  (browser) │
              │  readPump  │ │  readPump  │ │  readPump  │
              │  writePump │ │  writePump │ │  writePump │
              └────────────┘ └────────────┘ └────────────┘
```

### Hub.Run() — The event loop

Runs as a single goroutine, processing events sequentially:

```go
for {
    select {
    case client := <-h.register:    // New WebSocket connection
    case client := <-h.unregister:  // WebSocket disconnected
    case msg := <-h.incoming:       // Message from a client
    case <-peerTicker.C:            // Every 3 seconds: broadcast updated peer list
    }
}
```

### Client lifecycle

When a browser opens `/ws`:

1. **HTTP Upgrade**: `websocket.Upgrader` upgrades the HTTP connection to WebSocket.
2. **Client created**: Random 16-byte hex ID, IP extracted from request.
3. **Registered**: Sent to `hub.register` channel.
4. **Two goroutines spawned**:
   - `readPump()` — Reads messages from WebSocket, sends to `hub.incoming`.
   - `writePump()` — Reads from `client.send` channel, writes to WebSocket. Also sends ping every 30s.
5. **Welcome message**: Hub sends `{"type":"welcome", "data":{"session_id":"...", "server_name":"...", "tunnel_url":"..."}}`
6. **Peer broadcast**: Hub sends current peer list to all clients.

### WebSocket message types

| Direction | Type | Description |
|-----------|------|-------------|
| Server → Client | `welcome` | Session ID, server name, tunnel URL |
| Server → Client | `peers` | Full peer list (SparkX devices + web clients) |
| Server → Client | `transfer_request` | Incoming file request (to receiver) |
| Server → Client | `upload_ready` | Receiver accepted, sender should start uploading |
| Server → Client | `transfer_accepted` | Confirm to receiver that acceptance was registered |
| Server → Client | `transfer_rejected` | Sender: your transfer was rejected |
| Server → Client | `transfer_progress` | Live progress update (to both sender and receiver) |
| Server → Client | `transfer_complete` | Files ready for download (to receiver) |
| Server → Client | `transfer_delivered` | Confirm delivery (to sender) |
| Client → Server | `set_name` | Update display name |
| Client → Server | `accept_transfer` | Accept an incoming transfer |
| Client → Server | `reject_transfer` | Reject an incoming transfer |

---

## 9. Web Transfer Flow (Two-Phase)

This is the most complex flow in SparkX. It ensures the receiver explicitly consents before any data is uploaded.

### Phase 1: Metadata Request

```
 Browser A (sender)                  Go Server                    Browser B (receiver)
       │                                │                               │
  1.   │── POST /api/request-transfer ─►│                               │
       │   Body: {files: [{name,       │                               │
       │          size, type}]}         │                               │
       │   Headers: X-Session-ID,      │                               │
       │            X-Sender-Name      │                               │
       │                                │                               │
  2.   │                                │── WebTransfer created ────────│
       │                                │   Status: "pending"           │
       │                                │                               │
  3.   │◄── 201 {id: "abc123"} ────────│                               │
       │                                │                               │
  4.   │                                │── WS: transfer_request ──────►│
       │                                │   {id, from_name, files}      │
       │                                │                               │
  5.   │   pendingFiles.set("abc123",  │                               │── Modal shown
       │     filesArray)                │                               │   to receiver
       │   transfers.set("abc123",     │                               │
       │     {status: "pending"})      │                               │
```

**Backend detail**: `handleRequestTransfer()` creates a `WebTransfer` struct in the hub's `transfers` map. No files are stored on disk at this point. The hub looks up the target client by `peerID` and sends the metadata via WebSocket.

### Phase 2: Acceptance & Upload

```
 Browser B (receiver)                Go Server                    Browser A (sender)
       │                                │                               │
  6.   │── WS: accept_transfer ────────►│                               │
       │   {id: "abc123"}              │                               │
       │                                │                               │
  7.   │                                │── WebTransfer.Status =        │
       │                                │   "accepted"                  │
       │                                │                               │
  8.   │                                │── WS: upload_ready ──────────►│
       │                                │   {id: "abc123"}              │
       │                                │                               │
  9.   │◄── WS: transfer_accepted ─────│                               │
       │                                │                               │
 10.   │                                │◄── POST /api/upload/abc123 ──│
       │                                │    Body: multipart/form-data  │
       │                                │    (actual file bytes)        │
       │                                │                               │
 11.   │                                │── mkdir ~/.sparkx/            │
       │                                │   web-transfers/abc123/       │
       │                                │                               │
 12.   │                                │── Read multipart stream       │
       │                                │   in 64KB chunks              │
       │                                │   Write to disk               │
       │                                │                               │
 13.   │◄── WS: transfer_progress ─────│── WS: transfer_progress ─────►│
       │    {percent, bytes_sent,       │   (every 150ms max)           │
       │     bytes_total}               │                               │
       │                                │                               │
 14.   │                                │── All parts read, 100%        │
       │                                │                               │
 15.   │◄── WS: transfer_complete ─────│                               │
       │    {files: [{name, size,       │                               │
       │      url: "/api/download/.."}]}│                               │
       │                                │── WS: transfer_delivered ────►│
       │                                │                               │
 16.   │── Auto-save triggers ─────────│                               │
       │   GET /api/download/abc123/   │                               │
       │        filename.ext           │                               │
       │◄── File bytes ────────────────│                               │
```

### Upload handler internals (`handleUpload`)

The upload handler is designed for streaming — it doesn't buffer the entire file in memory:

```go
reader, _ := r.MultipartReader()       // Use Go's built-in multipart parser

for {
    part, err := reader.NextPart()      // Read next form part
    if err == io.EOF { break }

    filename := part.FileName()
    dest, _ := os.Create(destPath)      // Create destination file

    buf := make([]byte, 64*1024)        // 64KB buffer
    for {
        n, readErr := part.Read(buf)    // Read chunk from HTTP stream
        dest.Write(buf[:n])             // Write to disk immediately
        totalRead += int64(n)

        // Broadcast progress every 150ms
        if time.Since(lastBroadcast) > 150*time.Millisecond {
            hub.BroadcastProgress(transferID, totalRead, totalExpected)
        }
    }
}
```

Key properties:
- **Streaming**: File data flows directly from the HTTP request body to disk. Memory usage is constant (~64KB) regardless of file size.
- **Progress broadcasting**: The server sends `transfer_progress` WebSocket messages to both the sender and receiver while reading data.
- **Validation**: If 0 bytes are received, the transfer is marked as "failed" and a 400 error is returned.

---

## 10. CLI Transfer Flow

### Sending a file (`sparkx send file.zip host:port`)

```
CLI Sender                              Remote Server
    │                                        │
    │── POST /send ────────────────────────►│
    │   Content-Type: multipart/form-data    │
    │   Body: file bytes wrapped in          │
    │         progressReader (reports %       │
    │         every 500ms to stdout)          │
    │                                        │── Store in TransferStore
    │                                        │   (in-memory map)
    │◄── 201 {id: "..."} ──────────────────│
    │                                        │
    │   Print "File sent. Transfer ID: ..."  │
```

### The progress reader (`internal/transfer/client.go`)

```go
type progressReader struct {
    reader     io.Reader
    total      int64
    sent       int64
    onProgress func(sent, total int64)
}
```

Wraps `io.Reader`, calls `onProgress` every 500ms with current byte count. The CLI prints `\r` carriage return updates to show live progress in the terminal.

---

## 11. Chunked Parallel Transfer

For large files (>100MB), SparkX splits files into chunks and sends them in parallel.

### Session creation

```
Sender                               Receiver
  │                                     │
  │── POST /transfer/session ──────────►│
  │   {files: [{name, size}],           │
  │    chunk_size: 2097152}             │
  │                                     │── Create TransferSession
  │                                     │   Pre-allocate files (Truncate to size)
  │◄── {session_id, files, chunks} ────│
```

### Parallel upload

```
  │── 8 goroutines (worker pool) ──────►│
  │                                     │
  │  Worker 1: POST /transfer/chunk/    │
  │            {sid}/{fid}/0            │── WriteAt(data, offset=0)
  │                                     │
  │  Worker 2: POST /transfer/chunk/    │
  │            {sid}/{fid}/1            │── WriteAt(data, offset=2MB)
  │                                     │
  │  Worker 3: POST /transfer/chunk/    │
  │            {sid}/{fid}/2            │── WriteAt(data, offset=4MB)
  │                                     │
  │  ... (up to 8 concurrent) ...       │
  │                                     │
  │  sync.WaitGroup.Wait()              │── All chunks received
```

Key details:
- **Chunk size**: Configurable, default 2MB (`--chunk-size`).
- **Worker count**: 8 goroutines sending chunks concurrently.
- **File pre-allocation**: `os.File.Truncate(size)` creates a file of the full size. Chunks use `WriteAt(data, offset)` to write to exact positions without any ordering requirement.
- **HTTP/2 multiplexing**: All chunk uploads share a single TLS connection via HTTP/2 stream multiplexing.

---

## 12. Resumable Transfers

### Metadata persistence (`internal/transfer/metadata.go`)

After each chunk is received, the server writes a `.transfer-meta.json` file:

```json
{
  "session_id": "abc123",
  "file": "bigfile.iso",
  "size": 4294967296,
  "chunk_size": 2097152,
  "total_chunks": 2048,
  "received_chunks": [0, 1, 2, 3, 5, 6, 7, 8, ...]
}
```

### Resume flow

```
Sender                               Receiver
  │                                     │
  │── GET /transfer/missing/{sid} ─────►│
  │                                     │── Compare total vs received chunks
  │◄── {missing: [4, 1023, 1024]} ─────│
  │                                     │
  │── Resend only missing chunks ──────►│
  │   POST /transfer/chunk/{sid}/       │
  │         {fid}/4                     │
  │   POST /transfer/chunk/{sid}/       │
  │         {fid}/1023                  │
  │   POST /transfer/chunk/{sid}/       │
  │         {fid}/1024                  │
```

This works even across server restarts — metadata is loaded from disk.

---

## 13. Compression

`internal/transfer/compress.go` implements smart, extension-based compression detection:

**Compressed (skip gzip)**: `.mp4`, `.mkv`, `.avi`, `.mov`, `.webm`, `.mp3`, `.flac`, `.aac`, `.ogg`, `.jpg`, `.jpeg`, `.png`, `.gif`, `.webp`, `.zip`, `.tar.gz`, `.rar`, `.7z`, `.gz`, `.bz2`

**Compressible (use gzip)**: `.txt`, `.log`, `.json`, `.xml`, `.yaml`, `.yml`, `.csv`, `.md`, `.html`, `.css`, `.js`, `.ts`, `.go`, `.py`, `.java`, `.rs`, `.c`, `.cpp`, `.h`

Compression is applied transparently by the chunked sender. The receiver detects gzip encoding and decompresses automatically.

---

## 14. Security Layer

### Trust Store (`internal/security/trust.go`)

Persists trusted peer fingerprints in `~/.sparkx/trusted.json`:

```json
{
  "my-laptop-53317": "ab:cd:ef:12:34:56:...",
  "phone-53317": "98:76:54:32:10:fe:..."
}
```

Trust model: **Trust-On-First-Use (TOFU)** — On first connection to a peer, the user verifies the fingerprint. Subsequent connections verify automatically.

### AES-256-GCM encryption (`internal/security/encrypt.go`)

Optional end-to-end encryption layer on top of TLS:

```go
Encrypt(plaintext, key) → nonce + ciphertext + tag
Decrypt(ciphertext, key) → plaintext
```

- Key: 32-byte AES-256 key
- Nonce: 12-byte random (prepended to ciphertext)
- Auth tag: 16-byte GCM tag (appended to ciphertext)

---

## 15. QUIC Transport

`internal/server/quic.go` provides an optional QUIC server and client using `github.com/quic-go/quic-go`.

QUIC advantages over TCP/TLS:
- **0-RTT connection establishment** (after first connection)
- **No head-of-line blocking** (multiplexed streams)
- **Better performance on lossy networks** (Wi-Fi)

---

## 16. Data Storage

All SparkX data lives in `~/.sparkx/`:

```
~/.sparkx/
├── cert.pem            # TLS certificate (ECDSA P-256, self-signed)
├── key.pem             # TLS private key (0600 permissions)
├── trusted.json        # Trusted peer fingerprints
├── transfers/          # CLI transfer storage
│   ├── {transferID}/   # One directory per transfer
│   │   └── file.ext    # Uploaded file
├── web-transfers/      # Web UI transfer storage
│   ├── {transferID}/   # One directory per transfer
│   │   └── file.ext    # Uploaded file
└── meta/               # Resume metadata
    └── {sessionID}.json
```

**Important**: Transfer directories are NOT cleaned up automatically. In a production deployment, you'd want periodic cleanup of completed transfers.

---

## 17. Goroutine Map

At steady state, SparkX runs these goroutines:

| Goroutine | Source | Lifetime | Purpose |
|-----------|--------|----------|---------|
| `main` | `cmd/sparkx/main.go` | Process lifetime | Signal handling, shutdown |
| `srv.Start()` | `server/server.go` | Process lifetime | HTTPS accept loop |
| `hub.Run()` | `web/hub.go` | Process lifetime | WebSocket event loop |
| `peerRegistry.StartCleanup()` | `discovery/registry.go` | Process lifetime | Remove stale peers every 10s |
| `browser.Start()` | `discovery/browser.go` | Process lifetime | mDNS service browsing |
| `udpBroadcaster.loop()` | `discovery/udp.go` | Process lifetime | Send UDP broadcast every 5s |
| `udpListener.loop()` | `discovery/udp.go` | Process lifetime | Listen for UDP discovery |
| `client.readPump()` | `web/hub.go` | Per WebSocket connection | Read messages from browser |
| `client.writePump()` | `web/hub.go` | Per WebSocket connection | Write messages + ping/pong |

Total at idle (no browsers connected): **7 goroutines**
Per browser connection: **+2 goroutines** (readPump + writePump)

---

## 18. Frontend Architecture

The frontend is a vanilla JavaScript SPA (no framework, no build step).

### `SparkXApp` class (`app.js`)

```
SparkXApp
  ├── State
  │   ├── ws: WebSocket          // Active WebSocket connection
  │   ├── sessionID: string      // Assigned by server on connect
  │   ├── peers: []              // Current peer list
  │   ├── selectedPeer: object   // Currently selected target
  │   ├── transfers: Map         // id → transfer state object
  │   ├── pendingFiles: Map      // id → Array<File> (held until accepted)
  │   ├── receivedFiles: []      // Completed received files
  │   ├── autoSave: boolean      // Auto-download setting
  │   └── saveDirHandle: handle  // File System Access API directory
  │
  ├── Connection
  │   ├── connect()              // Create WebSocket, set up handlers
  │   ├── handleWSMessage()      // Route incoming WS messages by type
  │   └── reconnect              // Auto-reconnect with backoff (1s → 10s)
  │
  ├── Send Flow
  │   ├── sendFiles(fileList)    // Phase 1: POST metadata, hold files
  │   └── startUpload(id)       // Phase 2: XHR upload with progress
  │
  ├── Receive Flow
  │   ├── showTransferRequest()  // Show accept/reject modal
  │   ├── respondTransfer()      // Send WS accept/reject
  │   ├── handleProgress()       // Update progress from WS
  │   ├── handleTransferComplete() // Auto-save or show download
  │   └── autoSaveFile()         // File System Access API or <a download>
  │
  ├── Rendering
  │   ├── renderPeers()          // Sidebar peer cards
  │   ├── renderTransfers()      // Split into sendList / recvList
  │   ├── renderTransferItem()   // Single transfer with progress bar
  │   └── renderReceived()       // Received files with download buttons
  │
  └── Helpers
      ├── SpeedTracker class     // Sliding window speed calculation
      ├── fmtSize(), fmtSpeed()  // Human-readable formatting
      ├── toast()                // Notification popups
      └── playNotification()     // Audio beep via Web Audio API
```

### Speed tracking

`SpeedTracker` uses a sliding window algorithm:

```javascript
class SpeedTracker {
    constructor(windowMs = 3000) { ... }
    record(bytes)     // Add sample with timestamp
    bytesPerSecond()  // (last.bytes - first.bytes) / timeDelta
}
```

Calculates speed over the last 3 seconds, giving smooth readings that respond to speed changes.

---

## 19. Network Diagram

### Single machine, two browsers

```
┌─────────────────────────────────────────────────────────────┐
│                       LAN (192.168.1.x)                     │
│                                                             │
│  ┌──────────────┐     ┌──────────────────┐    ┌──────────┐ │
│  │   Phone      │     │   Laptop (SparkX)│    │  Tablet   │ │
│  │   Browser    │     │                  │    │  Browser  │ │
│  │              │     │  ./sparkx        │    │           │ │
│  │  Opens:      │     │                  │    │  Opens:   │ │
│  │  https://    │────►│  :53317 HTTPS    │◄───│  https:// │ │
│  │  192.168.1   │     │                  │    │  192.168. │ │
│  │  .42:53317   │     │  ┌────────────┐  │    │  1.42:    │ │
│  │              │◄────│  │ WebSocket  │  │───►│  53317    │ │
│  │              │  WS │  │ Hub        │  │ WS │           │ │
│  │              │     │  └────────────┘  │    │           │ │
│  │  Drag file ──│────►│  ──► disk ──────►│───►│──► saved  │ │
│  └──────────────┘     │                  │    └──────────┘ │
│                       │  mDNS ◄──► mDNS  │                 │
│                       │  UDP  ◄──► UDP   │                 │
│                       └──────────────────┘                 │
└─────────────────────────────────────────────────────────────┘
```

### Two SparkX instances + browsers

```
┌────────────────────────────────────────────────────────────────────┐
│                          LAN                                       │
│                                                                    │
│  ┌────────────────┐     mDNS/UDP      ┌────────────────┐          │
│  │  Machine A     │◄────────────────►│  Machine B     │          │
│  │  sparkx :53317 │                   │  sparkx :53317 │          │
│  │                │   CLI transfer:   │                │          │
│  │                │── POST /send ────►│                │          │
│  │                │                   │                │          │
│  │  Web UI (:53317)                   │  Web UI (:53317)          │
│  │  ┌──────────┐ │                   │  ┌──────────┐ │          │
│  │  │ Browser  │ │   Web transfer:   │  │ Browser  │ │          │
│  │  │ Client   │─│── via Machine A ──│─►│ Client   │ │          │
│  │  └──────────┘ │   server as relay │  └──────────┘ │          │
│  └────────────────┘                   └────────────────┘          │
└────────────────────────────────────────────────────────────────────┘
```

The server acts as a **relay** for browser-to-browser transfers. Files flow: Sender Browser → Server disk → Receiver Browser download. For CLI-to-CLI transfers, files go directly between the two SparkX servers.
