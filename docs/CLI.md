# SparkX command line

SparkX shares files between devices on the same local network, including a
phone's hotspot. Nothing goes over the internet.

## Commands

| Command | What it does |
|---|---|
| `sparkx` | Runs SparkX with its web page. You accept each incoming transfer. |
| `sparkx gui` | Same, in its own desktop window. |
| `sparkx receive` | Accepts and saves everything sent to this computer, without asking. |
| `sparkx send` | Sends a file, a folder or a text message to another device. |
| `sparkx tui` | SparkX in the terminal: list devices, send and receive. |
| `sparkx version` | Shows the version (`sparkx --version` also works). |

## Run SparkX: `sparkx`

```bash
sparkx
sparkx --device-name "Office PC"
sparkx --port 8080
sparkx --receive-dir ~/Incoming
```

The start-up text shows two addresses:

- `https://localhost:53317` opens SparkX on this computer.
- The **Tunnel** address, for example `https://192.168.1.5:53317`, is what
  other devices type into a browser. They do not need SparkX installed.

The browser warns about the certificate because SparkX creates its own. Accept
the warning to continue.

Received files go to `Downloads/SparkX`. Press `Ctrl+C` to stop.

## Desktop window: `sparkx gui`

```bash
sparkx gui
sparkx gui --device-name "Laptop"
```

If SparkX is already running on the same port, this only opens a window onto it.

**Linux** needs a desktop session and these packages:

```bash
sudo apt install python3-gi gir1.2-gtk-3.0 gir1.2-webkit2-4.1
```

**Windows** uses Microsoft Edge (or Chrome) in a window without tabs or an
address bar. Run it from PowerShell or a shortcut:

```powershell
.\sparkx.exe gui
```

On first run, allow SparkX when Windows Firewall asks. A hotspot is often treated
as a public network, so tick both private and public.

## Receive without prompts: `sparkx receive`

For servers and computers without a screen.

```bash
sparkx receive
sparkx receive --save-dir /srv/uploads
sparkx receive --save-dir ~/Incoming --device-name "Backup box" --port 8080
```

> **Warning:** anyone on the same network can write files to this computer while
> this runs. Use it only on a network you trust.

## Terminal: `sparkx tui`

For a machine without a desktop, when you want to approve each transfer.

```
list                     show devices
send <number> <path>     send a file or folder
text <number> <message>  send a message
add <address>            add a device by IP address
trust <number>           trust a device after checking its code
code                     show this device's code
quit
```

When something arrives, answer `y` (accept), `t` (accept and trust) or `n`.

## Send: `sparkx send`

```
sparkx send [--compress] [--code CODE] <file|folder> <host[:port]>
sparkx send [--code CODE] --text "message" <host[:port]>
```

`<host>` is the other device's IP address or host name. The port is 53317 unless
you give another.

```bash
# One file
sparkx send photo.jpg 192.168.1.9

# A whole folder, keeping its structure
sparkx send ~/Pictures/Trip 192.168.1.9

# A device that uses another port
sparkx send backup.zip 192.168.1.3:8080

# Compress while sending (helps with text, logs and source code)
sparkx send --compress ~/project/logs 192.168.1.3

# A text message
sparkx send --text "meet at 5" 192.168.1.9
```

- `--code CODE` sends only if the receiver has that device code (shown at start-up
  and under Settings, This device). Without it the code is printed, not checked.
- `--compress` and `--code` come directly after `send`.
  Photos, videos and zip files are
  already compressed and gain nothing from it.
- One file or folder per command. To send several files, put them in a folder.
- The other device must accept. `send` waits up to 5 minutes.
- The percentage counts bytes the receiver has stored.
- `Delivered.` means success. On failure the command prints the reason and exits
  with status 1, so it works in scripts:

```bash
sparkx send report.pdf 192.168.1.3 && echo "sent" || echo "not sent"
```

## Options

These work with `sparkx`, `sparkx gui` and `sparkx receive`. `sparkx receive`
also accepts `--save-dir`, the same as `--receive-dir`.

| Option | Default | Meaning |
|---|---|---|
| `--port N` | `53317` | TCP port to listen on. |
| `--device-name NAME` | computer's host name | Name other devices see. |
| `--receive-dir DIR` | `Downloads/SparkX` | Where received files are saved. |
| `--discovery-timeout SECONDS` | `30` | How long a silent device stays in the list. |
| `--no-tls` | off | Turn encryption off. Others on the network can then read your files. |
| `--debug` | off | Print extra detail. |
| `--log-format text\|json` | `text` | Log format. |

`sparkx --help` lists them.

Each can also be set with an environment variable. An option on the command line
wins.

```bash
export SPARKX_PORT=8080
export SPARKX_DEVICE_NAME="Office PC"
export SPARKX_RECEIVE_DIR=/srv/uploads
sparkx
```

The others are `SPARKX_DISCOVERY_TIMEOUT`, `SPARKX_DEBUG`
and `SPARKX_LOG_FORMAT`.

## Using a phone's hotspot

Works for phone to computer and phone to phone.

1. Turn on the hotspot on one phone.
2. Connect the other device to that hotspot.
3. Start SparkX on both. They appear in each other's list within about 10 seconds.

No mobile data is used for the transfer: files travel directly over the hotspot.

To send by address from a computer, use the address SparkX shows on the phone
(Tunnel tab):

```bash
sparkx send video.mp4 192.168.43.1
```

Hotspot addresses differ between phones, so use the one shown.

## If devices do not find each other

- Check both are on the same network or hotspot.
- A VPN on either device can block local connections. Turn it off.
- On the computer, allow TCP 53317 and UDP 53318 through the firewall:
  ```bash
  sudo ufw allow 53317/tcp
  sudo ufw allow 53318/udp
  ```
- Guest and public Wi-Fi often stop devices from talking to each other. Use a
  hotspot instead.
- A phone joined to a hotspot that has no internet may send its traffic over its
  own mobile data instead. Turn mobile data off on that phone.
- You can always send by address, or open the Tunnel address in a browser.
