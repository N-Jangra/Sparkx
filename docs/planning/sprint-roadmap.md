# SparkX — Sprint Workflow

A phased roadmap to build a high-performance, local file-sharing tool (LocalSend-style) in Go — from MVP to production-grade.

---

## Overview

| Phase | Focus | Duration | Status |
|-------|-------|----------|--------|
| Sprint 0 | Project setup & scaffolding | 1 week | DONE |
| Sprint 1 | Discovery layer | 2 weeks | DONE |
| Sprint 2 | MVP transfer engine | 2–3 weeks | DONE |
| Sprint 3 | Security hardening | 1–2 weeks | DONE |
| Sprint 4 | Performance (chunking, parallelism) | 2 weeks | DONE |
| Sprint 5 | Large files & resume support | 2 weeks | DONE |
| Sprint 6 | Polish, QUIC & web UI | 2 weeks | DONE |
| Sprint 7 | Web frontend enhancements | 1 week | DONE |

---

## Sprint 0: Project Setup & Scaffolding

**Goal:** Working dev environment, project structure, and base config.

### Tasks

| # | Task | Output |
|---|------|--------|
| 0.1 | Initialize Go module | `go.mod`, `go.sum` |
| 0.2 | Project structure | `cmd/`, `pkg/`, `internal/` layout |
| 0.3 | Config (flags/env) | Port, discovery interval, chunk size |
| 0.4 | Logging | Structured logger, debug mode |
| 0.5 | Basic HTTP server skeleton | Health endpoint `/health` |
| 0.6 | Makefile / scripts | `make run`, `make build` |
| 0.7 | README | Quick start, architecture overview |

### Deliverables

```
sparkx/
├── cmd/
│   └── sparkx/
│       └── main.go
├── internal/
│   ├── config/
│   ├── server/
│   └── discovery/ (placeholder)
├── pkg/
│   └── (shared libs)
├── go.mod
├── Makefile
├── README.md
└── docs/planning/sprint-roadmap.md (this file)
```

---

## Sprint 1: Discovery Layer

**Goal:** Devices on the same LAN discover each other automatically.

### Tasks

| # | Task | Output |
|---|------|--------|
| 1.1 | mDNS library integration | e.g. `github.com/grandcat/zeroconf` |
| 1.2 | Service announcement | Device broadcasts presence on LAN |
| 1.3 | Service browsing | Discover other SparkX instances |
| 1.4 | Peer model | `Peer{ID, Name, IP, Port}` struct |
| 1.5 | Peer list + TTL | Expire stale peers after timeout |
| 1.6 | UDP broadcast fallback | For networks where mDNS is blocked |
| 1.7 | Manual IP entry | Add peer by IP:port when discovery fails |
| 1.8 | Unit tests | Mock discovery, verify peer lifecycle |

### Deliverables

- `internal/discovery/` package
- CLI output: `Discovered peers: [Device-A 192.168.1.10:53321]`
- Docs: discovery flow diagram

---

## Sprint 2: MVP Transfer Engine

**Goal:** Basic send/receive of files and text over HTTPS.

### Tasks

| # | Task | Output |
|---|------|--------|
| 2.1 | TLS setup | Self-signed cert generation or pre-shared |
| 2.2 | REST API design | `/info`, `/send`, `/receive` |
| 2.3 | Send file endpoint | `POST /send` multipart upload |
| 2.4 | Receive flow | Download endpoint, save to path |
| 2.5 | Text/clipboard sharing | `POST /text` endpoint |
| 2.6 | Transfer request flow | Sender initiates → receiver confirms |
| 2.7 | Basic CLI | `sparkx send <file> <peer>` |
| 2.8 | Basic CLI receive | `sparkx receive` (run as receiver) |
| 2.9 | Folder transfer (optional) | Zip or recursive send |

### Deliverables

- Working end-to-end file transfer between two devices
- HTTPS-only transport
- Basic progress output (bytes transferred)

### API (MVP)

```
GET  /info          → device info
POST /send          → initiate transfer (file/text)
POST /receive/{id}  → accept and download
```

---

## Sprint 3: Security Hardening

**Goal:** Strong identity and transport security.

### Tasks

