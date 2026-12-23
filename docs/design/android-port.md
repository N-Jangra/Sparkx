# Android Port via gomobile — Feasibility Assessment

> **Status (0.4.0):** done. The Android app is in `android/` and the Go binding in `mobile/`. See [android/README.md](../../android/README.md). The text below is the original assessment.

## Summary

SparkX **can** be embedded into a native Android app via `gomobile bind`, but it
requires a real refactor of the CLI entry point and OS-lifecycle assumptions —
not just a build step. The core file-transfer, TLS, and WebSocket logic is
architecture-agnostic and portable as-is. The blockers are concentrated in
`cmd/sparkx/main.go` and a handful of hardcoded path lookups, so the fix is
localized rather than scattered across the codebase.

This is the same overall pattern used by apps like Tailscale and
Syncthing-Android: bind the Go core as a library, wrap it with a thin Android
Service + Activity.

---

## Must-fix (blockers for `gomobile bind`)

### 1. Process restart via `syscall.Exec` / `exec.Command`
- **Where**: `cmd/sparkx/main.go:217-302` (`makeRestartTLSFunc`, `makeRestartServerFunc`)
- **Problem**: TLS/settings changes are applied today by re-executing the
  binary via `syscall.Exec()` / `exec.Command()`. Android does not support
  process replacement, and `os.Executable()` isn't reliably available inside
  a bound library.
- **Fix**: Replace with an in-process restart — tear down and re-initialize
  the server struct/handlers instead of spawning a new process.

### 2. Signal handling
- **Where**: `cmd/sparkx/main.go:200-202` (`signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)`)
- **Problem**: Graceful shutdown is wired to Unix signals. Android manages
  process lifecycle via Service callbacks (`onDestroy`, `onPause`), not
  SIGINT/SIGTERM.
- **Fix**: Expose an explicit `Stop()` function on the library API that the
  Android Service calls from its own lifecycle callbacks.

### 3. Hardcoded home-directory paths
- **Where**:
  - `internal/server/tls.go:20-26` (`~/.sparkx` cert storage)
  - `internal/security/trust.go:18-24` (`~/.sparkx/trusted.json`)
  - `internal/transfer/metadata.go:23-27` (`~/.sparkx/meta`)
  - `internal/server/transfers.go:79-83` (`~/.sparkx/transfers`)
  - `cmd/sparkx/main.go:94-97` (falls back to `/tmp/sparkx-web-transfers`)
- **Problem**: None of these paths exist on Android; `$HOME` and `/tmp`
  aren't meaningful the same way.
- **Fix**: Accept an injected storage directory at init time (Android
  supplies `context.getFilesDir()` / `context.getCacheDir()`), and remove
  internal `os.UserHomeDir()` resolution from these packages.

### 4. Hostname resolution
- **Where**: `cmd/sparkx/main.go:65`, `internal/config/load.go:32-36`
  (`os.Hostname()`)
- **Problem**: Android devices often report generic/unreliable hostnames,
  affecting device naming in discovery/mDNS.
- **Fix**: Pass the device name in via the library init call instead of
  relying on `os.Hostname()`; keep the existing random-name fallback for
  when none is supplied.

---

## Major limitations (works, but degraded — not a code blocker)

### 5. mDNS / zeroconf discovery
- **Where**: `internal/discovery/announcer.go`, `internal/discovery/browser.go`
  (`github.com/grandcat/zeroconf`)
- **Problem**: Android restricts multicast on WiFi (requires acquiring a
  `MulticastLock` explicitly) and mDNS/broadcast often doesn't work at all on
  cellular or enterprise networks.
- **Impact**: This is the part most likely to disappoint — discovery
  reliability will be noticeably worse than on desktop. Needs testing on a
  real device; emulator networking won't be representative.

### 6. UDP broadcast discovery
- **Where**: `internal/discovery/udp.go:46-50, 94-95`
- **Problem**: Broadcast to `255.255.255.255` is restricted on Android and
  may require `CHANGE_NETWORK_STATE` and still fail depending on network
  configuration.
- **Impact**: Fallback discovery path, same caveats as mDNS above.

### 7. QUIC transport
- **Where**: `internal/server/quic.go` (`github.com/quic-go/quic-go`)
- **Problem**: Pure Go, no CGO — should work, but untested on Android
  specifically.
- **Impact**: Optional feature today; low risk, needs verification.

---

## Non-issues

- **Web UI / embedded assets** — `internal/web/embed.go` uses `//go:embed`,
  fully portable, no filesystem assumptions. No changes needed.
- **Platform-specific app listing** (`internal/web/apps_linux.go` etc.) —
  already degrades gracefully via `apps_stub.go` on unsupported platforms.
