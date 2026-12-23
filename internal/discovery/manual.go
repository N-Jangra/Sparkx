package discovery

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/estra/sparkx/internal/identity"
)

// Manual keeps devices added by address in the peer list, for networks where
// discovery does not get through.
type Manual struct {
	mu      sync.Mutex
	path    string
	localID string
	add     func(Peer)
	addrs   []string
}

// NewManual restores the addresses saved in path.
func NewManual(path, localID string, add func(Peer)) *Manual {
	m := &Manual{path: path, localID: localID, add: add}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &m.addrs)
	}
	return m
}

// Run re-checks the saved addresses until ctx ends.
func (m *Manual) Run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		m.mu.Lock()
		addrs := slices.Clone(m.addrs)
		m.mu.Unlock()
		for _, addr := range addrs {
			go func() {
				if peer, err := m.probe(addr); err == nil {
					m.add(peer)
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Add looks for SparkX at address ("host" or "host:port") and remembers it.
func (m *Manual) Add(address string) (Peer, error) {
	address, err := normalizeAddress(address)
	if err != nil {
		return Peer{}, err
	}
	peer, err := m.probe(address)
	if err != nil {
		return Peer{}, err
	}
	m.add(peer)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.addrs, address) {
		m.addrs = append(m.addrs, address)
	}
	return peer, m.save()
}

// Remove forgets an added address.
func (m *Manual) Remove(address string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.addrs = slices.DeleteFunc(m.addrs, func(a string) bool { return a == address })
	return m.save()
}

// List returns the added addresses.
func (m *Manual) List() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string{}, m.addrs...) // never null in JSON
}

func (m *Manual) save() error {
	data, _ := json.Marshal(m.addrs)
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(m.path, data, 0o600)
}

func normalizeAddress(address string) (string, error) {
	address = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(address), "https://"), "/")
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		host, port = strings.Trim(address, "[]"), "53317"
	}
	n, err := strconv.Atoi(port)
	if host == "" || strings.ContainsAny(host, "/?#@ ") || err != nil || n < 1 || n > 65535 {
		return "", errors.New("enter an address such as 192.168.1.9 or 192.168.1.9:53317")
	}
	return net.JoinHostPort(host, port), nil
}

var probeClient = &http.Client{
	Timeout:   4 * time.Second,
	Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true},
}

// probe asks the device who it is. Its key is taken from the connection, not
// from what it says.
func (m *Manual) probe(address string) (Peer, error) {
	resp, err := probeClient.Get("https://" + address + "/info")
	if err != nil {
		return Peer{}, fmt.Errorf("no SparkX answered at %s", address)
	}
	defer resp.Body.Close()
	var info struct {
		ID   string `json:"id"`
		Name string `json:"device_name"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&info) != nil ||
		info.ID == "" || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return Peer{}, fmt.Errorf("no compatible SparkX at %s", address)
	}
	if info.ID == m.localID {
		return Peer{}, errors.New("that is this device")
	}
	host, portText, _ := net.SplitHostPort(address)
	port, _ := strconv.Atoi(portText)
	return Peer{
		ID: info.ID, Name: info.Name, IP: host, Port: port, Protocol: "https",
		URL: "https://" + address, Fingerprint: identity.Fingerprint(resp.TLS.PeerCertificates[0].Raw),
		Address: address,
	}, nil
}
