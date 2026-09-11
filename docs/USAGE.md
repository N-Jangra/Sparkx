# SparkX Usage Guide

A complete guide to using SparkX for local file sharing — from installation to advanced features.

---

## Table of Contents

1. [Installation](#1-installation)
2. [Starting SparkX](#2-starting-sparkx)
3. [Using the Web UI](#3-using-the-web-ui)
4. [Send Panel](#4-send-panel)
5. [Receive Panel](#5-receive-panel)
6. [Receive Path & Auto-Save Settings](#6-receive-path--auto-save-settings)
7. [Transfer Flow (How It Works)](#7-transfer-flow-how-it-works)
8. [Using the CLI](#8-using-the-cli)
9. [The Tunnel (Sharing with Any Device)](#9-the-tunnel-sharing-with-any-device)
10. [How Discovery Works](#10-how-discovery-works)
11. [Configuration Options](#11-configuration-options)
12. [Troubleshooting](#12-troubleshooting)

---

## 1. Installation

### Prerequisites

- Go 1.24 or later

### Build from source

```bash
git clone <repo-url>
cd sparkx
make build
```

This produces a single `sparkx` binary in the project directory.

### Cross-compile for other platforms

```bash
make cross
```

Produces binaries for Linux (amd64/arm64), macOS (amd64/arm64), and Windows (amd64).

### Verify the build

```bash
./sparkx --version
# SparkX dev
```

---

## 2. Starting SparkX

Run the binary with no subcommand to start the server:

```bash
./sparkx
```

You will see output like:

```
  ⚡ SparkX is running

  Server:    https://localhost:53317
  Tunnel:    https://192.168.1.42:53317
  Device:    sparkx

  Open the tunnel URL in any browser on your network to share files.
  Press Ctrl+C to stop.
```

### What happens on start

1. A self-signed TLS certificate is generated (or loaded from `~/.sparkx/`) for encrypted connections.
2. The HTTPS server starts on port `53317` (default).
3. mDNS and UDP discovery begin broadcasting your device on the LAN.
4. The web frontend is served and ready for browser connections.
5. The **tunnel URL** is printed — this is the address any device on your network can open.

### Custom settings

```bash
./sparkx --port 8443 --device-name "my-laptop" --debug
```

---

## 3. Using the Web UI

The web UI is the easiest way to use SparkX. No extra software is needed — just a browser.

### Opening the UI

On any device connected to the same network, open the **tunnel URL** shown at startup:

```
https://192.168.1.42:53317
```

> **Note:** Your browser will show a security warning because SparkX uses a self-signed certificate. This is expected and safe for LAN use. Click **"Advanced"** then **"Proceed"** (or equivalent) to continue.

### UI Layout

The web UI is view-based and optimized for both desktop and mobile:

- **Receive** — Your profile, Quick Save toggle, and incoming transfer list.
- **Send** — Select files/text/apps → staged list → radar view to pick a device.
- **History** — Combined Send/Receive history with tags and Clear All.
- **Transfer** — Dedicated progress view with Cancel/Done controls.
- **Tunnel** — Tunnel URL and connected tunnel devices (block/end).
- **Settings** — Transfer controls, appearance, language, server settings, and help.

On mobile, the bottom nav switches between views.

### Setting your name

In the Receive view, edit your device name. This is the label other peers see.

---

## 4. Send Panel

The Send view uses a staged flow and a radar device picker.

### Sending files/text/apps

1. Choose **Files/Media/Paste/Text/Folder/Apps**.
2. Review the **staged list** (remove individual items or clear all).
3. Tap **Next** to open the **radar** view.
4. Tap a device on the radar to send.
5. The transfer appears in **History** and the **Transfer** view shows live progress.

### Paste/Text

- **Paste** tries the clipboard first; if blocked, a text box opens for manual paste.
- **Text** opens a compose box; text is delivered as text and can be copied by the receiver.

---

## 5. Receive Panel

The Receive view focuses on your device and incoming transfers.

### Incoming transfer prompt

Incoming requests appear in a modal with **Accept / Reject**.
You can enable **Auto-accept** or **PIN protection** in Settings.

### Progress and completion

- Accepted transfers show live progress in the **Transfer** view.
- **Quick Save** controls automatic downloads when a transfer completes.

---

## 6. Receive Path & Auto-Save Settings

Located in **Settings → Receive** (and **Settings → Media Gallery** for media-only saves).

### Two kinds of receive path

| Scope | Where it applies | How to set |
|-------|------------------|------------|
| **Server** | Where *this* SparkX server saves files it receives (from any sender) | Start with `--receive-dir /path` or set `SPARKX_RECEIVE_DIR`. Shown in **Settings → Server Info** as "Server receive path". |
| **Browser (this device)** | Where *your* browser saves files when you receive them | Settings → Receive: **Change** (Chrome/Edge) to pick a folder. **Firefox does not support this API**, so it always uses Downloads there. |

### Auto-save on receive (toggle)

- **On** (default) — Files are automatically saved when a transfer reaches 100%.
- **Off** — Files appear in the Received Files list with a manual "Download" button.

The setting is persisted in your browser's localStorage.

### Browser save location

- By default, files go to your browser's download folder (shown as "Browser default (Downloads)").
- On Chrome/Edge, click **Change** to pick a folder (File System Access API). The label updates to the chosen folder name.
- **Firefox** does not implement the File System Access API, so the folder picker is unavailable and files save to Downloads.

---

## 7. Transfer Flow (How It Works)

SparkX uses a **two-phase transfer flow** for the web UI:

```
Phase 1: Request                          Phase 2: Upload

Sender                Server              Receiver
  │                     │                    │
  │── POST metadata ───►│                    │
  │◄── transfer ID ─────│                    │
  │                     │── WS: request ────►│
  │                     │                    │
  │                     │◄── WS: accept ─────│
  │◄── WS: upload_ready │                    │
  │                     │                    │
  │── POST file data ──►│                    │
  │   (XHR + progress)  │── WS: progress ──► │
  │◄── WS: progress ────│                    │
  │                     │                    │
  │                     │── WS: complete ───►│
  │                     │   (auto-download)  │
  │◄── HTTP 200 ────────│                    │
  └─────────────────────┴────────────────────┘
```

1. **Sender** drops files. Only metadata (file names, sizes, types) is sent to the server.
2. **Server** creates a transfer record and notifies the receiver via WebSocket.
3. **Receiver** sees the modal, reviews file details, and clicks Accept or Reject.
4. On **Accept**, the server tells the sender to start uploading.
5. **Sender** uploads file data via XHR with `upload.onprogress` for local tracking.
6. **Server** reads the multipart stream, saves files to disk, and broadcasts progress to both sender and receiver via WebSocket.
7. On **completion**, the server notifies the receiver with download links. If auto-save is on, the browser downloads the file automatically.

---

### Web UI send flow

1. **Select files/text/apps** in the Send view (Files/Media/Paste/Text/Folder/Apps).
2. **Review staged items** (remove individual items or clear all).
3. Tap **Next** to open the **radar** view and choose a device.
4. The receiver sees an **incoming transfer** prompt; on accept, upload starts.
5. Both sides can open the **Transfer** view for live progress/speed; **Cancel** is available anytime and **Done** appears after completion.

---

## 8. Using the CLI

SparkX also supports command-line file transfer for scripting, automation, or headless servers.

### Send a file

```bash
./sparkx send report.pdf 192.168.1.42:53317
```

Output:

```
Sending report.pdf to 192.168.1.42:53317 ...
  100.0% (2458624 / 2458624 bytes)
File sent. Transfer ID: a1b2c3d4e5f6...
```

### Send multiple files

Run the command once per file:

```bash
./sparkx send file1.zip 192.168.1.42:53317
./sparkx send file2.zip 192.168.1.42:53317
```

### Send text/clipboard content

```bash
./sparkx send --text "Meeting at 3pm in room 204" 192.168.1.42:53317
```

### Start in receive mode

```bash
./sparkx receive --save-dir ./downloads
```

This starts the SparkX server (with web UI) and waits for incoming transfers.

### Check version

```bash
./sparkx --version
```

---

## 9. The Tunnel (Sharing with Any Device)

The **tunnel URL** lets any device participate without installing SparkX.

### How it works

```
┌──────────────┐      HTTPS       ┌──────────────┐      WebSocket      ┌──────────────┐
│   Device A   │ ───────────────► │   SparkX     │ ◄─────────────────► │   Device B   │
│  (browser)   │                  │   Server     │                      │  (browser)   │
│              │ ◄─────────────── │  (relay)     │ ──────────────────► │              │
│  sends file  │    download      │              │    notification      │ receives file│
└──────────────┘                  └──────────────┘                      └──────────────┘
```

1. **Machine A** runs `sparkx` and gets a tunnel URL like `https://192.168.1.42:53317`.
2. **Machine B** (phone, tablet, any device) opens that URL in a browser.
3. Machine B sees Machine A and any other connected devices in the Send radar/device list.
4. Both can send and receive files through the SparkX server acting as a relay.
5. No installation needed on Machine B — just a browser.

### Sharing the tunnel URL

- Read it from the terminal output.
- Click the **copy button** (clipboard icon) in the web UI header to copy it.
- Share it via messaging, QR code, or just read it aloud.

### Security note

The tunnel uses HTTPS with a self-signed certificate. Browsers will show a warning on first visit. This is safe for trusted local networks.

---

## 11. How Discovery Works

SparkX automatically finds other SparkX instances on your local network using two methods:

### mDNS (primary)

SparkX registers itself as a `_sparkx._tcp` service on the LAN using multicast DNS (Bonjour/Avahi). Other SparkX instances browse for this service and appear automatically in the peer list.

### UDP broadcast (fallback)

If mDNS is blocked (some corporate networks, certain routers), SparkX falls back to UDP broadcast on port `53318`. It periodically sends a small JSON packet with the device name and port.

### Browser peers

Browser clients connected via the tunnel URL are automatically discovered and appear in the **Tunnel** view. These are tracked via WebSocket connections.

### Manual peer entry

If neither method works (e.g., across VLANs), you can add a peer manually:

```bash
curl -sk -X POST https://localhost:53317/peers \
  -H "Content-Type: application/json" \
  -d '{"ip":"192.168.1.50","port":53317}'
```

---

## 12. Configuration Options

### CLI Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--port` | `53317` | Server port |
| `--device-name` | hostname or random | Name shown to other devices |
| `--chunk-size` | `2097152` (2 MB) | Chunk size for large file transfers |
| `--debug` | `false` | Enable verbose debug logging |
| `--log-format` | `text` | Log format: `text` or `json` |
| `--no-tls` | `false` | Use HTTP instead of HTTPS (e.g. trusted LAN) |
| `--receive-dir` | `~/.sparkx/web-transfers` | Directory where the server saves received files (web uploads) |

### Environment Variables

You can also configure SparkX via environment variables. These are overridden by CLI flags.

| Variable | Maps to |
|----------|---------|
| `SPARKX_PORT` | `--port` |
| `SPARKX_DEVICE_NAME` | `--device-name` |
| `SPARKX_CHUNK_SIZE` | `--chunk-size` |
| `SPARKX_DEBUG` | `--debug` |
| `SPARKX_LOG_FORMAT` | `--log-format` |
| `SPARKX_RECEIVE_DIR` | `--receive-dir` |

### Examples

```bash
# Run on a custom port with a friendly name
./sparkx --port 9000 --device-name "Living Room PC"

# Run with JSON logging for log aggregation
./sparkx --log-format json

# Run via environment variables
SPARKX_PORT=9000 SPARKX_DEVICE_NAME="Server" ./sparkx

# Debug mode for troubleshooting
./sparkx --debug
```

### Data directories

SparkX stores data in `~/.sparkx/`:

```
~/.sparkx/
├── cert.pem           # TLS certificate
├── key.pem            # TLS private key
├── trusted.json       # Trusted peer fingerprints
├── transfers/         # Temporary transfer storage (CLI)
├── web-transfers/     # Default receive dir for web uploads (override with --receive-dir)
└── meta/              # Transfer resume metadata
```

The **server receive path** (where web uploads are saved) defaults to `~/.sparkx/web-transfers` and can be changed with `--receive-dir` or `SPARKX_RECEIVE_DIR`.

---

## 12. Troubleshooting

### "Connection refused" when connecting

- Make sure SparkX is running on the target machine.
- Check that the port is correct (default: `53317`).
- Ensure both devices are on the same network.
- Check firewall rules: allow TCP traffic on the SparkX port.

### Browser shows "Your connection is not private"

This is expected. SparkX uses a self-signed TLS certificate for encryption. Click **"Advanced"** > **"Proceed to site"** in Chrome, or **"Accept the Risk and Continue"** in Firefox. This only needs to be done once per browser.

### No peers discovered

- Both devices must be on the same LAN/subnet.
- Some networks block mDNS (multicast). SparkX also tries UDP broadcast as a fallback.
- If neither works, add the peer manually:
  ```bash
  curl -sk -X POST https://localhost:53317/peers \
    -d '{"ip":"192.168.1.50","port":53317}'
  ```

### Transfer stuck at "pending"

The receiver needs to accept the transfer. Check the receiver's browser for the accept/reject modal.

### Upload completes with 0 bytes

If files aren't transferring, make sure you're using the latest build (`make build`). An earlier version had a bug where `FileList` references became stale after the file input was cleared. This was fixed by copying files into a stable Array before the async upload flow.

### Web UI shows "Disconnected"

The WebSocket connection was lost. The UI will automatically reconnect. If it persists:
- Refresh the browser page.
- Ensure the SparkX server is still running.

### Files are not auto-saving

- Check that "Auto-save on receive" is toggled on in Settings → Receive.
- Some browsers block auto-downloads. Check your browser's download settings.
- If using the File System Access API (custom folder), the browser may re-prompt for permission after a page refresh.

### Files are not saving

- **CLI transfers:** stored in `~/.sparkx/transfers/`.
- **Web transfers:** stored in the server receive path (default `~/.sparkx/web-transfers/`, or `--receive-dir` / GUI "Choose folder").
- Ensure the directory is writable and has enough space.

### Port already in use

```
config error: listen tcp :53317: bind: address already in use
```

Another process is using port 53317. Either stop it or run SparkX on a different port:

```bash
./sparkx --port 8443
```

### Debug mode

For detailed logs to diagnose issues:

```bash
./sparkx --debug
```

---

## Quick Reference

| Task | Command / Action |
|------|-----------------|
| Start server | `./sparkx` |
| Start with custom port | `./sparkx --port 9000` |
| Open web UI | Browser: `https://<tunnel-url>` |
| Send file (Web) | Select peer > drag & drop onto Send panel |
| Accept transfer (Web) | Click "Accept" in the popup modal |
| View received files (Web) | Check the Receive panel's "Received Files" section |
| Receive path (Web) | Sidebar > Receive path (this device) > Change (Chrome/Edge) |
| Server receive path | `--receive-dir /path` or Settings → Connection Info |
| Toggle auto-save (Web) | Sidebar > Receive path > Auto-save on receive |
| Send file (CLI) | `./sparkx send file.zip host:port` |
| Send text (CLI) | `./sparkx send --text "hello" host:port` |
| Receive mode (CLI) | `./sparkx receive --save-dir ./downloads` |
| GUI receive path | In GUI: Choose folder (native dialog) |
| Check version | `./sparkx --version` |
| Add peer manually | `POST /peers` with `{"ip":"...","port":...}` |
| Check health | `curl -sk https://localhost:53317/health` |
| Build CLI | `make build` |
| Run tests | `make test` |
| Cross-compile CLI | `make cross` |
