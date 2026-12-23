<p align="center"><img src="examples/icon.svg" alt="SparkX icon" width="96" height="96"></p>

# SparkX

**File and text transfer over your local network.**

SparkX moves files directly between devices on the same network or phone hotspot. No cloud, no internet, no accounts.

## Screenshots

| Receive | Send | Pick a device |
|---|---|---|
| <a href="examples/receive.png"><img src="examples/receive.png" alt="Receive screen" width="240"></a> | <a href="examples/send.png"><img src="examples/send.png" alt="Choosing what to send" width="240"></a> | <a href="examples/devices.png"><img src="examples/devices.png" alt="Device radar with device codes" width="240"></a> |

| Incoming request | Open by QR code | Settings |
|---|---|---|
| <a href="examples/incoming.png"><img src="examples/incoming.png" alt="Incoming request showing the sender's code" width="240"></a> | <a href="examples/qr.png"><img src="examples/qr.png" alt="Address and QR code" width="240"></a> | <a href="examples/settings.png"><img src="examples/settings.png" alt="Settings list" width="240"></a> |

On a computer:

<img src="examples/desktop.png" alt="Desktop layout" width="760">

## What runs where

| Platform | What you get |
|---|---|
| Linux | Command line, browser page, desktop window, `.deb` and `.rpm` |
| Windows | Command line, browser page, window in Edge or Chrome (not yet tested on Windows) |
| macOS | Command line and browser page (builds, not tested) |
| Android | App |
| Anything with a browser | Open the address SparkX shows; nothing to install |

## Features

- Devices find each other automatically, including over a phone hotspot.
- The receiver accepts or rejects before anything is sent.
- Files, folders and text.
- Progress shows what the receiver has actually stored.
- TLS 1.3 between devices, with a device code to verify who you are talking to.
- Add a device by address, or scan a QR code.
- Terminal interface (`sparkx tui`).
- Optional compression.

## Quick start

Needs Go 1.24 or later; the right toolchain version is downloaded automatically.

```bash
make build
./bin/sparkx
```

SparkX prints two addresses:

```
  Server:    https://localhost:53317       (this computer)
  Tunnel:    https://192.168.1.42:53317    (other devices)
```

The browser warns about the certificate because SparkX creates its own. Accept it to continue.

```bash
sparkx gui                                   # desktop window
sparkx send photo.jpg 192.168.1.9            # send a file
sparkx send --text "hello" 192.168.1.9       # send text
sparkx receive --save-dir ~/Incoming         # accept everything, no prompt
```

All commands and options: [docs/CLI.md](docs/CLI.md).

## Build and package

| Command | Result |
|---|---|
| `make build` | `bin/sparkx` |
| `make cross` | binaries for Linux, macOS and Windows in `bin/` |
| `make package-deb`, `package-rpm` | Linux packages in `dist/` |
| `make package-linux`, `package-macos` | `.tar.gz` in `dist/` |
| `make package-windows` | `.zip` with `sparkx.exe` in `dist/` |
| `make package-homebrew` | Homebrew formula in `dist/`; works once that version's macOS archives are on a GitHub release |
| `make package-android` | `.apk` in `dist/` (debug-signed) |
| `make package` | `.deb` and `.rpm` |
| `make package-all` | all of the above |
| `make test` | tests |
| `make clean` | remove build output |

`ARCH=arm64` builds a deb, rpm, tar.gz or zip for ARM. `make help` lists everything.

Packaging needs [nfpm](https://nfpm.goreleaser.com/) (deb, rpm), `zip` (Windows) and, for Android, the SDK set up as in [android/README.md](android/README.md).

## Documentation

- [docs/USAGE.md](docs/USAGE.md): using SparkX
- [docs/CLI.md](docs/CLI.md): command line
- [docs/SECURITY.md](docs/SECURITY.md): what is and is not protected
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md): how it works
- [docs/planning/](docs/planning/), [docs/design/](docs/design/), [docs/research/](docs/research/): planning and background notes
- [CHANGELOG.md](CHANGELOG.md)

## License

MIT, see [LICENSE](LICENSE).
