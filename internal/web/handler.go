package web

import (
	"compress/gzip"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/estra/sparkx/internal/discovery"
	"github.com/estra/sparkx/internal/identity"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  65536,
	WriteBufferSize: 65536,
}

type Handler struct {
	hub           *Hub
	logger        *slog.Logger
	mu            sync.RWMutex
	receiveDir    string // base directory for received uploads; empty means use default
	restartTLS    func(enable bool) error
	restartServer func(opts RestartOptions) error
	appsMu        sync.Mutex
	apps          map[string]AppInfo
	sink          Sink
	autoAccept    bool // accept relay transfers when no local UI is open
	secure        bool // remote devices reach this server over TLS only
	own           tls.Certificate
	manual        *discovery.Manual
	clients       peerClients
}

type RestartOptions struct {
	TLSEnabled          *bool `json:"tls_enabled,omitempty"`
	Port                *int  `json:"port,omitempty"`
	DiscoveryTimeoutSec *int  `json:"discovery_timeout_sec,omitempty"`
}

func NewHandler(hub *Hub, logger *slog.Logger, receiveDir string, restartTLS func(enable bool) error, restartServer func(opts RestartOptions) error) *Handler {
	return &Handler{
		hub:           hub,
		logger:        logger,
		receiveDir:    receiveDir,
		restartTLS:    restartTLS,
		restartServer: restartServer,
	}
}

// SetSink makes transfers addressed to this device's own UI go straight to sink.
// label is the destination shown to the user.
func (h *Handler) SetSink(sink Sink, label string) {
	h.sink = sink
	h.hub.hasSink = sink != nil
	h.hub.SetReceivePath(label)
}

// SetSecure marks a server that uses TLS for remote devices while its own UI
// talks plain HTTP over loopback.
func (h *Handler) SetSecure() { h.secure = true }

// SetAutoAccept accepts incoming device-to-device transfers without a prompt.
func (h *Handler) SetAutoAccept(v bool) { h.autoAccept = v }

// SetReceiveDir sets the directory where received files are saved (e.g. from GUI folder picker).
func (h *Handler) SetReceiveDir(dir string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.receiveDir = dir
	if h.hub != nil {
		h.hub.SetReceivePath(dir)
	}
}

// webTransferBaseDir returns the base directory for web uploads. Prefers h.receiveDir if set.
func (h *Handler) webTransferBaseDir() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.receiveDir != "" {
		return h.receiveDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/sparkx-web-transfers"
	}
	return filepath.Join(home, ".sparkx", "web-transfers")
}

func (h *Handler) Register(mux *http.ServeMux) {
	staticSub, err := fs.Sub(StaticFS, "static")
	if err != nil {
		h.logger.Error("failed to create static sub filesystem", "error", err)
		return
	}
	fileServer := http.FileServer(http.FS(staticSub))

	mux.HandleFunc("GET /ws", h.handleWebSocket)
	mux.HandleFunc("POST /api/request-transfer/{peerID}", h.handleRequestTransfer)
	mux.HandleFunc("POST /api/upload/{transferID}", h.handleUpload)
	mux.HandleFunc("POST /api/relay/request", h.handleRelayRequest)
	mux.HandleFunc("GET /api/relay/status/{transferID}", h.handleRelayStatus)
	mux.HandleFunc("POST /api/relay/upload/{transferID}", h.handleRelayUpload)
	mux.HandleFunc("POST /api/relay/progress/{transferID}", h.handleRelayProgress)
	mux.HandleFunc("GET /api/download/{transferID}/{filePath...}", h.handleDownload)
	mux.HandleFunc("GET /api/save-dir", h.handleSaveDir)
	mux.HandleFunc("POST /api/save-dir", h.handleSaveDir)
	mux.HandleFunc("GET /api/peers", h.handlePeers)
	mux.HandleFunc("GET /api/devices", localOnly(h.handleDevices))
	mux.HandleFunc("POST /api/devices", localOnly(h.handleDevices))
	mux.HandleFunc("DELETE /api/devices", localOnly(h.handleDevices))
	mux.HandleFunc("GET /api/qr.png", h.handleQR)
	mux.HandleFunc("GET /api/server-info", h.handleServerInfo)
	mux.HandleFunc("POST /api/tls-toggle", localOnly(h.handleTLSToggle))
	mux.HandleFunc("POST /api/server-settings", localOnly(h.handleServerSettings))
	mux.HandleFunc("GET /api/apps", localOnly(h.handleApps))
	mux.HandleFunc("GET /api/apps/download/{appID}", localOnly(h.handleAppDownload))
	mux.HandleFunc("POST /api/tunnel/close/{clientID}", localOnly(h.handleTunnelClose))
	mux.HandleFunc("POST /api/tunnel/block/{clientID}", localOnly(h.handleTunnelBlock))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/" {
			path = "index.html"
		} else {
			path = strings.TrimPrefix(path, "/")
		}
		if f, err := staticSub.Open(path); err == nil {
			f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	})
}

