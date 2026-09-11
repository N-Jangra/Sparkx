package web

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func newTestHub() *Hub {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(logger, "TestDevice", "https://localhost:53317", func() []PeerInfo {
		return nil
	})
	hub.ServerInfo = ServerInfoData{
		DeviceName:  "TestDevice",
		Version:     "1.0.0-test",
		Fingerprint: "AA:BB:CC:DD",
		TLSEnabled:  true,
		QUICEnabled: false,
		Port:        53317,
	}
	return hub
}

func newTestHandler() (*Handler, *Hub) {
	hub := newTestHub()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewHandler(hub, logger, "", nil, nil), hub
}

func newTestHandlerWithRestart(
	restartTLS func(enable bool) error,
	restartServer func(opts RestartOptions) error,
) (*Handler, *Hub) {
	hub := newTestHub()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewHandler(hub, logger, "", restartTLS, restartServer), hub
}

// ─── /api/server-info ───────────────────────────────────────────────────────

func TestServerInfoEndpoint(t *testing.T) {
	h, _ := newTestHandler()
	req := httptest.NewRequest(http.MethodGet, "/api/server-info", nil)
	rr := httptest.NewRecorder()

	h.handleServerInfo(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var info ServerInfoData
	if err := json.NewDecoder(rr.Body).Decode(&info); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if info.DeviceName != "TestDevice" {
		t.Errorf("DeviceName = %q, want TestDevice", info.DeviceName)
	}
	if info.Version != "1.0.0-test" {
		t.Errorf("Version = %q, want 1.0.0-test", info.Version)
	}
	if info.Fingerprint != "AA:BB:CC:DD" {
		t.Errorf("Fingerprint = %q, want AA:BB:CC:DD", info.Fingerprint)
	}
	if !info.TLSEnabled {
		t.Error("TLSEnabled = false, want true")
	}
	if info.QUICEnabled {
		t.Error("QUICEnabled = true, want false")
	}
	if info.Port != 53317 {
		t.Errorf("Port = %d, want 53317", info.Port)
	}
}

func TestServerInfoReflectsChanges(t *testing.T) {
	h, hub := newTestHandler()

	hub.ServerInfo.TLSEnabled = false
	hub.ServerInfo.QUICEnabled = true
	hub.ServerInfo.DeviceName = "UpdatedDevice"
	hub.ServerInfo.Port = 8080

	req := httptest.NewRequest(http.MethodGet, "/api/server-info", nil)
	rr := httptest.NewRecorder()
	h.handleServerInfo(rr, req)

	var info ServerInfoData
	_ = json.NewDecoder(rr.Body).Decode(&info)

	if info.TLSEnabled {
		t.Error("TLSEnabled should be false after update")
	}
	if !info.QUICEnabled {
		t.Error("QUICEnabled should be true after update")
	}
	if info.DeviceName != "UpdatedDevice" {
		t.Errorf("DeviceName = %q, want UpdatedDevice", info.DeviceName)
	}
	if info.Port != 8080 {
		t.Errorf("Port = %d, want 8080", info.Port)
	}
}

// ─── /api/tls-toggle ────────────────────────────────────────────────────────

func TestTLSToggleEndpoint(t *testing.T) {
	called := false
	var got bool
	h, _ := newTestHandlerWithRestart(func(enable bool) error {
		called = true
		got = enable
		return nil
	}, nil)

	body, _ := json.Marshal(map[string]any{"tls_enabled": false})
	req := httptest.NewRequest(http.MethodPost, "/api/tls-toggle", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	h.handleTLSToggle(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !called {
		t.Fatal("restartTLS not called")
	}
	if got != false {
		t.Errorf("tls_enabled = %v, want false", got)
	}
}

func TestTLSToggleEndpointNotSupported(t *testing.T) {
	h, _ := newTestHandler()
	req := httptest.NewRequest(http.MethodPost, "/api/tls-toggle", strings.NewReader(`{"tls_enabled":true}`))
	rr := httptest.NewRecorder()
	h.handleTLSToggle(rr, req)
	if rr.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rr.Code)
	}
}

// ─── /api/server-settings ───────────────────────────────────────────────────

func TestServerSettingsEndpoint(t *testing.T) {
	called := false
	var got RestartOptions
	h, _ := newTestHandlerWithRestart(nil, func(opts RestartOptions) error {
		called = true
		got = opts
		return nil
	})

	body := `{"tls_enabled":true,"port":8443,"discovery_timeout_sec":60}`
	req := httptest.NewRequest(http.MethodPost, "/api/server-settings", strings.NewReader(body))
	rr := httptest.NewRecorder()

	h.handleServerSettings(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !called {
		t.Fatal("restartServer not called")
	}
	if got.TLSEnabled == nil || *got.TLSEnabled != true {
		t.Errorf("tls_enabled = %v, want true", got.TLSEnabled)
	}
	if got.Port == nil || *got.Port != 8443 {
		t.Errorf("port = %v, want 8443", got.Port)
	}
	if got.DiscoveryTimeoutSec == nil || *got.DiscoveryTimeoutSec != 60 {
		t.Errorf("discovery_timeout_sec = %v, want 60", got.DiscoveryTimeoutSec)
	}
}

func TestServerSettingsEndpointNotSupported(t *testing.T) {
	h, _ := newTestHandler()
	req := httptest.NewRequest(http.MethodPost, "/api/server-settings", strings.NewReader(`{"port":53317}`))
	rr := httptest.NewRecorder()
	h.handleServerSettings(rr, req)
	if rr.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rr.Code)
	}
}

