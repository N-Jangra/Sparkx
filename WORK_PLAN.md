# SparkX — Step-by-Step Work Plan

A linear, actionable guide from project start to release. Follow in order.

---

## Phase 1: Bootstrap

### Step 1
Create the Go module.
```bash
go mod init sparkx
```

### Step 2
Create the directory structure.
```
mkdir -p cmd/sparkx internal/config internal/server internal/discovery internal/transfer pkg
```

### Step 3
Add `cmd/sparkx/main.go` with a minimal entry point that prints "SparkX" and exits.

### Step 4
Run `go build ./cmd/sparkx` and confirm it compiles.

### Step 5
Add `internal/config/config.go`: struct with `Port`, `DeviceName`, `ChunkSize`, `Debug`. Load from flags or env vars.

### Step 6
Add `internal/config/load.go`: parse flags (cobra or standard flag), validate port range, set defaults.

### Step 7
Wire config into `main.go`. Print config values when `--debug` is set.

### Step 8
Add structured logging (e.g. `log/slog`): log level from config, format (text/json).

### Step 9
Create `internal/server/server.go`: HTTP server struct with config, mux, and `Start()` / `Stop()`.

### Step 10
Add `/health` handler returning `{"status":"ok"}`. Mount it in the server.

### Step 11
Start the server from `main.go` on config port. Test with `curl localhost:PORT/health`.

### Step 12
Add a `Makefile` with targets: `build`, `run`, `test`, `clean`.

### Step 13
Write `README.md` with: project description, architecture diagram (ASCII), quick start, build instructions.

---

## Phase 2: Discovery

### Step 14
Add dependency: `go get github.com/grandcat/zeroconf`

### Step 15
Create `internal/discovery/peer.go`: define `Peer` struct (ID, Name, IP, Port, LastSeen).

### Step 16
Create `internal/discovery/announcer.go`: use zeroconf to register SparkX service on LAN. Use config port and device name.

### Step 17
Add announcer lifecycle: start on server start, stop on server stop. Run in background goroutine.

### Step 18
Create `internal/discovery/browser.go`: browse for `_sparkx._tcp` (or chosen service type). Parse discovered entries into `Peer` structs.

### Step 19
Create `internal/discovery/registry.go`: in-memory peer store with mutex. Methods: `Add(Peer)`, `Remove(id)`, `List()`, `Get(id)`.

### Step 20
Add TTL logic: periodically remove peers not seen for N seconds (e.g. 30). Run cleanup goroutine.

### Step 21
Expose peers via REST: add `GET /peers` handler returning JSON list of discovered peers.

### Step 22
Add UDP broadcast fallback: if mDNS fails or no peers found, send UDP broadcast on configurable port. Listen for responses.

### Step 23
Add manual peer: `POST /peers` with body `{"ip":"192.168.1.10","port":53321}` to add peer manually.

### Step 24
Write unit tests for registry (add, remove, TTL). Mock announcer/browser interfaces if needed.

---

## Phase 3: MVP Transfer — TLS & API

### Step 25
Create `internal/server/tls.go`: generate self-signed TLS cert (ECDSA or RSA) on first run. Persist to `~/.sparkx/cert.pem` and `key.pem` (or project dir for dev).

### Step 26
Configure HTTP server to use TLS. Disable HTTP (plain) entirely.

### Step 27
Add `GET /info` handler: return device name, port, fingerprint (SHA256 of cert), version.

### Step 28
Create `internal/transfer/types.go`: `TransferRequest` (files, text), `TransferResponse` (id, status).

### Step 29
Add `POST /send` handler: accept multipart form (files and/or text). Generate transfer ID, store in memory, return ID to caller.

### Step 30
Create in-memory transfer queue: map `transferID -> pending transfer`. Add mutex.

### Step 31
Add `GET /receive/{id}` handler: stream file bytes for given transfer ID. Set `Content-Disposition` header. Return 404 if not found.

### Step 32
Implement receiver confirmation flow: sender sends request, receiver must call `POST /accept/{id}` or similar before data is served. (Or use one-shot: sender uploads, receiver downloads in one flow.)

### Step 33
Add `POST /text` handler: accept plain text, store, return ID. `GET /receive/{id}` returns text with appropriate Content-Type.

### Step 34
Add sender client in `internal/transfer/client.go`: `SendFile(peer, path)`, `SendText(peer, text)`. Use `http.Client` with TLS, skip verify for self-signed (or use custom CA).

### Step 35
Add CLI command `send`: `sparkx send <file|--text ""> <peer-id|ip:port>`. Resolve peer from discovery or manual. Call client.

### Step 36
Add CLI command `receive`: `sparkx receive` starts server and waits. Optional: `receive --save-dir ./downloads`.

### Step 37
Add progress output: wrap `io.Copy` with progress reader that logs bytes/sec every 500ms.

### Step 38
Test end-to-end: run on two machines (or two terminals with different ports). Send file, verify it arrives.

---

## Phase 4: Security

### Step 39
Display certificate fingerprint on first run. Print: `Your fingerprint: ab:cd:ef:...`. Document in README.

