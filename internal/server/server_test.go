package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/estra/sparkx/internal/config"
	"github.com/estra/sparkx/internal/discovery"
	"github.com/estra/sparkx/internal/transfer"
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

func (m *mockPeerStore) Add(p discovery.Peer) { m.peers[p.ID] = p }

func (m *mockPeerStore) Get(id string) (discovery.Peer, bool) {
	p, ok := m.peers[id]
	return p, ok
}

// ─── Helpers ────────────────────────────────────────────────────────────────

func newTestServer() *Server {
	cfg := config.Config{
		Port:       0,
		DeviceName: "TestServer",
		ChunkSize:  1024,
		Debug:      false,
		LogFormat:  "text",
		NoTLS:      true,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, logger, newMockPeerStore())
}

func doRequest(mux *http.ServeMux, method, path string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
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
		ChunkSize:  1024,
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

func TestAddPeer(t *testing.T) {
	s := newTestServer()
	body := `{"ip":"192.168.1.10","port":53317}`
	rr := doRequest(s.mux, http.MethodPost, "/peers", strings.NewReader(body))
	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201. body: %s", rr.Code, rr.Body.String())
	}
	result := decodeJSON(t, rr.Body)
	if result["ip"] != "192.168.1.10" {
		t.Errorf("ip = %v, want 192.168.1.10", result["ip"])
	}

	rr2 := doRequest(s.mux, http.MethodGet, "/peers", nil)
	var peers []discovery.Peer
	_ = json.NewDecoder(rr2.Body).Decode(&peers)
	if len(peers) != 1 {
		t.Errorf("peers count = %d, want 1", len(peers))
	}
}

func TestAddPeerValidation(t *testing.T) {
	s := newTestServer()
	tests := []struct {
		name string
		body string
		want int
	}{
		{"missing ip", `{"port":53317}`, http.StatusBadRequest},
		{"missing port", `{"ip":"10.0.0.1"}`, http.StatusBadRequest},
		{"empty body", `{}`, http.StatusBadRequest},
		{"invalid json", `{bad`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := doRequest(s.mux, http.MethodPost, "/peers", strings.NewReader(tt.body))
			if rr.Code != tt.want {
				t.Errorf("status = %d, want %d", rr.Code, tt.want)
			}
		})
	}
}

// ─── POST /text ─────────────────────────────────────────────────────────────

func TestSendText(t *testing.T) {
	s := newTestServer()
	body := `{"text":"Hello SparkX!"}`
	rr := doRequest(s.mux, http.MethodPost, "/text", strings.NewReader(body))
	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201. body: %s", rr.Code, rr.Body.String())
	}
	var resp transfer.TransferResponse
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if resp.ID == "" {
		t.Error("expected non-empty transfer ID")
	}
	if resp.Status != transfer.StatusPending {
		t.Errorf("status = %q, want pending", resp.Status)
	}
}

func TestSendTextEmpty(t *testing.T) {
	s := newTestServer()
	tests := []struct {
		name string
		body string
	}{
		{"empty text", `{"text":""}`},
		{"no text field", `{}`},
		{"invalid json", `{bad`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := doRequest(s.mux, http.MethodPost, "/text", strings.NewReader(tt.body))
			if rr.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rr.Code)
			}
		})
	}
}

// ─── POST /send (file upload) ───────────────────────────────────────────────

func TestSendFile(t *testing.T) {
	s := newTestServer()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, _ := writer.CreateFormFile("files", "test.txt")
	_, _ = part.Write([]byte("hello sparkx"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/send", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201. body: %s", rr.Code, rr.Body.String())
	}
	var resp transfer.TransferResponse
	_ = json.NewDecoder(rr.Body).Decode(&resp)
	if resp.ID == "" {
		t.Error("expected non-empty transfer ID")
	}
	if resp.Status != transfer.StatusPending {
		t.Errorf("status = %q, want pending", resp.Status)
	}
}

func TestSendFileNoFiles(t *testing.T) {
	s := newTestServer()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/send", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rr.Code)
	}
}

// ─── POST /accept/{id} ─────────────────────────────────────────────────────

func TestAcceptTransfer(t *testing.T) {
	s := newTestServer()

	body := `{"text":"accept me"}`
	rr := doRequest(s.mux, http.MethodPost, "/text", strings.NewReader(body))
	var resp transfer.TransferResponse
	_ = json.NewDecoder(rr.Body).Decode(&resp)

	rr2 := doRequest(s.mux, http.MethodPost, "/accept/"+resp.ID, nil)
	if rr2.Code != http.StatusOK {
		t.Fatalf("accept status = %d, want 200. body: %s", rr2.Code, rr2.Body.String())
	}
	var acceptResp transfer.TransferResponse
	_ = json.NewDecoder(rr2.Body).Decode(&acceptResp)
	if acceptResp.Status != transfer.StatusAccepted {
		t.Errorf("status = %q, want accepted", acceptResp.Status)
	}
}

