# Using SparkX

For the command line, see [CLI.md](CLI.md).

## Install

| Platform | Install |
|---|---|
| Debian, Ubuntu | `sudo apt install ./sparkx_0.4.0_amd64.deb` |
| Fedora and similar | `sudo dnf install ./sparkx-0.4.0-1.x86_64.rpm` |
| Windows | Unzip and run `sparkx.exe gui` |
| Android | Open the `.apk` and allow installing it |
| From source | `make build`, then `./bin/sparkx` |

Devices without SparkX only need a browser.

## Start

Start SparkX from the app menu, the Android launcher, or with `sparkx` / `sparkx gui`. Put the devices on the same Wi-Fi, cable network or phone hotspot. They appear in each other's list within about 10 seconds.

## Send

1. Open **Send**.
2. Choose files, media, a folder, text, clipboard contents or apps.
3. Check the list, then tap **Next**.
4. Tap a device on the radar or in the list below it.
5. The other side accepts. The transfer screen shows overall and per-file progress.

## Check who you are talking to

Every SparkX device has a **device code** (Settings → This device). The first time you send to a device, or receive from it, compare the code shown with the one on that device. If it matches, trust it. SparkX then refuses any other key for it, and warns when a trusted name turns up with a different code. Trusted devices are listed, and can be removed, under Settings → This device.

Browsers without SparkX have no code and cannot be verified.

## If a device does not appear

Type its address in **Add by address** on the send screen, for example `192.168.1.9`. SparkX remembers it. You can also scan the QR code on the Tunnel tab to open SparkX in another device's browser.

## Receive

An incoming request shows the sender, names and sizes. Accept or reject it. Received text can be copied.

Files are saved on the device that runs SparkX:

| Where | Default | Change |
|---|---|---|
| Computer | `Downloads/SparkX` | Settings → Receive, or `--receive-dir` |
| Android | `Downloads/SparkX` | Settings → Receive |
| Browser without SparkX | The browser's downloads | The browser's settings |

Existing files are not overwritten; a number is added to the name.

## Browser guests

A device without SparkX opens the **Tunnel** address, for example `https://192.168.1.42:53317`, and accepts the certificate warning. It can then send and receive like any other device. Files meant for a browser are first stored on the SparkX host, in `~/.sparkx/web-transfers`, and downloaded from there. They are not deleted automatically.

The **Tunnel** tab on the host lists connected browsers, and can end or block them.

## Settings

Settings are a list; each entry opens its own page: receiving (save folder, media folder), transfer approval (auto-accept, PIN), appearance, language, firewall help, network (protocol, compression, port, discovery timeout) and device information. Some entries appear only on the device that runs SparkX.

Auto-accept saves files from trusted devices without asking. The PIN is asked on your own device before you can press Accept; the sender does not need it.

## Android

SparkX stays running in the background with a notification, so transfers continue while you use other apps. Tap **Stop** in the notification to quit. A request that arrives while you are elsewhere raises a notification; open it to answer. If you swipe SparkX away from recent apps, open it again before receiving.

## Troubleshooting

**Devices do not appear**

- Check they are on the same network or hotspot, and turn off VPNs.
- Allow TCP 53317 and UDP 53318 through the firewall.
- Guest and public Wi-Fi often block devices from each other. Use a hotspot.
- A phone on a hotspot without internet may use mobile data instead. Turn mobile data off on that phone.

**The browser says the connection is not private.** Expected: SparkX makes its own certificate.

**Port already in use.** SparkX is probably running already. `sparkx gui` then opens a window onto it. Otherwise use `--port`.

**More detail:** run `sparkx --debug`.