- **General file I/O** — standard `os`/`filepath` calls throughout transfer,
  config, and security packages; no symlinks or POSIX-only behavior. Portable
  once paths are injected (see #3).

---

## Dependency check

No CGO dependencies anywhere in the module graph — everything is pure Go:

| Dependency | Purpose | Android risk |
|---|---|---|
| `github.com/gorilla/websocket` | Web UI transport | None — pure Go |
| `github.com/grandcat/zeroconf` | mDNS discovery | Network-capability risk only, not code-level |
| `github.com/quic-go/quic-go` | Optional QUIC transport | Untested, likely fine |

---

## Suggested plan

1. **Refactor the entrypoint into a library API** — something like
   `sparkx.Start(config) (*Handle, error)` / `handle.Stop()`, with `config`
   carrying the storage directory, device name, and TLS/port options that are
   currently resolved from the OS or CLI flags.
2. **Remove OS-process assumptions** — replace `syscall.Exec`/`exec.Command`
   restart logic with in-process re-init; drop signal handling in favor of
   the exposed `Stop()`.
3. **Inject paths instead of resolving `$HOME`** — thread a storage root
   through config into `tls.go`, `trust.go`, `metadata.go`, `transfers.go`.
4. **Run `gomobile bind`** to produce the `.aar` for Android.
5. **Write the Android side** — a Foreground Service hosting the bound
   library, an Activity/WebView pointed at the embedded web UI, and explicit
   acquisition of a `MulticastLock` before starting discovery.
6. **Test discovery on real hardware** — mDNS/UDP broadcast behavior on
   Android WiFi needs verification on an actual device; the emulator's
   virtual networking won't surface the real restrictions.

Rough shape: a few days for the Go-side refactor and bind, then Android-side
plumbing plus discovery testing that needs a real device.

---

## Makefile — desktop + Android targets

Once the library refactor (step 1-3 above) is done, the existing `Makefile`
gains an `android` target alongside the current `build` target. `gomobile
bind` needs the Android SDK/NDK on `PATH` (`ANDROID_HOME` /
`ANDROID_NDK_HOME`), so guard it rather than making it part of the default
`build`:

```make
BIN        := sparkx
VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS    := -ldflags "-X github.com/estra/sparkx/internal/server.Version=$(VERSION)"
PLATFORMS  := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

# Android output
AAR_OUT    := build/android/sparkx.aar
ANDROID_PKG := github.com/estra/sparkx/mobile   # library package passed to gomobile bind

.PHONY: build run test clean cross lint android android-deps all

# Desktop CLI (default)
build:
	go build $(LDFLAGS) -o $(BIN) ./cmd/sparkx

run: build
	./$(BIN)

# Android .aar via gomobile bind
android: android-deps
	@mkdir -p $(dir $(AAR_OUT))
	gomobile bind -target=android -androidapi 24 -o $(AAR_OUT) $(LDFLAGS) $(ANDROID_PKG)
	@echo "Done: $(AAR_OUT)"

# One-time gomobile setup; safe to re-run
android-deps:
	@command -v gomobile >/dev/null 2>&1 || go install golang.org/x/mobile/cmd/gomobile@latest
	gomobile init

# Build both desktop CLI and Android .aar
all: build android

test:
	go test -race -count=1 ./...

clean:
	rm -f $(BIN) $(BIN)-*
	rm -rf build/android

lint:
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run ./... || echo "golangci-lint not installed, skipping"

cross:
	@for platform in $(PLATFORMS); do \
		os=$$(echo $$platform | cut -d/ -f1); \
		arch=$$(echo $$platform | cut -d/ -f2); \
		output=$(BIN)-$$os-$$arch; \
		if [ "$$os" = "windows" ]; then output=$$output.exe; fi; \
		echo "Building $$output..."; \
		GOOS=$$os GOARCH=$$arch go build $(LDFLAGS) -o $$output ./cmd/sparkx; \
	done
```

Usage:

```bash
make build      # desktop CLI only (default, no Android SDK required)
make android    # Android .aar only (requires ANDROID_HOME/ANDROID_NDK_HOME)
make all         # both
```

Notes:
- `android-deps` installs `gomobile` and runs `gomobile init` once; cheap to
  re-run, so it's a dependency of `android` rather than a separate manual step.
- `ANDROID_PKG` points at the new library package (e.g. `mobile/` or
  `pkg/mobile/`) exposing `Start(config) *Handle` / `Stop()` — not
  `cmd/sparkx`, since `gomobile bind` binds an importable package, not a
  `main`.
- `make build` stays dependency-free so CI/desktop builds aren't forced to
  have the Android SDK installed; only `make android` / `make all` need it.