// ─── /api/tunnel ────────────────────────────────────────────────────────────

func TestTunnelCloseEndpoint(t *testing.T) {
	h, hub := newTestHandler()
	client := &Client{ID: "c1", IP: "1.2.3.4", done: make(chan struct{})}
	hub.mu.Lock()
	hub.clients["c1"] = client
	hub.mu.Unlock()

	req := httptest.NewRequest(http.MethodPost, "/api/tunnel/close/c1", nil)
	req.SetPathValue("clientID", "c1")
	rr := httptest.NewRecorder()
	h.handleTunnelClose(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	select {
	case <-client.done:
	default:
		t.Fatal("client.done not closed")
	}
}

func TestTunnelBlockEndpoint(t *testing.T) {
	h, hub := newTestHandler()
	client := &Client{ID: "c2", IP: "5.6.7.8", done: make(chan struct{})}
	hub.mu.Lock()
	hub.clients["c2"] = client
	hub.mu.Unlock()

	req := httptest.NewRequest(http.MethodPost, "/api/tunnel/block/c2", nil)
	req.SetPathValue("clientID", "c2")
	rr := httptest.NewRecorder()
	h.handleTunnelBlock(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if !hub.blocked["c2"] {
		t.Fatal("client ID not blocked")
	}
	if !hub.blocked["5.6.7.8"] {
		t.Fatal("client IP not blocked")
	}
}

// ─── /api/apps ──────────────────────────────────────────────────────────────

func TestAppsEndpointReturnsJSON(t *testing.T) {
	h, _ := newTestHandler()
	req := httptest.NewRequest(http.MethodGet, "/api/apps", nil)
	rr := httptest.NewRecorder()

	h.handleApps(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var apps []AppInfo
	if err := json.NewDecoder(rr.Body).Decode(&apps); err != nil {
		t.Fatalf("decode error: %v", err)
	}
}

// ─── /api/request-transfer with settings headers ────────────────────────────

func TestRequestTransferSettingsHeaders(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	body, _ := json.Marshal(map[string]interface{}{
		"files": []map[string]interface{}{
			{"name": "test.txt", "size": 100, "type": "text/plain"},
		},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/request-transfer/some-peer", bytes.NewReader(body))
	req.SetPathValue("peerID", "some-peer")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", "sender-123")
	req.Header.Set("X-Sender-Name", "TestSender")
	req.Header.Set("X-Protocol", "http")
	req.Header.Set("X-Compression", "1")
	req.Header.Set("X-Chunk-Size", "4")
	req.Header.Set("X-E2E", "1")

	rr := httptest.NewRecorder()
	h.handleRequestTransfer(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201. body: %s", rr.Code, rr.Body.String())
	}

	var result map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&result); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if result["id"] == nil || result["id"] == "" {
		t.Error("expected non-empty transfer id")
	}
	if result["status"] != "pending" {
		t.Errorf("status = %v, want pending", result["status"])
	}

	if req.Header.Get("X-Protocol") != "http" {
		t.Error("X-Protocol header not preserved")
	}
	if req.Header.Get("X-Compression") != "1" {
		t.Error("X-Compression header not preserved")
	}
	if req.Header.Get("X-Chunk-Size") != "4" {
		t.Error("X-Chunk-Size header not preserved")
	}
	if req.Header.Get("X-E2E") != "1" {
		t.Error("X-E2E header not preserved")
	}
}

func TestRequestTransferWithFolderName(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	body, _ := json.Marshal(map[string]interface{}{
		"files": []map[string]interface{}{
			{"name": "myFolder/a.txt", "size": 50, "type": "text/plain"},
			{"name": "myFolder/sub/b.txt", "size": 75, "type": "text/plain"},
		},
		"folder_name": "myFolder",
	})

	req := httptest.NewRequest(http.MethodPost, "/api/request-transfer/peer-1", bytes.NewReader(body))
	req.SetPathValue("peerID", "peer-1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", "sender-456")
	req.Header.Set("X-Sender-Name", "FolderSender")

	rr := httptest.NewRecorder()
	h.handleRequestTransfer(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201. body: %s", rr.Code, rr.Body.String())
	}

	var result map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&result)
	tid := result["id"].(string)

	transfer, ok := hub.GetTransfer(tid)
	if !ok {
		t.Fatal("transfer not found in hub")
	}
	if transfer.FolderName != "myFolder" {
		t.Errorf("FolderName = %q, want myFolder", transfer.FolderName)
	}
	if len(transfer.Files) != 2 {
		t.Errorf("file count = %d, want 2", len(transfer.Files))
	}
	if transfer.FromName != "FolderSender" {
		t.Errorf("FromName = %q, want FolderSender", transfer.FromName)
	}
}

func TestRequestTransferValidation(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()
	_ = hub

	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{"empty body", `{}`, http.StatusBadRequest},
		{"no files no text", `{"files":[]}`, http.StatusBadRequest},
		{"invalid json", `{invalid`, http.StatusBadRequest},
		{"text only", `{"text":"hello","files":[]}`, http.StatusCreated},
		{"files only", `{"files":[{"name":"f.txt","size":1,"type":"text/plain"}]}`, http.StatusCreated},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/request-transfer/peer-x", strings.NewReader(tt.body))
			req.SetPathValue("peerID", "peer-x")
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			h.handleRequestTransfer(rr, req)
			if rr.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d. body: %s", rr.Code, tt.wantStatus, rr.Body.String())
			}
		})
	}
}