| # | Task | Output |
|---|------|--------|
| 3.1 | Certificate fingerprint display | Show fingerprint on first run |
| 3.2 | Trust store | Persist trusted peer fingerprints |
| 3.3 | Fingerprint validation | Reject unknown peers or prompt |
| 3.4 | Optional E2E file encryption | AES-GCM per file |
| 3.5 | Secure defaults | No plain HTTP, only TLS |
| 3.6 | Security docs | Threat model, trust model |

### Deliverables

- Trust model doc
- `~/.sparkx/trusted.json` or equivalent
- MITM resistance via fingerprint checks

---

## Sprint 4: Performance — Chunking & Parallelism

**Goal:** Faster transfers via parallel chunks and HTTP/2.

### Tasks

| # | Task | Output |
|---|------|--------|
| 4.1 | Chunk API design | `POST /transfer/chunk/{fileID}/{chunkID}` |
| 4.2 | Sender: split file into chunks | Configurable chunk count (e.g. 8–16) |
| 4.3 | Receiver: assemble chunks | `WriteAt` for correct offsets |
| 4.4 | HTTP/2 support | Enable in server + client |
| 4.5 | TransferManager | Session tracking, progress |
| 4.6 | Worker pool | Concurrent chunk goroutines |
| 4.7 | Zero-copy IO | `io.Copy`, buffer pooling |
| 4.8 | Benchmark | 1GB file before/after |

### Deliverables

- 2–5x speedup on LAN
- `internal/transfer/manager.go`
- Basic progress bar in CLI

---

## Sprint 5: Large Files & Resume Support

**Goal:** Handle large files and interrupted transfers.

### Tasks

| # | Task | Output |
|---|------|--------|
| 5.1 | Transfer metadata format | `.transfer-meta.json` schema |
| 5.2 | Persist received chunks | Track `[0,1,2,5,6]` |
| 5.3 | Resume request | Sender sends only missing chunks |
| 5.4 | Smart compression | Skip for mp4, zip, jpg; use gzip for text/json |
| 5.5 | Adaptive chunk size | 8MB fast LAN, 512KB slow WiFi |
| 5.6 | Cancellation | Graceful abort mid-transfer |
| 5.7 | Cleanup on failure | Remove partial files |

### Deliverables

- Resume works across restarts
- Compression detection heuristics
- Docs: resume flow

---

## Sprint 6: Polish, QUIC & Web UI

**Goal:** Production-ready with a built-in web frontend.

### Tasks

| # | Task | Output | Status |
|---|------|--------|--------|
| 6.1 | QUIC transport (optional) | `github.com/quic-go/quic-go` | DONE |
| 6.2 | QUIC vs HTTP/2 benchmark | Pick default transport | DONE |
| 6.3 | Web UI | Embedded SPA with WebSocket hub | DONE |
| 6.4 | Multi-platform build | Windows, macOS, Linux binaries | DONE |
| 6.5 | Packaging | .deb, .rpm, Homebrew | DONE |
| 6.6 | Docs & release notes | Full README, changelog | DONE |
| 6.7 | Performance tuning | Final benchmarks, profile | DONE |

### Deliverables

- Release artifacts for major platforms
- Performance comparison table in README
- Optional QUIC path for “pro” mode

---

## Sprint Flow Diagram

```
Sprint 0 ► Sprint 1 ► Sprint 2 ► Sprint 3 ► Sprint 4 ► Sprint 5 ► Sprint 6 ► Sprint 7
  │            │           │           │           │           │           │           │
  └ Setup      └ Discovery └ HTTPS     └ Security  └ Chunking  └ Resume    └ Web UI    └ Polish
```

---

## Dependencies (Go)

| Package | Purpose |
|---------|---------|
| `github.com/grandcat/zeroconf` | mDNS discovery |
| `github.com/quic-go/quic-go` | QUIC transport |
| `github.com/gorilla/websocket` | WebSocket hub for web UI |
| Standard lib | `net/http`, `crypto/tls`, `compress/gzip`, `embed` |

---

## Definition of Done (Per Sprint)

- [x] Code compiles and tests pass
- [x] New features demoed (manual or automated)
- [x] Docs updated (README, WORKFLOW, USAGE, ARCHITECTURE)
- [x] No known critical bugs
- [x] Sprint review notes captured

---

## Notes

- All 8 sprints are complete.
- The project is production-ready with both CLI and web UI.
- See [docs/ARCHITECTURE.md](../ARCHITECTURE.md) for detailed internals.
- Future work: mobile-optimized UI, folder transfer, QR code sharing.