### Step 40
Create `~/.sparkx/trusted.json`: store `{ "peer_id": "fingerprint" }`. Create dir if missing.

### Step 41
When connecting to peer, fetch peer's `/info` and compare fingerprint. If not in trusted.json, prompt: "Trust this peer? (y/n)" or fail in non-interactive mode.

### Step 42
On trust, append to trusted.json. On reject, abort connection.

### Step 43
Add optional E2E encryption: generate ephemeral AES-GCM key, encrypt file before send, send key wrapped in recipient's public key (or out-of-band). Document as optional.

### Step 44
Write `docs/SECURITY.md`: threat model, trust model, what is/isn't protected.

---

## Phase 5: Performance — Chunking

### Step 45
Design chunk API: `POST /transfer/chunk/{sessionID}/{fileID}/{chunkIndex}` with body = chunk bytes. `GET /transfer/meta/{sessionID}` returns file metadata and chunk count.

### Step 46
Create `internal/transfer/session.go`: `TransferSession` (ID, Files with sizes, total chunks, status).

### Step 47
Sender: add `SendFileChunked(peer, path)` — compute chunk count (e.g. fileSize / 2MB), create session, register on receiver.

### Step 48
Sender: spawn N goroutines (e.g. 8), each sends chunk via `POST /transfer/chunk/...`. Use `sync.WaitGroup` to wait for all.

### Step 49
Receiver: add chunk handler. Write to file using `os.File.WriteAt(chunkData, offset)`. Pre-allocate file with `File.Truncate(size)`.

### Step 50
Enable HTTP/2: ensure TLS is used (HTTP/2 requires TLS in browsers; Go client supports it automatically). Verify with `curl --http2`.

### Step 51
Create `internal/transfer/manager.go`: `TransferManager` with `ActiveTransfers` map, methods to start/cancel/track progress.

### Step 52
Add progress tracking: shared atomic or mutex-protected progress counter. Expose via `GET /transfer/progress/{sessionID}`.

### Step 53
Use `io.CopyBuffer` with `sync.Pool` for buffers. Benchmark before/after.

### Step 54
Benchmark 1GB file: single stream vs chunked. Document speedup in README.

---

## Phase 6: Large Files & Resume

### Step 55
Define `.transfer-meta.json` schema: `{ "sessionID", "file", "size", "chunks", "receivedChunks": [0,1,2] }`.

### Step 56
Receiver: on chunk received, append chunk index to metadata. Persist to disk after each chunk.

### Step 57
On server restart or reconnect, load metadata. Compute missing chunks.

### Step 58
Add `GET /transfer/missing/{sessionID}`: returns list of missing chunk indices.

### Step 59
Sender: if receiver returns missing chunks, resend only those. Update metadata on receiver.

### Step 60
Add compression detection: by extension or magic bytes, skip compression for `.mp4`, `.zip`, `.jpg`, etc. Use `compress/gzip` for `.txt`, `.json`, `.log`.

### Step 61
Add adaptive chunk size: measure RTT or throughput, choose 8MB (fast) vs 512KB (slow). Start with fixed, add heuristic later.

### Step 62
Add cancellation: `DELETE /transfer/{sessionID}`. Sender stops sending; receiver cleans up partial file.

### Step 63
On transfer failure, delete partial file and metadata. Option: `--keep-partial` for debugging.

---

## Phase 7: Polish & Release

### Step 64
Optionally add QUIC: `go get github.com/quic-go/quic-go`. Implement QUIC server and client for transfer.

### Step 65
Benchmark QUIC vs HTTP/2. Document in README. Choose default (HTTP/2 is simpler; QUIC for max speed).

### Step 66
Add TUI (optional): use `github.com/charmbracelet/bubbletea` or similar. Show peers, transfer progress.

### Step 67
Cross-compile: `go build -o sparkx-linux ./cmd/sparkx`, same for darwin, windows.

### Step 68
Add version flag: `sparkx --version` prints semver from `main.Version` or ldflags.

### Step 69
Create `.deb` / `.rpm` package (optional): use `nfpm` or similar. Add to Makefile `make package`.

### Step 70
Final README: architecture, features, performance table, install instructions, usage examples.

### Step 71
Write `CHANGELOG.md`: list versions and changes.

### Step 72
Tag release: `git tag v0.1.0`. Document release process.

---

## Quick Reference: Step → Deliverable

| Steps | Deliverable |
|-------|-------------|
| 1–13 | Project runs, `/health` works |
| 14–24 | Peers discovered on LAN |
| 25–38 | File + text transfer over HTTPS |
| 39–44 | Trust store, fingerprint validation |
| 45–54 | Chunked parallel transfer, 2–5x faster |
| 55–63 | Resume, compression, cancellation |
| 64–72 | QUIC option, packaging, release |

---

## Notes

- Each step should be completable in 15–60 minutes.
- Do not skip steps that create dependencies (e.g. TLS before transfer).
- Run `go test ./...` after each phase.
- Commit after each step or small logical group.
