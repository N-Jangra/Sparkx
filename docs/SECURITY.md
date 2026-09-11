# SparkX Security Model

## Overview

SparkX transfers files directly between devices on a local network. All communication happens over TLS-encrypted connections with self-signed certificates.

## Threat Model

### What SparkX protects against

- **Passive eavesdropping**: All data in transit is encrypted with TLS 1.2+.
- **Accidental connections**: Peer fingerprints must be verified and trusted before transfers.
- **Replay attacks**: TLS session management prevents replay of captured packets.
- **Data tampering**: TLS provides integrity verification for all transferred data.

### What SparkX does NOT protect against

- **Compromised endpoint**: If either device is compromised, the attacker has access to decrypted data.
- **Local network attacks before trust**: The initial `/info` fetch (to get the fingerprint) is itself over TLS but with an unverified certificate. A sophisticated attacker could MITM this initial exchange. Verify fingerprints out-of-band (e.g., read them aloud) for maximum security.
- **Denial of service**: An attacker on the same network can flood discovery or connection ports.
- **Metadata leaks**: mDNS/UDP announcements reveal device names and ports on the LAN.

## Trust Model

1. **First run**: SparkX generates a self-signed ECDSA TLS certificate stored at `~/.sparkx/cert.pem` and `~/.sparkx/key.pem`.
2. **Fingerprint display**: The SHA-256 fingerprint of the certificate is displayed at startup and available via `GET /info`.
3. **Trust on first use (TOFU)**: When connecting to a new peer, the user is prompted to verify and accept the peer's fingerprint.
4. **Persistent trust**: Accepted fingerprints are stored in `~/.sparkx/trusted.json`.
5. **Fingerprint mismatch**: If a known peer's fingerprint changes, the connection is rejected with a warning (possible MITM).

## Optional E2E Encryption

SparkX supports optional AES-256-GCM encryption for file payloads:

- An ephemeral 256-bit key is generated per transfer.
- Files are encrypted in chunks before transmission.
- The encryption key must be shared out-of-band (e.g., displayed on sender, entered on receiver).
- This provides defense-in-depth even if TLS is somehow compromised.

## File Permissions

- `~/.sparkx/key.pem`: `0600` (owner read/write only)
- `~/.sparkx/cert.pem`: `0600`
- `~/.sparkx/trusted.json`: `0600`

## Recommendations

- Always verify peer fingerprints out-of-band on untrusted networks.
- Keep SparkX updated to get security fixes.
- Do not expose SparkX ports to the internet (it is designed for LAN use only).
- Use the optional E2E encryption for sensitive files.
