---
name: Go→Rust Migration Analysis
description: SparkX v6 performance analysis for a Go-to-Rust rewrite — hot paths, per-component speed gains, and final recommendation
type: project
originSessionId: 893f399e-3963-41b2-82f1-605cb37f870c
---
# Go → Rust Speed Difference for SparkX v6

## TL;DR
**5–25% faster in practice**, occasionally hitting **2x in specific hot paths**. SparkX is fundamentally I/O-bound, not CPU-bound — not a "10x speed" scenario.

---

## By Hot Path

| Component | Go Today | Rust Gain | Why |
|---|---|---|---|
| Chunked parallel file read/write | ~1–2 GB/s (disk-limited) | 0–5% | Already disk-limited; no GC pressure to eliminate |
| Gzip streaming compression | ~200–400 MB/s | 5–15% | `flate2` (Rust) marginally faster than `compress/gzip` |
| TLS 1.3 handshake | Fast | 10–20% | `rustls` has lower latency than Go's `crypto/tls` |
| WebSocket hub fan-out | Single-threaded mutex | 20–40% | `tokio::broadcast` is lock-free; eliminates bottleneck under many peers |
| JSON serialization | `encoding/json` | 10–30% | `serde_json` is consistently faster |
| Memory allocations (GC pauses) | 1–5ms GC pauses | Eliminates | Go's GC causes periodic stutters during large transfers |
| QUIC (currently unused) | `quic-go` | 15–25% | `quinn` outperforms `quic-go` on throughput benchmarks |

---

## Where You'd Actually Feel It

- **GC pause elimination**: Most real benefit. During large transfers, Go's GC causes 1–10ms latency spikes. Rust has none — matters for jitter, not throughput.
- **Network/disk is the real bottleneck**: Both languages can saturate 1 Gbps LAN equally.
- **WebSocket hub**: Genuine CPU bottleneck under 10+ simultaneous peers — Rust gives real measurable gain here.

---

## What You'd Be Giving Up

- ~3,000–4,000 LOC Go → ~5,000–6,000 LOC Rust
- `gorilla/websocket` → `tokio-tungstenite`
- `zeroconf` (mDNS) → `mdns-sd` (less mature)
- `quic-go` → `quinn` (different API)
- Much slower compile/iteration cycle

---

## Recommendation

**Don't rewrite.** Do these instead:

1. **Short term (Go):** Enable QUIC — infrastructure already exists in `server/quic.go` but is unused. Likely 15–30% throughput gain on LAN with zero language switch.
2. **Medium term (Go):** Replace `compress/gzip` with `klauspost/compress` — drop-in replacement, 20–30% faster.
3. **Long term (Rust):** Only worth it for embedded/constrained environments or deterministic latency under heavy concurrent load.

**Why:** The bottleneck is I/O (disk + network), not Go's runtime. The rewrite cost far exceeds the gain for a LAN file transfer tool.
