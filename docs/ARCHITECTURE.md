# SparkX architecture

One Go server with an embedded web page. The command line, the desktop window, the browser and the Android app are all front ends to it.

## Layout

| Path | Contents |
|---|---|
| `cmd/sparkx` | Commands: server, `gui`, `tui`, `send`, `receive`. `gui.py` is the Linux window; `gui_windows.go` opens Edge or Chrome. |
| `mobile` | Binding used by the Android app (`gomobile`) |
| `android` | Kotlin app: a WebView, file saving, folder and clipboard bridges |
| `internal/server` | HTTP/TLS server, request guard, certificates |
| `internal/web` | Web page (`static/`), WebSocket hub, transfer handling, saving |
| `internal/discovery` | UDP and mDNS discovery, device ID, peer list |
| `internal/netaddr` | Local addresses, including hotspot and cable links |
| `internal/config`, `internal/logging` | Flags, environment, logging |
| `internal/identity` | Device keys, codes, key pinning and the trusted list |

## Startup

Load configuration, create the server and hub, register the routes, start the TLS listener, then start discovery. On Android, and on Windows, the same port also accepts plain HTTP from the device itself, so the app's own window needs no certificate exception; plain requests from the network are redirected to TLS.

## Discovery

- **UDP, port 53318:** every 5 seconds each device sends `{id, name, port, protocol}` to the broadcast address of every local interface, leaving out mobile data. A device that receives one replies directly to the sender.
- **mDNS:** `_sparkx._tcp`, where the platform allows it.
- **ID:** random, stored per install.
- Peers not heard from for 30 seconds are dropped.

Android does not let apps list interfaces through Go, so `netaddr` calls `getifaddrs` there.

## Transfers

Between two SparkX devices the sender's server relays to the receiver's server:

```
sender's page          sender's server                 receiver's server        receiver's page
    | request-transfer ->  | POST /api/relay/request ->        | -- transfer_request ->  |
    |                      |                                   | <------- accept ------- |
    |                      | GET  /api/relay/status  ->        |
    | <- upload_ready      |
    | POST /api/upload  -> | POST /api/relay/upload  ->        | saves to disk
    | <- progress          | <- POST /api/relay/progress       |
```

`sparkx send` speaks the relay part directly. Each transfer has a random token.

- **Destination:** files for the receiving device are written to a `.part` file in the target folder and renamed when complete.
- **Browser guests:** files are staged on the host and downloaded from `/api/download/`.
- **Small files** (up to 1 MiB) are saved by 8 workers while later ones are still arriving.
- **Compression:** optional gzip when most bytes are text-like.
- **Progress** comes from the receiving side.

## Identity

Discovery messages carry the certificate fingerprint. SparkX-to-SparkX connections offer the ALPN name `sparkx-peer`; the server then asks for a client certificate, so browsers are never prompted. The sender pins the receiver's fingerprint and the receiver ties each transfer to the sender's. `POST /api/devices` (host only) records trust or adds a device by address, which is then probed every 10 seconds.

## Web page

Plain HTML, CSS and JavaScript in `internal/web/static`, embedded in the binary. It talks to the server over `/ws` (peers, requests, progress, address changes) and `/api/*`.

## Routes

| Path | Who may call it |
|---|---|
| `/ws`, `/api/request-transfer/`, `/api/upload/`, `/api/download/`, `/api/peers`, `/api/server-info` | The web page |
| `/api/relay/*` | Other SparkX devices |
| `/api/devices`, `/api/save-dir`, `/api/server-settings`, `/api/tls-toggle`, `/api/apps*`, `/api/tunnel/*` | Host only |
| `/api/qr.png` | Anyone |
| `/health`, `/info`, `GET /peers` | Anyone |

## Data

`~/.sparkx/`: `cert.pem`, `key.pem`, `device-id`, `known-devices.json`, `added-devices.json`, `folders.json`, `web-transfers/`, and on Windows `window/` (the window's browser profile).
