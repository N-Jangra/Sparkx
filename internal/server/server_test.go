package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/estra/sparkx/internal/config"
	"github.com/estra/sparkx/internal/discovery"
)

// ─── Mock peer store ────────────────────────────────────────────────────────

type mockPeerStore struct {
	peers map[string]discovery.Peer
}

func newMockPeerStore() *mockPeerStore {
	return &mockPeerStore{peers: make(map[string]discovery.Peer)}
}

func (m *mockPeerStore) List() []discovery.Peer {
	out := make([]discovery.Peer, 0, len(m.peers))
	for _, p := range m.peers {
		out = append(out, p)
	}
	return out
}

// ─── Helpers ────────────────────────────────────────────────────────────────

func newTestServer() *Server {
	cfg := config.Config{
		Port:       0,
		DeviceName: "TestServer",
		Debug:      false,
		LogFormat:  "text",
		NoTLS:      true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, logger, newMockPeerStore())
}

func doRequest(mux *http.ServeMux, method, path string, body io.Reader) *httptest.ResponseRecorder {
	req := hostRequest(method, path, body)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	return rr
}

func decodeJSON(t *testing.T, body io.Reader) map[string]interface{} {
	t.Helper()
	var result map[string]interface{}
	if err := json.NewDecoder(body).Decode(&result); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	return result
}

// ─── Server construction ────────────────────────────────────────────────────

func TestNewServer(t *testing.T) {
	s := newTestServer()
	if s == nil {
		t.Fatal("New() returned nil")
	}
	if s.Mux() == nil {
		t.Error("Mux() should not be nil")
	}
	if s.Config().DeviceName != "TestServer" {
		t.Errorf("Config().DeviceName = %q, want TestServer", s.Config().DeviceName)
	}
	if s.Peers() == nil {
		t.Error("Peers() should not be nil")
	}
	if s.Fingerprint() != "" {
		t.Errorf("Fingerprint should be empty before TLS init, got %q", s.Fingerprint())
	}
}

func TestServerAddr(t *testing.T) {
	cfg := config.Config{
		Port:       9999,
		DeviceName: "Test",
		LogFormat:  "text",
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(cfg, logger, newMockPeerStore())
	if s.http.Addr != ":9999" {
		t.Errorf("Addr = %q, want :9999", s.http.Addr)
	}
}

func TestServerHTTPTimeouts(t *testing.T) {
	s := newTestServer()
	if s.http.ReadHeaderTimeout != 10*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 10s", s.http.ReadHeaderTimeout)
	}
	if s.http.IdleTimeout != 120*time.Second {
		t.Errorf("IdleTimeout = %v, want 120s", s.http.IdleTimeout)
	}
	if s.http.MaxHeaderBytes != 1<<20 {
		t.Errorf("MaxHeaderBytes = %d, want %d", s.http.MaxHeaderBytes, 1<<20)
	}
}

// ─── Graceful shutdown ──────────────────────────────────────────────────────

func TestServerStop(t *testing.T) {
	s := newTestServer()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Stop(ctx); err != nil {
		t.Errorf("Stop() error: %v", err)
	}
}

// ─── GET /health ────────────────────────────────────────────────────────────

func TestHealthEndpoint(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodGet, "/health", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	result := decodeJSON(t, rr.Body)
	if result["status"] != "ok" {
		t.Errorf("status = %v, want ok", result["status"])
	}
}

// ─── GET /info ──────────────────────────────────────────────────────────────

func TestInfoEndpoint(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodGet, "/info", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	result := decodeJSON(t, rr.Body)
	if result["device_name"] != "TestServer" {
		t.Errorf("device_name = %v, want TestServer", result["device_name"])
	}
	if result["version"] != Version {
		t.Errorf("version = %v, want %s", result["version"], Version)
	}
}

// ─── GET /peers ─────────────────────────────────────────────────────────────

func TestListPeersEmpty(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodGet, "/peers", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	var peers []discovery.Peer
	if err := json.NewDecoder(rr.Body).Decode(&peers); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(peers) != 0 {
		t.Errorf("peers count = %d, want 0", len(peers))
	}
}

// ─── POST /peers ────────────────────────────────────────────────────────────

func TestCertFingerprintEmpty(t *testing.T) {
	fp := CertFingerprint(tls_cert_empty())
	if fp != "" {
		t.Errorf("expected empty fingerprint for empty cert, got %q", fp)
	}
}

func TestCertFingerprintFormat(t *testing.T) {
	cert, err := generateTestCert(t)
	if err != nil {
		t.Fatalf("generate cert: %v", err)
	}
	fp := CertFingerprint(cert)
	if fp == "" {
		t.Fatal("fingerprint should not be empty")
	}
	parts := strings.Split(fp, ":")
	if len(parts) != 32 {
		t.Errorf("fingerprint should have 32 hex pairs, got %d", len(parts))
	}
	for _, p := range parts {
		if len(p) != 2 {
			t.Errorf("each fingerprint part should be 2 chars, got %q", p)
		}
	}
}

func TestCertFingerprintDeterministic(t *testing.T) {
	cert, err := generateTestCert(t)
	if err != nil {
		t.Skip("cert generation failed")
	}
	fp1 := CertFingerprint(cert)
	fp2 := CertFingerprint(cert)
	if fp1 != fp2 {
		t.Error("fingerprint should be deterministic for the same cert")
	}
}

// ─── generateID ─────────────────────────────────────────────────────────────

func tls_cert_empty() tls.Certificate {
	return tls.Certificate{}
}

func generateTestCert(t *testing.T) (tls.Certificate, error) {
	t.Helper()
	dir := t.TempDir()
	return generateAndPersist(dir+"/cert.pem", dir+"/key.pem")
}