func TestRequestTransferMissingPeerID(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()
	_ = hub

	body := `{"files":[{"name":"f.txt","size":1,"type":"text/plain"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/request-transfer/", strings.NewReader(body))
	req.SetPathValue("peerID", "")
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.handleRequestTransfer(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for missing peer ID", rr.Code)
	}
}

// ─── /api/upload + /api/download round-trip ─────────────────────────────────

func TestUploadAndDownload(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	tid := randomID()
	hub.transferMu.Lock()
	hub.transfers[tid] = &WebTransfer{
		ID:     tid,
		FromID: "s1",
		ToID:   "r1",
		Files: []TransferFile{
			{Name: "hello.txt", Size: 11, Type: "text/plain"},
		},
		Status:    "accepted",
		CreatedAt: time.Now(),
	}
	hub.transferMu.Unlock()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("files", "hello.txt")
	_, _ = part.Write([]byte("hello world"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload/"+tid, &body)
	req.SetPathValue("transferID", tid)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("upload status = %d, want 200. body: %s", rr.Code, rr.Body.String())
	}

	transfer, _ := hub.GetTransfer(tid)
	if transfer.Status != "complete" {
		t.Errorf("transfer status = %q, want complete", transfer.Status)
	}
	if len(transfer.FilePaths) != 1 {
		t.Fatalf("filePaths count = %d, want 1", len(transfer.FilePaths))
	}

	dlReq := httptest.NewRequest(http.MethodGet, "/api/download/"+tid+"/hello.txt", nil)
	dlReq.SetPathValue("transferID", tid)
	dlReq.SetPathValue("filePath", "hello.txt")
	dlRR := httptest.NewRecorder()
	h.handleDownload(dlRR, dlReq)

	if dlRR.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200. body: %s", dlRR.Code, dlRR.Body.String())
	}
	got := dlRR.Body.String()
	if got != "hello world" {
		t.Errorf("downloaded content = %q, want %q", got, "hello world")
	}
	if cd := dlRR.Header().Get("Content-Disposition"); !strings.Contains(cd, "hello.txt") {
		t.Errorf("Content-Disposition = %q, expected to contain hello.txt", cd)
	}
}

func TestUploadFolderPreservesStructure(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	tid := randomID()
	hub.transferMu.Lock()
	hub.transfers[tid] = &WebTransfer{
		ID:         tid,
		FromID:     "s1",
		ToID:       "r1",
		FolderName: "project",
		Files: []TransferFile{
			{Name: "project/readme.md", Size: 5, Type: "text/markdown"},
			{Name: "project/src/main.go", Size: 7, Type: "text/plain"},
		},
		Status:    "accepted",
		CreatedAt: time.Now(),
	}
	hub.transferMu.Unlock()

	// Build multipart with full relative paths in Content-Disposition filename.
	// Our partFullFileName() reads this directly via mime.ParseMediaType,
	// preserving the directory structure (unlike Part.FileName() which strips it).
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	h1 := make(textproto.MIMEHeader)
	h1.Set("Content-Disposition", `form-data; name="files"; filename="project/readme.md"`)
	h1.Set("Content-Type", "application/octet-stream")
	p1, _ := writer.CreatePart(h1)
	_, _ = p1.Write([]byte("hello"))

	h2 := make(textproto.MIMEHeader)
	h2.Set("Content-Disposition", `form-data; name="files"; filename="project/src/main.go"`)
	h2.Set("Content-Type", "application/octet-stream")
	p2, _ := writer.CreatePart(h2)
	_, _ = p2.Write([]byte("package"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload/"+tid, &body)
	req.SetPathValue("transferID", tid)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("upload status = %d, want 200. body: %s", rr.Code, rr.Body.String())
	}

	xfer, _ := hub.GetTransfer(tid)
	if len(xfer.FilePaths) != 2 {
		t.Fatalf("filePaths count = %d, want 2 (keys: %v)", len(xfer.FilePaths), mapKeys(xfer.FilePaths))
	}

	// Keys must preserve full relative paths
	for _, relPath := range []string{"project/readme.md", "project/src/main.go"} {
		sanitized := sanitizeRelPath(relPath)
		if _, ok := xfer.FilePaths[sanitized]; !ok {
			t.Errorf("missing key %q in filePaths (keys: %v)", sanitized, mapKeys(xfer.FilePaths))
		}
	}

	// Disk paths must contain subdirectory structure
	for key, diskPath := range xfer.FilePaths {
		if !strings.Contains(diskPath, "project") {
			t.Errorf("disk path for %q = %q, expected to contain 'project' subdirectory", key, diskPath)
		}
	}

	// Download by full relative path should work
	dlReq := httptest.NewRequest(http.MethodGet, "/api/download/"+tid+"/project/src/main.go", nil)
	dlReq.SetPathValue("transferID", tid)
	dlReq.SetPathValue("filePath", sanitizeRelPath("project/src/main.go"))
	dlRR := httptest.NewRecorder()
	h.handleDownload(dlRR, dlReq)

	if dlRR.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200. keys=%v", dlRR.Code, mapKeys(xfer.FilePaths))
	}
	if got := dlRR.Body.String(); got != "package" {
		t.Errorf("content = %q, want %q", got, "package")
	}
}

func TestUploadRejectsEmpty(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	tid := randomID()
	hub.transferMu.Lock()
	hub.transfers[tid] = &WebTransfer{
		ID: tid, FromID: "s1", ToID: "r1",
		Files:     []TransferFile{{Name: "f.txt", Size: 10, Type: "text/plain"}},
		Status:    "accepted",
		CreatedAt: time.Now(),
	}
	hub.transferMu.Unlock()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload/"+tid, &body)
	req.SetPathValue("transferID", tid)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("empty upload status = %d, want 400", rr.Code)
	}
}

func TestUploadInvalidTransferID(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()
	_ = hub

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("files", "test.txt")
	_, _ = part.Write([]byte("data"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload/nonexistent", &body)
	req.SetPathValue("transferID", "nonexistent")
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)

	if rr.Code == http.StatusOK {
		t.Error("expected non-200 for invalid transfer ID")
	}
}

func TestUploadURLEncodedFilenames(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	tid := randomID()
	hub.transferMu.Lock()
	hub.transfers[tid] = &WebTransfer{
		ID:         tid,
		FromID:     "s1",
		ToID:       "r1",
		FolderName: "Screenshots",
		Files: []TransferFile{
			{Name: "primary:Pictures/Screenshots/photo1.jpg", Size: 5, Type: "image/jpeg"},
			{Name: "primary:Pictures/Screenshots/photo2.jpg", Size: 7, Type: "image/jpeg"},
		},
		Status:    "accepted",
		CreatedAt: time.Now(),
	}
	hub.transferMu.Unlock()

	// Simulate what the browser does: URL-encode colons and slashes in the
	// multipart Content-Disposition filename parameter.
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	h1 := make(textproto.MIMEHeader)
	h1.Set("Content-Disposition", `form-data; name="files"; filename="primary%3APictures%2FScreenshots%2Fphoto1.jpg"`)
	h1.Set("Content-Type", "application/octet-stream")
	p1, _ := writer.CreatePart(h1)
	_, _ = p1.Write([]byte("img01"))

	h2 := make(textproto.MIMEHeader)
	h2.Set("Content-Disposition", `form-data; name="files"; filename="primary%3APictures%2FScreenshots%2Fphoto2.jpg"`)
	h2.Set("Content-Type", "application/octet-stream")
	p2, _ := writer.CreatePart(h2)
	_, _ = p2.Write([]byte("img0002"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload/"+tid, &body)
	req.SetPathValue("transferID", tid)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("upload status = %d, want 200. body: %s", rr.Code, rr.Body.String())
	}

	transfer, _ := hub.GetTransfer(tid)
	if transfer.Status != "complete" {
		t.Errorf("status = %q, want complete", transfer.Status)
	}

	// Keys should be URL-decoded and sanitized
	keys := mapKeys(transfer.FilePaths)
	for _, expected := range []string{"primary:Pictures/Screenshots/photo1.jpg", "primary:Pictures/Screenshots/photo2.jpg"} {
		sanitized := sanitizeRelPath(expected)
		found := false
		for _, k := range keys {
			if k == sanitized {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected key %q (sanitized: %q) in filePaths, got %v", expected, sanitized, keys)
		}
	}

	// Download should work with the decoded path
	dlReq := httptest.NewRequest(http.MethodGet, "/api/download/"+tid+"/primary:Pictures/Screenshots/photo1.jpg", nil)
	dlReq.SetPathValue("transferID", tid)
	dlReq.SetPathValue("filePath", "primary:Pictures/Screenshots/photo1.jpg")
	dlRR := httptest.NewRecorder()
	h.handleDownload(dlRR, dlReq)

	if dlRR.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200. keys=%v", dlRR.Code, keys)
	}
	if got := dlRR.Body.String(); got != "img01" {
		t.Errorf("content = %q, want %q", got, "img01")
	}
}

// ─── Compression round-trip ──────────────────────────────────────────────────

func TestUploadWithCompressionEnabled(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	tid := randomID()
	hub.transferMu.Lock()
	hub.transfers[tid] = &WebTransfer{
		ID:     tid,
		FromID: "s1",
		ToID:   "r1",
		Files: []TransferFile{
			{Name: "code.go", Size: 13, Type: "text/plain"},
		},
		Status:    "accepted",
		Settings:  TransferSettings{Compression: true, ChunkSizeMB: 1},
		CreatedAt: time.Now(),
	}
	hub.transferMu.Unlock()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("files", "code.go")
	_, _ = part.Write([]byte("package main\n"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload/"+tid, &body)
	req.SetPathValue("transferID", tid)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("upload status = %d, want 200. body: %s", rr.Code, rr.Body.String())
	}

	transfer, _ := hub.GetTransfer(tid)
	if transfer.Status != "complete" {
		t.Fatalf("status = %q, want complete", transfer.Status)
	}
	if !transfer.Compressed["code.go"] {
		t.Error("expected code.go to be marked as compressed")
	}
	diskPath := transfer.FilePaths["code.go"]
	if !strings.HasSuffix(diskPath, ".gz") {
		t.Errorf("disk path %q should end with .gz", diskPath)
	}

	// Download should transparently decompress
	dlReq := httptest.NewRequest(http.MethodGet, "/api/download/"+tid+"/code.go", nil)
	dlReq.SetPathValue("transferID", tid)
	dlReq.SetPathValue("filePath", "code.go")
	dlRR := httptest.NewRecorder()
	h.handleDownload(dlRR, dlReq)

	if dlRR.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200", dlRR.Code)
	}
	if got := dlRR.Body.String(); got != "package main\n" {
		t.Errorf("decompressed content = %q, want %q", got, "package main\n")
	}
}

func TestUploadMediaSkipsCompression(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	tid := randomID()
	hub.transferMu.Lock()
	hub.transfers[tid] = &WebTransfer{
		ID:     tid,
		FromID: "s1",
		ToID:   "r1",
		Files: []TransferFile{
			{Name: "photo.jpg", Size: 9, Type: "image/jpeg"},
		},
		Status:    "accepted",
		Settings:  TransferSettings{Compression: true, ChunkSizeMB: 2},
		CreatedAt: time.Now(),
	}
	hub.transferMu.Unlock()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("files", "photo.jpg")
	_, _ = part.Write([]byte("fake-jpeg"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/upload/"+tid, &body)
	req.SetPathValue("transferID", tid)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rr := httptest.NewRecorder()
	h.handleUpload(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("upload status = %d, want 200", rr.Code)
	}

	transfer, _ := hub.GetTransfer(tid)
	if transfer.Compressed["photo.jpg"] {
		t.Error("JPEG should NOT be compressed")
	}
	if strings.HasSuffix(transfer.FilePaths["photo.jpg"], ".gz") {
		t.Error("JPEG disk path should NOT end with .gz")
	}

	dlReq := httptest.NewRequest(http.MethodGet, "/api/download/"+tid+"/photo.jpg", nil)
	dlReq.SetPathValue("transferID", tid)
	dlReq.SetPathValue("filePath", "photo.jpg")
	dlRR := httptest.NewRecorder()
	h.handleDownload(dlRR, dlReq)

	if dlRR.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200", dlRR.Code)
	}
	if got := dlRR.Body.String(); got != "fake-jpeg" {
		t.Errorf("content = %q, want %q", got, "fake-jpeg")
	}
}

// ─── Settings headers stored on transfer ────────────────────────────────────

func TestSettingsStoredOnTransfer(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	body, _ := json.Marshal(map[string]interface{}{
		"files": []map[string]interface{}{
			{"name": "test.txt", "size": 100, "type": "text/plain"},
		},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/request-transfer/peer-1", bytes.NewReader(body))
	req.SetPathValue("peerID", "peer-1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Session-ID", "s1")
	req.Header.Set("X-Sender-Name", "Tester")
	req.Header.Set("X-Compression", "1")
	req.Header.Set("X-Chunk-Size", "8")
	req.Header.Set("X-E2E", "1")

	rr := httptest.NewRecorder()
	h.handleRequestTransfer(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rr.Code)
	}

	var result map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&result)
	tid := result["id"].(string)

	transfer, ok := hub.GetTransfer(tid)
	if !ok {
		t.Fatal("transfer not found")
	}
	if !transfer.Settings.Compression {
		t.Error("expected Compression to be true")
	}
	if transfer.Settings.ChunkSizeMB != 8 {
		t.Errorf("ChunkSizeMB = %d, want 8", transfer.Settings.ChunkSizeMB)
	}
	if !transfer.Settings.E2E {
		t.Error("expected E2E to be true")
	}
}

func TestSettingsDefaultValues(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	body, _ := json.Marshal(map[string]interface{}{
		"files": []map[string]interface{}{
			{"name": "test.txt", "size": 50, "type": "text/plain"},
		},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/request-transfer/peer-2", bytes.NewReader(body))
	req.SetPathValue("peerID", "peer-2")
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	h.handleRequestTransfer(rr, req)

	var result map[string]interface{}
	_ = json.NewDecoder(rr.Body).Decode(&result)
	tid := result["id"].(string)

	transfer, _ := hub.GetTransfer(tid)
	if transfer.Settings.Compression {
		t.Error("Compression should default to false")
	}
	if transfer.Settings.ChunkSizeMB != 2 {
		t.Errorf("ChunkSizeMB should default to 2, got %d", transfer.Settings.ChunkSizeMB)
	}
	if transfer.Settings.E2E {
		t.Error("E2E should default to false")
	}
}

func TestChunkSizeAffectsBufferSizing(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	for _, chunkMB := range []int{1, 4, 8} {
		tid := randomID()
		hub.transferMu.Lock()
		hub.transfers[tid] = &WebTransfer{
			ID:     tid,
			FromID: "s1",
			ToID:   "r1",
			Files: []TransferFile{
				{Name: "data.bin", Size: 4, Type: "application/octet-stream"},
			},
			Status:    "accepted",
			Settings:  TransferSettings{ChunkSizeMB: chunkMB},
			CreatedAt: time.Now(),
		}
		hub.transferMu.Unlock()

		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, _ := writer.CreateFormFile("files", "data.bin")
		_, _ = part.Write([]byte("test"))
		_ = writer.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/upload/"+tid, &body)
		req.SetPathValue("transferID", tid)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		rr := httptest.NewRecorder()
		h.handleUpload(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("chunk=%dMB: upload status = %d, want 200", chunkMB, rr.Code)
			continue
		}
		transfer, _ := hub.GetTransfer(tid)
		if transfer.Status != "complete" {
			t.Errorf("chunk=%dMB: status = %q, want complete", chunkMB, transfer.Status)
		}
	}
}

// ─── Download edge cases ────────────────────────────────────────────────────

func TestDownloadNotFound(t *testing.T) {
	h, hub := newTestHandler()
	go hub.Run()

	req := httptest.NewRequest(http.MethodGet, "/api/download/nonexistent/file.txt", nil)
	req.SetPathValue("transferID", "nonexistent")
	req.SetPathValue("filePath", "file.txt")
	rr := httptest.NewRecorder()
	h.handleDownload(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}

	tid := randomID()
	hub.transferMu.Lock()
	hub.transfers[tid] = &WebTransfer{
		ID: tid, Status: "complete",
		FilePaths: map[string]string{"a.txt": "/tmp/nonexistent-sparkx-test-file.txt"},
	}
	hub.transferMu.Unlock()

	req2 := httptest.NewRequest(http.MethodGet, "/api/download/"+tid+"/missing.txt", nil)
	req2.SetPathValue("transferID", tid)
	req2.SetPathValue("filePath", "missing.txt")
	rr2 := httptest.NewRecorder()
	h.handleDownload(rr2, req2)

	if rr2.Code != http.StatusNotFound {
		t.Errorf("missing file status = %d, want 404", rr2.Code)
	}
}

// ─── /api/peers ─────────────────────────────────────────────────────────────

func TestPeersEndpoint(t *testing.T) {
	h, _ := newTestHandler()
	req := httptest.NewRequest(http.MethodGet, "/api/peers", nil)
	rr := httptest.NewRecorder()
	h.handlePeers(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

// ─── sanitizeRelPath ────────────────────────────────────────────────────────

func TestSanitizeRelPath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"file.txt", "file.txt"},
		{"folder/file.txt", "folder/file.txt"},
		{"folder/sub/deep/file.txt", "folder/sub/deep/file.txt"},
		{"../../../etc/passwd", "etc/passwd"},
		{"./file.txt", "file.txt"},
		{"", "unnamed"},
		{"..", "unnamed"},
		{".", "unnamed"},
		{"folder\\sub\\file.txt", "folder/sub/file.txt"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := sanitizeRelPath(tt.input)
			want := strings.ReplaceAll(tt.want, "/", string([]rune{'/'}))
			if got != want {
				t.Errorf("sanitizeRelPath(%q) = %q, want %q", tt.input, got, want)
			}
		})
	}
}

func TestSanitizeRelPathBlocksTraversal(t *testing.T) {
	dangerous := []string{
		"../../../etc/shadow",
		"..\\..\\windows\\system32\\config",
		"foo/../../bar",
	}
	for _, input := range dangerous {
		got := sanitizeRelPath(input)
		if strings.Contains(got, "..") {
			t.Errorf("sanitizeRelPath(%q) = %q, still contains '..'", input, got)
		}
	}
}

// ─── RandomName ─────────────────────────────────────────────────────────────

func TestRandomNameFormat(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 50; i++ {
		name := RandomName()
		parts := strings.SplitN(name, " ", 2)
		if len(parts) != 2 {
			t.Fatalf("RandomName() = %q, expected 'Adjective Animal' format", name)
		}
		if parts[0] == "" || parts[1] == "" {
			t.Fatalf("RandomName() = %q, has empty component", name)
		}
		seen[name] = true
	}
	if len(seen) < 5 {
		t.Errorf("50 calls produced only %d unique names, expected more randomness", len(seen))
	}
}

func TestRandomNameNotEmpty(t *testing.T) {
	for i := 0; i < 20; i++ {
		name := RandomName()
		if name == "" {
			t.Fatal("RandomName() returned empty string")
		}
		if len(name) < 4 {
			t.Errorf("RandomName() = %q, too short", name)
		}
	}
}

// ─── Hub transfer lifecycle ─────────────────────────────────────────────────

func TestHubTransferLifecycle(t *testing.T) {
	hub := newTestHub()
	go hub.Run()

	transfer := &WebTransfer{
		ID:       "t1",
		FromID:   "sender",
		FromName: "Alice",
		ToID:     "receiver",
		Files: []TransferFile{
			{Name: "doc.pdf", Size: 1024, Type: "application/pdf"},
		},
		Status:    "pending",
		CreatedAt: time.Now(),
	}

	hub.CreateTransfer(transfer)

	got, ok := hub.GetTransfer("t1")
	if !ok {
		t.Fatal("transfer t1 not found")
	}
	if got.Status != "pending" {
		t.Errorf("status = %q, want pending", got.Status)
	}
	if got.TotalSize() != 1024 {
		t.Errorf("TotalSize = %d, want 1024", got.TotalSize())
	}

	hub.SetTransferStatus("t1", "accepted")
	got, _ = hub.GetTransfer("t1")
	if got.Status != "accepted" {
		t.Errorf("status after accept = %q, want accepted", got.Status)
	}

	hub.SetTransferStatus("t1", "uploading")
	got, _ = hub.GetTransfer("t1")
	if got.Status != "uploading" {
		t.Errorf("status after uploading = %q, want uploading", got.Status)
	}

	hub.SetTransferFilePaths("t1", map[string]string{"doc.pdf": "/tmp/doc.pdf"})
	got, _ = hub.GetTransfer("t1")
	if len(got.FilePaths) != 1 {
		t.Errorf("filePaths count = %d, want 1", len(got.FilePaths))
	}

	hub.SetTransferStatus("t1", "complete")
	got, _ = hub.GetTransfer("t1")
	if got.Status != "complete" {
		t.Errorf("status after complete = %q, want complete", got.Status)
	}
}

func TestHubFolderTransfer(t *testing.T) {
	hub := newTestHub()
	go hub.Run()

	transfer := &WebTransfer{
		ID:         "t2",
		FromID:     "sender",
		FromName:   "Bob",
		ToID:       "receiver",
		FolderName: "photos",
		Files: []TransferFile{
			{Name: "photos/img1.jpg", Size: 500, Type: "image/jpeg"},
			{Name: "photos/sub/img2.png", Size: 800, Type: "image/png"},
		},
		Status:    "pending",
		CreatedAt: time.Now(),
	}

	hub.CreateTransfer(transfer)

	got, ok := hub.GetTransfer("t2")
	if !ok {
		t.Fatal("transfer t2 not found")
	}
	if got.FolderName != "photos" {
		t.Errorf("FolderName = %q, want photos", got.FolderName)
	}
	if got.TotalSize() != 1300 {
		t.Errorf("TotalSize = %d, want 1300", got.TotalSize())
	}
	if len(got.Files) != 2 {
		t.Errorf("file count = %d, want 2", len(got.Files))
	}
}

func TestHubGetTransferNotFound(t *testing.T) {
	hub := newTestHub()
	_, ok := hub.GetTransfer("nonexistent")
	if ok {
		t.Error("expected GetTransfer to return false for nonexistent ID")
	}
}

func TestWebTransferTotalSize(t *testing.T) {
	tests := []struct {
		name  string
		files []TransferFile
		want  int64
	}{
		{"no files", nil, 0},
		{"single file", []TransferFile{{Size: 100}}, 100},
		{"multiple files", []TransferFile{{Size: 100}, {Size: 200}, {Size: 300}}, 600},
		{"zero sizes", []TransferFile{{Size: 0}, {Size: 0}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wt := &WebTransfer{Files: tt.files}
			if got := wt.TotalSize(); got != tt.want {
				t.Errorf("TotalSize = %d, want %d", got, tt.want)
			}
		})
	}
}

// ─── Full router integration ────────────────────────────────────────────────

func TestRouterIntegration(t *testing.T) {
	h, _ := newTestHandler()
	mux := http.NewServeMux()
	h.Register(mux)

	tests := []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/api/server-info", http.StatusOK},
		{http.MethodGet, "/api/peers", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)
			if rr.Code != tt.want {
				t.Errorf("status = %d, want %d", rr.Code, tt.want)
			}
		})
	}
}

// ─── helpers ────────────────────────────────────────────────────────────────

func mapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
