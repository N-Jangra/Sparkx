# SparkX — MVP Specification

A single, reliable reference for building a fast, secure, local file-sharing tool — from MVP vision through to optimized architecture.

---

## 1. What Is SparkX?

SparkX is an open-source tool for **fast, secure local file and message sharing** between devices on the same network. It is a cross-platform, privacy-focused alternative to AirDrop. It works **without internet** or third-party servers.

---

## 2. Core Value (MVP Vision)

**Make sharing files between any devices on the same local network:**

- **Fast**
- **Secure**
- **No internet needed**
- **No accounts or cloud storage**

**Minimum Viable Product:** reliable device-to-device transfer over local network.

---

## 3. MVP Features

These are the essential features that make the product work.

| Feature | Description |
|---------|-------------|
| **Automatic Local Discovery** | Devices on the same Wi-Fi/LAN find each other automatically. |
| **Peer-to-Peer Transfer** | Files go directly from sender to receiver. No intermediaries. |
| **Secure Transport** | Transfers over HTTPS/TLS. Data on the wire is encrypted. |
| **Cross-Platform** | Target: Windows, macOS, Linux (mobile as future phase). |
| **Multiple Payload Types** | Files (any type), folders (recursive/zip), text/clipboard. |
| **No Accounts / No Cloud** | No login, signup, or cloud upload. Everything stays on the local network. |

---

## 4. How It Works — MVP Architecture

### Flow

1. **Network** — Devices join the same LAN.
2. **Discovery** — Devices broadcast and discover each other (mDNS + UDP fallback).
3. **Connection** — Handshake via REST API over local IP.
4. **Security** — HTTPS/TLS encrypts the session.
5. **Transfer** — File/text flows directly between devices.
6. **Confirmation** — Receiver approves the transfer (no silent sends).
7. **Completion** — Receiver saves file to chosen location.

### Component Summary

| Step | Component | What Happens |
|------|-----------|--------------|
| 1 | Network | Devices on same LAN |
| 2 | Discovery | mDNS / UDP broadcast, peer list |
| 3 | Connection | REST API handshake |
| 4 | Security | HTTPS/TLS |
| 5 | Transfer | Direct stream |
| 6 | Completion | Receiver saves locally |

### MVP API

```
GET  /info          → Device info, fingerprint
GET  /peers         → List discovered peers
POST /send          → Initiate transfer (file/text)
GET  /receive/{id}  → Download file or text
```

---

## 5. What SparkX Is Not

| Not | Clarification |
|-----|----------------|
| Cloud sync | Local network only. |
| Internet file share | No internet by default. |
| Backup/sync tool | Ad-hoc sharing, not Dropbox/Syncthing replacement. |

---

## 6. MVP Outcome

Solve one problem well:

> **Securely exchange data between devices you control** — offline, without vendor lock-in.

Target users:

- Cross-platform workflows (Android ↔ iPhone ↔ PC)
- People who avoid cloud services for sensitive data
- Need for fast Wi-Fi transfers

---

## 7. Post-MVP: Upgrade Path

After MVP works end-to-end, these improvements make it faster and more robust.

### 7.1 Speed

| Current (MVP) | Improvement |
|---------------|-------------|
| Single stream per file | **Parallel chunked transfer** — split file into 8–16 chunks, transfer concurrently. |
| REST overhead | **HTTP/2** — multiplexing, lower overhead. |
| No optimization | **Zero-copy** — `io.Copy`, pooled buffers, `sendfile` where supported. |

### 7.2 Architecture

| Current (MVP) | Improvement |
|---------------|-------------|
| Stateless handlers | **TransferManager** — session tracking, progress, cancellation. |
| Blocking flow | **Event-driven** — worker pool, transfer queue via channels. |

### 7.3 Security

| Current (MVP) | Improvement |
|---------------|-------------|
| TLS only | **Fingerprint validation** — trust store, MITM mitigation. |
| Transport encryption | **Optional E2E** — AES-GCM per file. |

### 7.4 Network & Large Files

| Current (MVP) | Improvement |
|---------------|-------------|
| mDNS only | **Smart discovery** — mDNS + UDP fallback + manual IP. |
| No resume | **Resume support** — `.transfer-meta.json`, send only missing chunks. |
| Fixed transfer | **Adaptive chunk size** — 8MB fast LAN, 512KB slow WiFi. |
| All uncompressed | **Smart compression** — skip for mp4/zip/jpg; gzip for text/json. |

### 7.5 Optional Pro Layer

- **QUIC (HTTP/3)** — less head-of-line blocking, faster setup.
- **Layered design** — UI → Transfer Manager → Session/Chunk Engine → Secure Transport → Discovery.

---

## 8. Performance Targets (Post-MVP)

| Version | ~1GB LAN Transfer |
|---------|-------------------|
| MVP (single stream) | 60–80 MB/s |
| Chunked HTTP/2 | 100–110 MB/s |
| QUIC + chunking | 110–120+ MB/s |

*On gigabit LAN. Real limits: disk, NIC, router.*

---

## 9. MVP Stack

| Layer | Choice |
|-------|--------|
| Language | Go |
| Discovery | mDNS (zeroconf) + UDP fallback |
| Transport | HTTPS/TLS (REST) |
| Dependencies | `github.com/grandcat/zeroconf` |

---

## 10. Definition of Done (MVP)

- [ ] Devices discover each other on same LAN
- [ ] File transfer works end-to-end over HTTPS
- [ ] Text/clipboard sharing works
- [ ] Receiver must approve transfer
- [ ] No internet, no accounts, no cloud
- [ ] CLI: `send` and `receive` commands

---

*Single source of truth for SparkX MVP. Use [work-plan.md](work-plan.md) for step-by-step implementation.*
