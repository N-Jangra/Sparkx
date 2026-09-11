package security

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// TrustStore manages peer fingerprint trust decisions.
type TrustStore struct {
	mu      sync.RWMutex
	path    string
	trusted map[string]string // peer_id -> fingerprint
}

func trustDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".sparkx"
	}
	return filepath.Join(home, ".sparkx")
}

// NewTrustStore loads or creates the trust store at ~/.sparkx/trusted.json.
func NewTrustStore() (*TrustStore, error) {
	dir := trustDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create trust dir: %w", err)
	}

	path := filepath.Join(dir, "trusted.json")
	ts := &TrustStore{
		path:    path,
		trusted: make(map[string]string),
	}

	data, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(data, &ts.trusted)
	}
	return ts, nil
}

// IsTrusted returns true if the peer's fingerprint matches the stored one.
func (ts *TrustStore) IsTrusted(peerID, fingerprint string) bool {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	stored, ok := ts.trusted[peerID]
	return ok && stored == fingerprint
}

// Trust adds or updates a peer's fingerprint.
func (ts *TrustStore) Trust(peerID, fingerprint string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.trusted[peerID] = fingerprint
	return ts.persist()
}

// Revoke removes a peer from the trust store.
func (ts *TrustStore) Revoke(peerID string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	delete(ts.trusted, peerID)
	return ts.persist()
}

// GetFingerprint returns the stored fingerprint for a peer.
func (ts *TrustStore) GetFingerprint(peerID string) (string, bool) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	fp, ok := ts.trusted[peerID]
	return fp, ok
}

// ListTrusted returns all trusted peers.
func (ts *TrustStore) ListTrusted() map[string]string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	result := make(map[string]string, len(ts.trusted))
	for k, v := range ts.trusted {
		result[k] = v
	}
	return result
}

func (ts *TrustStore) persist() error {
	data, err := json.MarshalIndent(ts.trusted, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ts.path, data, 0600)
}
