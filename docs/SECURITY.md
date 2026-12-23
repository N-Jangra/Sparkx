# SparkX security

SparkX is for networks you trust. Do not expose its ports to the internet.

## What is protected

- **Encryption:** traffic between devices uses TLS 1.3. `--no-tls` turns this off.
- **Consent:** the receiver accepts each transfer, unless it comes from a trusted device with auto-accept on, or `sparkx receive` is running.
- **Identity:** a device proves it holds its key in each TLS handshake. Once you have compared its code and trusted it, the sender requires that key on every request, and the receiver ties each transfer to the sender's key. The code is 64 bits of the certificate's SHA-256.
- **Other websites:** requests from other origins, and local requests under an unexpected host name (DNS rebinding), are refused.
- **Host administration:** settings, app downloads, guest management and the older file API only work from the host itself.
- **Files:** names and sizes are validated, and existing files are not overwritten.

## What is not protected

- **A device you have not checked.** Certificates are self-signed, so on first contact anyone can claim any name. Compare the device code before trusting. Sending to an unchecked device encrypts the data but does not prove who receives it.
- **Browser guests** cannot be verified: the browser only shows a certificate warning.
- **`--no-tls`** removes identity checks along with encryption.
- **Anyone on the network** can see device names, open the web page and send transfer requests.
- **`sparkx receive`** lets anyone on the network write files to the save folder.
- **The PIN** only guards the Accept button on your own device.
- **Other users on the same computer** can reach SparkX over the loopback address and are treated as the host.
- **Staged files** for browser guests stay in `~/.sparkx/web-transfers` until you delete them.
- **Compromised devices** and denial of service are out of scope.

There is no encryption beyond TLS.

## Stored files

Trusted devices are kept in `known-devices.json`. The certificate and key are in `~/.sparkx/` (the app's private storage on Android). Keep `key.pem` private.
