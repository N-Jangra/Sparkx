package security

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/estra/sparkx/internal/transfer"
)

// VerifyPeer checks if a peer is trusted, or prompts the user to trust it.
// In non-interactive mode (e.g. no TTY), it returns an error.
func VerifyPeer(ts *TrustStore, host string, port int, interactive bool) error {
	client := transfer.NewClient()
	info, err := client.GetInfo(host, port)
	if err != nil {
		return fmt.Errorf("cannot fetch peer info: %w", err)
	}

	peerID := fmt.Sprintf("%s:%d", host, port)

	if ts.IsTrusted(peerID, info.Fingerprint) {
		return nil
	}

	storedFP, hasStored := ts.GetFingerprint(peerID)
	if hasStored && storedFP != info.Fingerprint {
		return fmt.Errorf("FINGERPRINT MISMATCH for %s\n  stored:   %s\n  received: %s\nThis could indicate a man-in-the-middle attack", peerID, storedFP, info.Fingerprint)
	}

	if !interactive {
		return fmt.Errorf("peer %s (fingerprint: %s) is not trusted; run in interactive mode to accept", peerID, info.Fingerprint)
	}

	fmt.Printf("\nPeer: %s (%s)\n", info.DeviceName, peerID)
	fmt.Printf("Fingerprint: %s\n", info.Fingerprint)
	fmt.Print("Trust this peer? (y/n): ")

	reader := bufio.NewReader(os.Stdin)
	answer, _ := reader.ReadString('\n')
	answer = strings.TrimSpace(strings.ToLower(answer))

	if answer != "y" && answer != "yes" {
		return fmt.Errorf("peer %s rejected by user", peerID)
	}

	if err := ts.Trust(peerID, info.Fingerprint); err != nil {
		return fmt.Errorf("save trust: %w", err)
	}

	fmt.Printf("Peer %s trusted and saved.\n", peerID)
	return nil
}