// ─── WebSocket upgrade ──────────────────────────────────────────────────────

func (h *Handler) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Error("websocket upgrade failed", "error", err)
		return
	}

	clientIP := r.RemoteAddr
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		clientIP = strings.Split(fwd, ",")[0]
	}
	if idx := strings.LastIndex(clientIP, ":"); idx > 0 {
		clientIP = clientIP[:idx]
	}
	// Anyone coming over the network is a guest, whichever of our addresses
	// (Wi-Fi, hotspot, cable) they used.
	tunnel := !isLoopback(r)

	client := &Client{
		ID:        randomID(),
		Name:      RandomName(),
		IP:        clientIP,
		Tunnel:    tunnel,
		Local:     isLoopback(r),
		hub:       h.hub,
		conn:      conn,
		send:      make(chan []byte, 256),
		done:      make(chan struct{}),
		createdAt: time.Now(),
	}

	h.hub.register <- client
	go client.writePump()
	go client.readPump()
}

// ─── Phase 1: Request transfer (metadata only, no file data) ────────────────

func (h *Handler) handleRequestTransfer(w http.ResponseWriter, r *http.Request) {
	peerID := r.PathValue("peerID")
	if peerID == "" {
		http.Error(w, `{"error":"peer id required"}`, http.StatusBadRequest)
		return
	}

	senderID := r.Header.Get("X-Session-ID")
	senderName := r.Header.Get("X-Sender-Name")
	if senderName == "" {
		senderName = "Unknown"
	}

	var body struct {
		Files      []TransferFile `json:"files"`
		Text       string         `json:"text"`
		FolderName string         `json:"folder_name"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMetadataBytes)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !validSizes(body.Files) {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if len(body.Files) == 0 && body.Text == "" {
		http.Error(w, `{"error":"files or text required"}`, http.StatusBadRequest)
		return
	}

	settings := TransferSettings{Compression: r.Header.Get("X-Compression") == "1"}

	transferID := randomID()
	transfer := &WebTransfer{
		ID:         transferID,
		FromID:     senderID,
		FromName:   senderName,
		ToID:       peerID,
		Files:      body.Files,
		FolderName: body.FolderName,
		Text:       body.Text,
		Status:     "pending",
		Settings:   settings,
		CreatedAt:  time.Now(),
	}

	// A discovered SparkX peer is not a local WebSocket client. Create a
	// transfer on that server and retain a local proxy for the browser.
	if _, local := h.hub.GetClient(peerID); !local {
		if peer, found := h.hub.FindPeer(peerID); found && peer.URL != "" {
			remoteID := transferID
			token := randomID()
			transfer.Relay = &RelayTransfer{RemoteID: remoteID, RemoteURL: strings.TrimRight(peer.URL, "/"), Token: token}
			if strings.HasPrefix(peer.URL, "https://") {
				transfer.Relay.Fingerprint = peer.Fingerprint
			}
			origin := relayOrigin(r, peer.URL)
			if h.secure {
				origin = "https://" + strings.TrimPrefix(origin, "http://")
			}
			if err := h.forwardRelayRequest(r, transfer, origin+"/api/relay/progress/"+transferID); err != nil {
				h.logger.Error("relay request failed", "peer", peerID, "error", err)
				message := "remote server unavailable"
				if strings.Contains(err.Error(), "identity does not match") {
					message = "that device's identity does not match; not sending"
				}
				http.Error(w, fmt.Sprintf(`{"error":%q}`, message), http.StatusBadGateway)
				return
			}
			h.hub.CreateTransfer(transfer)
			go h.watchRelayTransfer(transfer.ID)
			h.writeTransferCreated(w, transferID)
			return
		}
	}

	h.hub.CreateTransfer(transfer)
	h.logger.Info("transfer requested", "id", transferID, "from", senderName, "to", peerID, "files", len(body.Files))

	h.writeTransferCreated(w, transferID)
}

func (h *Handler) writeTransferCreated(w http.ResponseWriter, id string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"id":     id,
		"status": "pending",
	})
}

// ─── Phase 2: Upload (called after receiver accepts) ────────────────────────

func (h *Handler) handleUpload(w http.ResponseWriter, r *http.Request) {
	transferID := r.PathValue("transferID")
	t, ok := h.hub.GetTransfer(transferID)
	if !ok {
		http.Error(w, `{"error":"transfer not found"}`, http.StatusNotFound)
		return
	}
	if t.Status != "accepted" {
		http.Error(w, `{"error":"transfer not accepted yet"}`, http.StatusConflict)
		return
	}
	if t.Relay != nil {
		h.relayUpload(w, r, t)
		return
	}

	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, `{"error":"bad gzip body"}`, http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(gz)
	}

	reader, err := r.MultipartReader()
	if err != nil {
		h.logger.Error("multipart reader error", "error", err)
		http.Error(w, `{"error":"expected multipart form"}`, http.StatusBadRequest)
		return
	}
	h.hub.SetTransferStatus(transferID, "uploading")

	// Files for this device's own UI go straight to their destination. Files for
	// a remote browser are staged on this host until the browser downloads them.
	var sink Sink
	if target, ok := h.hub.GetClient(t.ToID); h.sink != nil && ((ok && target.Local) || (t.ToID == "" && h.autoAccept)) {
		sink = h.sink
	}
	stageDir := filepath.Join(h.webTransferBaseDir(), transferID)

	var open SinkFile
	pipe := newSavePipeline()
	fail := func(status int, msg string, err error) {
		pipe.wg.Wait()
		if open != nil {
			open.Abort()
		}
		h.logger.Error(msg, "id", transferID, "error", err)
		h.hub.Fail(transferID)
		http.Error(w, fmt.Sprintf(`{"error":%q}`, msg), status)
	}

	totalExpected := t.TotalSize()
	var totalRead int64
	filePaths := make(map[string]string)
	savedTo := ""
	var names []TransferFileLink
	lastBroadcast := time.Now()
	reporter := h.newRelayReporter(t)
	defer reporter.close()
	// Progress counts saved bytes, not bytes merely received into memory.
	var streamed int64
	progress := func() {
		sent := streamed + pipe.saved.Load()
		h.hub.BroadcastProgress(transferID, sent, totalExpected)
		reporter.send(sent, totalExpected)
		lastBroadcast = time.Now()
	}

	buf := make([]byte, 256<<10)
	head := make([]byte, pipelineFileLimit+1)

	for {
		if err := pipe.failure(); err != nil {
			fail(http.StatusInternalServerError, "cannot save file", err)
			return
		}
		if err := h.uploadAllowed(transferID, totalRead, totalExpected); err != nil {
			fail(http.StatusConflict, "upload stopped", err)
			return
		}
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(http.StatusBadRequest, "upload interrupted", err)
			return
		}
		filename := partFullFileName(part)
		if filename == "" {
			filename = part.FileName()
		}
		if filename == "" {
			continue
		}
		if decoded, err := url.QueryUnescape(filename); err == nil {
			filename = decoded
		}
		safeName := sanitizeRelPath(filename)

		var destPath string
		if sink == nil {
			destPath = filepath.Join(stageDir, safeName)
		}
		create := func() (SinkFile, error) {
			if sink != nil {
				return sink.Create(filepath.ToSlash(safeName))
			}
			return createStaged(destPath)
		}
		record := func(size int64) func(string) {
			return func(location string) {
				if sink == nil {
					location = destPath
				}
				savedTo = location
				filePaths[safeName] = location
				names = append(names, TransferFileLink{Name: filepath.ToSlash(safeName), Size: size})
			}
		}

		n, readErr := io.ReadFull(part, head)
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			// The whole file fits in memory: save it in the background.
			totalRead += int64(n)
			pipe.save(append([]byte(nil), head[:n]...), create, record(int64(n)))
			if time.Since(lastBroadcast) > 200*time.Millisecond {
				progress()
			}
			continue
		}
		if readErr != nil {
			fail(http.StatusBadRequest, "upload interrupted", readErr)
			return
		}

		// A large file: stream it straight to storage.
		open, err = create()
		if err != nil {
			open = nil
			fail(http.StatusInternalServerError, "cannot create file", err)
			return
		}
		// multipart hands out about 4 KB per read; writing each one separately is
		// very slow on Android storage.
		out := newAdaptiveWriter(open)
		var size int64
		for data := head[:n]; ; {
			if len(data) > 0 {
				if _, err := out.Write(data); err != nil {
					fail(http.StatusInternalServerError, "file write failed", err)
					return
				}
				size += int64(len(data))
				totalRead += int64(len(data))
				streamed += int64(len(data))
				if err := h.uploadAllowed(transferID, totalRead, totalExpected); err != nil {
					fail(http.StatusConflict, "upload stopped", err)
					return
				}
				if time.Since(lastBroadcast) > 200*time.Millisecond {
					progress()
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				fail(http.StatusBadRequest, "upload interrupted", readErr)
				return
			}
			var m int
			m, readErr = part.Read(buf)
			data = buf[:m]
		}
		if err := out.Flush(); err != nil {
			fail(http.StatusInternalServerError, "file write failed", err)
			return
		}
		location, err := open.Commit()
		open = nil
		if err != nil {
			fail(http.StatusInternalServerError, "cannot save file", err)
			return
		}
		pipe.mu.Lock()
		record(size)(location)
		pipe.mu.Unlock()
	}

	// Keep reporting while the remaining small files are saved.
	finished := make(chan struct{})
	go func() { pipe.wg.Wait(); close(finished) }()
	for waiting := true; waiting; {
		select {
		case <-finished:
			waiting = false
		case <-time.After(200 * time.Millisecond):
			progress()
		}
	}
	if err := pipe.failure(); err != nil {
		fail(http.StatusInternalServerError, "cannot save file", err)
		return
	}

	if totalRead == 0 || len(filePaths) == 0 {
		fail(http.StatusBadRequest, "no file data received", nil)
		return
	}
	if totalRead < totalExpected {
		fail(http.StatusBadRequest, "upload incomplete", io.ErrUnexpectedEOF)
		return
	}
	progress()

	h.hub.SetTransferFilePaths(transferID, filePaths)
	status := "staged"
	if sink != nil {
		status = "complete"
		h.hub.SetTransferStatus(transferID, "complete")
		h.hub.send(t.ToID, "transfer_complete", TransferCompleteData{ID: transferID, Files: names, SavedTo: savedTo})
		h.hub.MarkDelivered(transferID)
	} else {
		h.hub.CompleteTransfer(transferID)
	}

	h.logger.Info("upload complete", "id", transferID, "bytes", totalRead, "files", len(filePaths), "status", status, "saved_to", savedTo)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}

type stagedFile struct{ *os.File }

func (f stagedFile) Commit() (string, error) { return f.Name(), f.Close() }
func (f stagedFile) Abort()                  { _ = f.Close(); _ = os.Remove(f.Name()) }

func createStaged(path string) (SinkFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return stagedFile{f}, nil
}

type relayRequest struct {
	ID          string           `json:"id"`
	FromName    string           `json:"from_name"`
	Files       []TransferFile   `json:"files"`
	FolderName  string           `json:"folder_name,omitempty"`
	Text        string           `json:"text,omitempty"`
	Settings    TransferSettings `json:"settings"`
	Token       string           `json:"token"`
	Device      string           `json:"device,omitempty"`
	ProgressURL string           `json:"progress_url,omitempty"`
}

func (h *Handler) forwardRelayRequest(r *http.Request, t *WebTransfer, progressURL string) error {
	body, err := json.Marshal(relayRequest{ID: t.ID, FromName: t.FromName, Files: t.Files,
		FolderName: t.FolderName, Text: t.Text, Settings: t.Settings,
		Token: t.Relay.Token, ProgressURL: progressURL, Device: h.hub.serverName})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, t.Relay.RemoteURL+"/api/relay/request", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.peerClient(t.Relay.Fingerprint, false).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("remote request returned %s", resp.Status)
	}
	var result struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	if result.ID != "" {
		t.Relay.RemoteID = result.ID
	}
	return nil
}

func (h *Handler) handleRelayRequest(w http.ResponseWriter, r *http.Request) {
	var req relayRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxMetadataBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" || req.Token == "" || !validSizes(req.Files) {
		http.Error(w, `{"error":"invalid relay request"}`, http.StatusBadRequest)
		return
	}
	// Progress may only be posted back to the device that is asking.
	if !sameAddress(req.ProgressURL, r.RemoteAddr) {
		req.ProgressURL = ""
	}
	targetID, status := "", "accepted"
	target, ok := h.hub.LocalClient()
	if !ok && !h.autoAccept {
		target, ok = h.hub.FirstWebClient()
	}
	if ok {
		targetID, status = target.ID, "pending"
	} else if !h.autoAccept {
		http.Error(w, `{"error":"receiver has no web client"}`, http.StatusConflict)
		return
	}
	id := randomID()
	t := &WebTransfer{ID: id, FromID: "relay:" + req.ID, FromName: req.FromName, ToID: targetID,
		Files: req.Files, FolderName: req.FolderName, Text: req.Text, Status: status, Settings: req.Settings,
		CreatedAt: time.Now(), RelayToken: req.Token, RelayProgressURL: req.ProgressURL,
		FromDevice: req.Device, FromFingerprint: identity.FromRequest(r)}
	if t.FromDevice == "" {
		t.FromDevice = req.FromName
	}
	h.hub.CreateTransfer(t)
	h.logger.Info("relay request accepted", "id", id, "from", req.FromName, "code", identity.Code(t.FromFingerprint), "to", targetID)
	w.Header().Set("Content-Type", "application/json")
	if targetID == "" && req.Text != "" && len(req.Files) == 0 {
		fmt.Printf("\nText from %s:\n%s\n", req.FromName, req.Text)
		h.hub.MarkDelivered(id)
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "status": "pending"})
}

func (h *Handler) relayAuthorized(r *http.Request, t *WebTransfer) bool {
	return t != nil && t.RelayToken != "" && r.Header.Get("X-Relay-Token") == t.RelayToken &&
		(t.FromFingerprint == "" || identity.FromRequest(r) == t.FromFingerprint)
}

func (h *Handler) handleRelayStatus(w http.ResponseWriter, r *http.Request) {
	t, ok := h.hub.GetTransfer(r.PathValue("transferID"))
	if !ok || !h.relayAuthorized(r, t) {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	status, received := h.hub.State(t.ID)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": t.ID, "status": status, "received": received})
}

func (h *Handler) handleRelayUpload(w http.ResponseWriter, r *http.Request) {
	t, ok := h.hub.GetTransfer(r.PathValue("transferID"))
	if !ok || !h.relayAuthorized(r, t) {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	if t.Status != "accepted" {
		http.Error(w, `{"error":"transfer not accepted"}`, http.StatusConflict)
		return
	}
	// Reuse the normal multipart storage/completion path. Relay metadata is
	// callback-only and does not make this transfer relay again.
	h.handleUpload(w, r)
}

func (h *Handler) handleRelayProgress(w http.ResponseWriter, r *http.Request) {
	t, ok := h.hub.GetTransfer(r.PathValue("transferID"))
	if !ok || t.Relay == nil || r.Header.Get("X-Relay-Token") != t.Relay.Token ||
		(t.Relay.Fingerprint != "" && identity.FromRequest(r) != t.Relay.Fingerprint) {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	var d TransferProgressData
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		http.Error(w, `{"error":"invalid progress"}`, http.StatusBadRequest)
		return
	}
	h.hub.NotifyProgress(t.ID, d.BytesSent, d.BytesTotal)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) sendRelayProgress(t *WebTransfer, sent, total int64) {
	if t.RelayProgressURL == "" || t.RelayToken == "" {
		return
	}
	body, _ := json.Marshal(TransferProgressData{ID: t.ID, BytesSent: sent, BytesTotal: total})
	req, err := http.NewRequest(http.MethodPost, t.RelayProgressURL, strings.NewReader(string(body)))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Relay-Token", t.RelayToken)
	resp, err := h.peerClient(t.FromFingerprint, false).Do(req)
	if err == nil {
		resp.Body.Close()
	}
}

// relayReporter posts progress to the sending server from its own goroutine.
// Only the latest value matters, so a slow network drops updates instead of
// pausing the transfer.
type relayReporter struct {
	latest chan [2]int64
	done   chan struct{}
}

func (h *Handler) newRelayReporter(t *WebTransfer) *relayReporter {
	r := &relayReporter{latest: make(chan [2]int64, 1), done: make(chan struct{})}
	go func() {
		defer close(r.done)
		for v := range r.latest {
			h.sendRelayProgress(t, v[0], v[1])
		}
	}()
	return r
}

// send must only be called from one goroutine.
func (r *relayReporter) send(sent, total int64) {
	select {
	case <-r.latest:
	default:
	}
	r.latest <- [2]int64{sent, total}
}

// close waits so that no progress arrives after the transfer's final status.
func (r *relayReporter) close() {
	close(r.latest)
	<-r.done
}

// relayUpload streams the sender's body to the receiving server. Progress shown
// to the sender comes from the receiver, so it reflects bytes actually stored.
func (h *Handler) relayUpload(w http.ResponseWriter, r *http.Request, t *WebTransfer) {
	h.hub.SetTransferStatus(t.ID, "uploading")
	status, err := h.forwardRelayUpload(r, t)
	if err != nil {
		h.logger.Error("relay upload failed", "id", t.ID, "error", err)
		h.hub.Fail(t.ID)
		http.Error(w, `{"error":"remote upload failed"}`, http.StatusBadGateway)
		return
	}
	if status == "staged" {
		h.hub.SetTransferStatus(t.ID, "complete")
		h.hub.NotifyTransfer(t.ID, "transfer_staged")
		go h.watchRelayTransfer(t.ID)
	} else {
		h.hub.MarkDelivered(t.ID)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}

func (h *Handler) forwardRelayUpload(r *http.Request, t *WebTransfer) (string, error) {
	body, encoding := io.Reader(r.Body), ""
	if t.Settings.Compression {
		body, encoding = GzipUpload(r.Body, t.Files)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost,
		t.Relay.RemoteURL+"/api/relay/upload/"+url.PathEscape(t.Relay.RemoteID), body)
	if err != nil {
		return "", err
	}
	if encoding == "" {
		req.ContentLength = r.ContentLength
	} else {
		req.Header.Set("Content-Encoding", encoding)
	}
	req.Header.Set("Content-Type", r.Header.Get("Content-Type"))
	req.Header.Set("X-Relay-Token", t.Relay.Token)
	resp, err := h.peerClient(t.Relay.Fingerprint, true).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("remote upload returned %s", resp.Status)
	}
	var result struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	return result.Status, nil
}

// watchRelayTransfer polls the receiver until it answers, or, after a staged
// upload, until the receiving browser has downloaded the files.
func (h *Handler) watchRelayTransfer(id string) {
	t, ok := h.hub.GetTransfer(id)
	if !ok || t.Relay == nil {
		return
	}
	status, _ := h.hub.State(id)
	waitingForAnswer := status == "pending"
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.After(time.Hour)
	for {
		select {
		case <-deadline:
			return
		case <-ticker.C:
		}
		req, err := http.NewRequest(http.MethodGet, t.Relay.RemoteURL+"/api/relay/status/"+url.PathEscape(t.Relay.RemoteID), nil)
		if err != nil {
			return
		}
		req.Header.Set("X-Relay-Token", t.Relay.Token)
		resp, err := h.peerClient(t.Relay.Fingerprint, false).Do(req)
		if err != nil {
			continue
		}
		var state struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&state)
		resp.Body.Close()
		switch {
		case state.Status == "accepted" && waitingForAnswer:
			h.hub.SetTransferStatus(id, "accepted")
			h.hub.NotifyTransfer(id, "upload_ready")
			return
		case state.Status == "rejected":
			h.hub.SetTransferStatus(id, "rejected")
			h.hub.NotifyTransfer(id, "transfer_rejected")
			return
		case state.Status == "complete":
			h.hub.MarkDelivered(id)
			return
		}
	}
}

func relayOrigin(r *http.Request, remoteURL string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if r.Header.Get("X-Forwarded-Proto") != "" {
		scheme = r.Header.Get("X-Forwarded-Proto")
	}
	host := r.Host
	if name, port, err := net.SplitHostPort(host); err == nil && (name == "127.0.0.1" || name == "localhost" || name == "::1") {
		if u, err := url.Parse(remoteURL); err == nil {
			if ip := LocalIPTowards(u.Hostname()); ip != "" {
				host = net.JoinHostPort(ip, port)
			}
		}
	}
	return scheme + "://" + host
}

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return err == nil && ip != nil && ip.IsLoopback() && r.Header.Get("X-Forwarded-For") == ""
}

const maxMetadataBytes = 8 << 20

func validSizes(files []TransferFile) bool {
	for _, f := range files {
		if f.Size < 0 {
			return false
		}
	}
	return true
}

func sameAddress(rawURL, remoteAddr string) bool {
	u, err := url.Parse(rawURL)
	host, _, splitErr := net.SplitHostPort(remoteAddr)
	if err != nil || splitErr != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	a, b := net.ParseIP(u.Hostname()), net.ParseIP(host)
	return a != nil && b != nil && (a.Equal(b) || b.IsLoopback())
}

func (h *Handler) uploadAllowed(id string, read, expected int64) error {
	if status, _ := h.hub.State(id); status == "rejected" {
		return errors.New("cancelled by the receiver")
	}
	if read > expected {
		return errors.New("more data than announced")
	}
	return nil
}

// localOnly restricts host administration to the host's own UI.
func localOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r) {
			http.Error(w, `{"error":"only allowed on the host itself"}`, http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

// handleSaveDir reads or changes where this device's own UI saves files. Local only.
func (h *Handler) handleSaveDir(w http.ResponseWriter, r *http.Request) {
	ds, ok := h.sink.(*SwitchableDirSink)
	if !ok || !isLoopback(r) {
		http.Error(w, `{"error":"not allowed"}`, http.StatusForbidden)
		return
	}
	cfg := ds.Settings()
	if r.Method == http.MethodPost {
		var body struct {
			Dir       *string `json:"dir"`
			MediaDir  *string `json:"media_dir"`
			MediaSave *bool   `json:"media_save"`
		}
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
			return
		}
		for _, f := range []struct{ in, out *string }{{body.Dir, &cfg.Dir}, {body.MediaDir, &cfg.MediaDir}} {
			if f.in == nil {
				continue
			}
			if !filepath.IsAbs(*f.in) {
				http.Error(w, `{"error":"an absolute folder path is required"}`, http.StatusBadRequest)
				return
			}
			if err := os.MkdirAll(*f.in, 0o755); err != nil {
				http.Error(w, `{"error":"cannot create folder"}`, http.StatusBadRequest)
				return
			}
			*f.out = *f.in
		}
		if body.MediaSave != nil {
			cfg.MediaSave = *body.MediaSave
		}
		ds.Update(cfg)
		h.hub.SetReceivePath(cfg.Dir)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(cfg)
}

// ─── Download ───────────────────────────────────────────────────────────────

func (h *Handler) handleDownload(w http.ResponseWriter, r *http.Request) {
	transferID := r.PathValue("transferID")
	reqPath := r.PathValue("filePath")

	t, ok := h.hub.GetTransfer(transferID)
	if !ok {
		http.Error(w, `{"error":"transfer not found"}`, http.StatusNotFound)
		return
	}
	if t.Status != "complete" {
		http.Error(w, `{"error":"transfer not complete"}`, http.StatusConflict)
		return
	}

	if decoded, err := url.QueryUnescape(reqPath); err == nil {
		reqPath = decoded
	}

	diskPath, ok := t.FilePaths[reqPath]
	if !ok {
		diskPath, ok = t.FilePaths[sanitizeRelPath(reqPath)]
	}
	if !ok {
		http.Error(w, `{"error":"file not found"}`, http.StatusNotFound)
		return
	}

	f, err := os.Open(diskPath)
	if err != nil {
		http.Error(w, `{"error":"file read error"}`, http.StatusInternalServerError)
		return
	}
	defer f.Close()

	baseName := filepath.Base(reqPath)
	var size int64 = -1
	for _, meta := range t.Files {
		name := meta.Name
		if decoded, err := url.QueryUnescape(name); err == nil {
			name = decoded
		}
		if sanitizeRelPath(name) == sanitizeRelPath(reqPath) {
			size = meta.Size
		}
	}
	counter := &downloadCounter{ResponseWriter: w, h: h, t: t, file: sanitizeRelPath(reqPath), last: time.Now()}
	w = counter
	defer func() {
		if r.Method == http.MethodGet && counter.n >= size && size >= 0 {
			counter.report(true)
		}
	}()
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, baseName))
	w.Header().Set("Content-Type", "application/octet-stream")

	http.ServeContent(w, r, baseName, time.Time{}, f)
}

// ─── Peers ──────────────────────────────────────────────────────────────────

func (h *Handler) handlePeers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.hub.getAllPeers())
}

func (h *Handler) handleServerInfo(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.hub.ServerInfoSnapshot())
}

func (h *Handler) handleTLSToggle(w http.ResponseWriter, r *http.Request) {
	if h.restartTLS == nil {
		http.Error(w, `{"error":"restart not supported"}`, http.StatusNotImplemented)
		return
	}
	var body struct {
		TLSEnabled bool `json:"tls_enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if err := h.restartTLS(body.TLSEnabled); err != nil {
		http.Error(w, `{"error":"restart failed"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (h *Handler) handleServerSettings(w http.ResponseWriter, r *http.Request) {
	if h.restartServer == nil {
		http.Error(w, `{"error":"restart not supported"}`, http.StatusNotImplemented)
		return
	}
	var body RestartOptions
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if err := h.restartServer(body); err != nil {
		http.Error(w, `{"error":"restart failed"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (h *Handler) handleApps(w http.ResponseWriter, _ *http.Request) {
	apps, err := ListApps()
	if err != nil {
		h.logger.Error("list apps failed", "error", err)
		http.Error(w, `{"error":"list failed"}`, http.StatusInternalServerError)
		return
	}
	h.appsMu.Lock()
	if h.apps == nil {
		h.apps = make(map[string]AppInfo)
	}
	h.apps = make(map[string]AppInfo, len(apps))
	resp := make([]AppInfo, 0, len(apps))
	for _, a := range apps {
		if a.ID == "" {
			a.ID = AppID(a.Path)
		}
		h.apps[a.ID] = a
		a.DownloadURL = "/api/apps/download/" + a.ID
		resp = append(resp, a)
	}
	h.appsMu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Handler) handleAppDownload(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("appID")
	if appID == "" {
		http.Error(w, `{"error":"app id required"}`, http.StatusBadRequest)
		return
	}
	h.appsMu.Lock()
	app, ok := h.apps[appID]
	h.appsMu.Unlock()
	if !ok || app.Path == "" {
		http.Error(w, `{"error":"app not found"}`, http.StatusNotFound)
		return
	}
	if app.IsDir {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, app.FileName))
		if err := ZipDir(w, app.Path); err != nil {
			h.logger.Error("zip app failed", "error", err)
		}
		return
	}
	f, err := os.Open(app.Path)
	if err != nil {
		http.Error(w, `{"error":"open failed"}`, http.StatusInternalServerError)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, app.FileName))
	http.ServeContent(w, r, app.FileName, time.Time{}, f)
}

func (h *Handler) handleTunnelClose(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("clientID")
	if id == "" {
		http.Error(w, `{"error":"client id required"}`, http.StatusBadRequest)
		return
	}
	if h.hub == nil {
		http.Error(w, `{"error":"no hub"}`, http.StatusInternalServerError)
		return
	}
	if err := h.hub.CloseClient(id); err != nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (h *Handler) handleTunnelBlock(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("clientID")
	if id == "" {
		http.Error(w, `{"error":"client id required"}`, http.StatusBadRequest)
		return
	}
	if h.hub == nil {
		http.Error(w, `{"error":"no hub"}`, http.StatusInternalServerError)
		return
	}
	if err := h.hub.BlockClient(id); err != nil {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// partFullFileName extracts the filename from a multipart part's
// Content-Disposition header WITHOUT calling filepath.Base(), preserving
// the full relative path (e.g. "folder/sub/file.txt").
// Go's Part.FileName() strips directories, which breaks folder transfers.
func partFullFileName(p *multipart.Part) string {
	cd := p.Header.Get("Content-Disposition")
	if cd == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(cd)
	if err != nil {
		return ""
	}
	return params["filename"]
}

func sanitizeRelPath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	parts := strings.Split(name, "/")
	var clean []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == ".." {
			continue
		}
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return "unnamed"
	}
	return filepath.Join(clean...)
}

// downloadCounter reports how much of a staged file a browser has been sent.
type downloadCounter struct {
	http.ResponseWriter
	h    *Handler
	t    *WebTransfer
	file string
	n    int64
	last time.Time
}

func (c *downloadCounter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.n += int64(n)
	if time.Since(c.last) > 200*time.Millisecond {
		c.report(false)
	}
	return n, err
}

func (c *downloadCounter) report(done bool) {
	c.last = time.Now()
	hub := c.h.hub
	hub.transferMu.Lock()
	if c.t.served == nil {
		c.t.served = make(map[string]int64)
	}
	c.t.served[c.file] = max(c.t.served[c.file], c.n)
	var sent int64
	for _, v := range c.t.served {
		sent += v
	}
	all := done && len(c.t.served) >= len(c.t.FilePaths) && sent >= c.t.TotalSize()
	delivered := c.t.Delivered
	hub.transferMu.Unlock()
	if delivered {
		return
	}
	hub.BroadcastProgress(c.t.ID, sent, c.t.TotalSize())
	c.h.sendRelayProgress(c.t, sent, c.t.TotalSize())
	if all {
		hub.send(c.t.ToID, "transfer_saved", map[string]string{"id": c.t.ID})
		hub.MarkDelivered(c.t.ID)
	}
}