func TestAcceptTransferNotFound(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodPost, "/accept/nonexistent", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
}

// ─── GET /receive/{id} ─────────────────────────────────────────────────────

func TestReceiveText(t *testing.T) {
	s := newTestServer()

	body := `{"text":"secret message"}`
	rr := doRequest(s.mux, http.MethodPost, "/text", strings.NewReader(body))
	var resp transfer.TransferResponse
	_ = json.NewDecoder(rr.Body).Decode(&resp)

	rr2 := doRequest(s.mux, http.MethodGet, "/receive/"+resp.ID, nil)
	if rr2.Code != http.StatusOK {
		t.Fatalf("receive status = %d, want 200", rr2.Code)
	}
	if got := rr2.Body.String(); got != "secret message" {
		t.Errorf("body = %q, want 'secret message'", got)
	}
	if ct := rr2.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Errorf("Content-Type = %q, want text/plain", ct)
	}
}

func TestReceiveNotFound(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodGet, "/receive/nonexistent", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
}

func TestReceiveFile(t *testing.T) {
	s := newTestServer()

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, _ := writer.CreateFormFile("files", "hello.txt")
	_, _ = part.Write([]byte("file content"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/send", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	s.mux.ServeHTTP(rr, req)

	var resp transfer.TransferResponse
	_ = json.NewDecoder(rr.Body).Decode(&resp)

	dlReq := httptest.NewRequest(http.MethodGet, "/receive/"+resp.ID, nil)
	dlRR := httptest.NewRecorder()
	s.mux.ServeHTTP(dlRR, dlReq)

	if dlRR.Code != http.StatusOK {
		t.Fatalf("receive file status = %d, want 200. body: %s", dlRR.Code, dlRR.Body.String())
	}
	if got := dlRR.Body.String(); got != "file content" {
		t.Errorf("file content = %q, want 'file content'", got)
	}
	if cd := dlRR.Header().Get("Content-Disposition"); !strings.Contains(cd, "hello.txt") {
		t.Errorf("Content-Disposition = %q, expected to contain hello.txt", cd)
	}
}

// ─── TransferStore ──────────────────────────────────────────────────────────

func TestTransferStorePutGet(t *testing.T) {
	ts := NewTransferStore()
	pt := &pendingTransfer{
		request: transfer.TransferRequest{ID: "t1", Status: transfer.StatusPending},
		text:    "hello",
	}
	ts.Put(pt)

	got, ok := ts.Get("t1")
	if !ok {
		t.Fatal("expected to find t1")
	}
	if got.text != "hello" {
		t.Errorf("text = %q, want hello", got.text)
	}
}

func TestTransferStoreGetNotFound(t *testing.T) {
	ts := NewTransferStore()
	_, ok := ts.Get("nonexistent")
	if ok {
		t.Error("expected false for nonexistent transfer")
	}
}

func TestTransferStoreSetStatus(t *testing.T) {
	ts := NewTransferStore()
	pt := &pendingTransfer{
		request: transfer.TransferRequest{ID: "t1", Status: transfer.StatusPending},
	}
	ts.Put(pt)

	ok := ts.SetStatus("t1", transfer.StatusAccepted)
	if !ok {
		t.Error("SetStatus should return true for existing transfer")
	}
	got, _ := ts.Get("t1")
	if got.request.Status != transfer.StatusAccepted {
		t.Errorf("status = %q, want accepted", got.request.Status)
	}
}

func TestTransferStoreSetStatusNotFound(t *testing.T) {
	ts := NewTransferStore()
	ok := ts.SetStatus("nonexistent", transfer.StatusAccepted)
	if ok {
		t.Error("SetStatus should return false for nonexistent transfer")
	}
}

func TestTransferStoreDelete(t *testing.T) {
	ts := NewTransferStore()
	pt := &pendingTransfer{
		request: transfer.TransferRequest{ID: "t1"},
	}
	ts.Put(pt)
	ts.Delete("t1")

	_, ok := ts.Get("t1")
	if ok {
		t.Error("transfer should be deleted")
	}
}

func TestTransferStoreDeleteNonexistent(t *testing.T) {
	ts := NewTransferStore()
	ts.Delete("nonexistent") // should not panic
}

// ─── TransferStore concurrency ──────────────────────────────────────────────

func TestTransferStoreConcurrency(t *testing.T) {
	ts := NewTransferStore()
	done := make(chan struct{})

	go func() {
		for i := 0; i < 100; i++ {
			ts.Put(&pendingTransfer{
				request: transfer.TransferRequest{ID: fmt.Sprintf("w-%d", i)},
			})
		}
		done <- struct{}{}
	}()

	go func() {
		for i := 0; i < 100; i++ {
			ts.Get(fmt.Sprintf("w-%d", i))
		}
		done <- struct{}{}
	}()

	go func() {
		for i := 0; i < 50; i++ {
			ts.SetStatus(fmt.Sprintf("w-%d", i), transfer.StatusAccepted)
		}
		done <- struct{}{}
	}()

	for i := 0; i < 3; i++ {
		<-done
	}
}

// ─── TLS cert generation ───────────────────────────────────────────────────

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

func TestGenerateIDUnique(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		id := generateID()
		if id == "" {
			t.Fatal("generateID() returned empty")
		}
		if len(id) != 32 {
			t.Errorf("ID length = %d, want 32 hex chars", len(id))
		}
		if seen[id] {
			t.Errorf("duplicate ID: %s", id)
		}
		seen[id] = true
	}
}

// ─── Chunked session endpoints ──────────────────────────────────────────────

func TestCreateSession(t *testing.T) {
	s := newTestServer()
	body := `{"session_id":"sess-1","files":[{"id":"f1","name":"data.bin","size":1024,"chunk_size":512,"chunk_count":2}]}`
	rr := doRequest(s.mux, http.MethodPost, "/transfer/session", strings.NewReader(body))
	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201. body: %s", rr.Code, rr.Body.String())
	}
	result := decodeJSON(t, rr.Body)
	if result["session_id"] != "sess-1" {
		t.Errorf("session_id = %v, want sess-1", result["session_id"])
	}
}

func TestCreateSessionValidation(t *testing.T) {
	s := newTestServer()
	tests := []struct {
		name string
		body string
	}{
		{"empty session_id", `{"session_id":"","files":[{"id":"f1","name":"x","size":1,"chunk_size":1,"chunk_count":1}]}`},
		{"no files", `{"session_id":"s1","files":[]}`},
		{"invalid json", `{bad`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := doRequest(s.mux, http.MethodPost, "/transfer/session", strings.NewReader(tt.body))
			if rr.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rr.Code)
			}
		})
	}
}

func TestSessionMetaNotFound(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodGet, "/transfer/meta/nonexistent", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
}

func TestSessionProgressNotFound(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodGet, "/transfer/progress/nonexistent", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
}

func TestSessionMissingChunksNotFound(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodGet, "/transfer/missing/nonexistent", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
}

func TestCancelSessionNotFound(t *testing.T) {
	s := newTestServer()
	rr := doRequest(s.mux, http.MethodDelete, "/transfer/nonexistent", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
}

// ─── Full transfer lifecycle: text ──────────────────────────────────────────

func TestTextTransferLifecycle(t *testing.T) {
	s := newTestServer()

	// 1. Send text
	rr := doRequest(s.mux, http.MethodPost, "/text", strings.NewReader(`{"text":"lifecycle test"}`))
	if rr.Code != http.StatusCreated {
		t.Fatalf("send status = %d", rr.Code)
	}
	var resp transfer.TransferResponse
	_ = json.NewDecoder(rr.Body).Decode(&resp)

	// 2. Accept
	rr2 := doRequest(s.mux, http.MethodPost, "/accept/"+resp.ID, nil)
	if rr2.Code != http.StatusOK {
		t.Fatalf("accept status = %d", rr2.Code)
	}

	// 3. Receive
	rr3 := doRequest(s.mux, http.MethodGet, "/receive/"+resp.ID, nil)
	if rr3.Code != http.StatusOK {
		t.Fatalf("receive status = %d", rr3.Code)
	}
	if got := rr3.Body.String(); got != "lifecycle test" {
		t.Errorf("text = %q, want 'lifecycle test'", got)
	}
}

// ─── helpers ────────────────────────────────────────────────────────────────

func tls_cert_empty() tls.Certificate {
	return tls.Certificate{}
}

func generateTestCert(t *testing.T) (tls.Certificate, error) {
	t.Helper()
	dir := t.TempDir()
	return generateAndPersist(dir+"/cert.pem", dir+"/key.pem")
}
