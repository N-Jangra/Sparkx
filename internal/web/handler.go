package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/estra/sparkx/internal/transfer"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  65536,
	WriteBufferSize: 65536,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type Handler struct {
	hub        *Hub
	logger     *slog.Logger
	mu         sync.RWMutex
	receiveDir string // base directory for received uploads; empty means use default
}

func NewHandler(hub *Hub, logger *slog.Logger, receiveDir string) *Handler {
	return &Handler{hub: hub, logger: logger, receiveDir: receiveDir}
}

// SetReceiveDir sets the directory where received files are saved.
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
	mux.HandleFunc("GET /api/download/{transferID}/{filePath...}", h.handleDownload)
	mux.HandleFunc("GET /api/peers", h.handlePeers)
	mux.HandleFunc("GET /api/server-info", h.handleServerInfo)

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

	client := &Client{
		ID:        randomID(),
		Name:      RandomName(),
		IP:        clientIP,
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
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if len(body.Files) == 0 && body.Text == "" {
		http.Error(w, `{"error":"files or text required"}`, http.StatusBadRequest)
		return
	}

	chunkMB := 2
	if v := r.Header.Get("X-Chunk-Size"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 16 {
			chunkMB = n
		}
	}
	settings := TransferSettings{
		Compression: r.Header.Get("X-Compression") == "1",
		ChunkSizeMB: chunkMB,
		E2E:         r.Header.Get("X-E2E") == "1",
	}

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

	h.hub.CreateTransfer(transfer)
	h.logger.Info("transfer requested", "id", transferID, "from", senderName, "to", peerID, "files", len(body.Files))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"id":     transferID,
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

	h.hub.SetTransferStatus(transferID, "uploading")

	reader, err := r.MultipartReader()
	if err != nil {
		h.logger.Error("multipart reader error", "error", err)
		http.Error(w, `{"error":"expected multipart form"}`, http.StatusBadRequest)
		return
	}

	dir := filepath.Join(h.webTransferBaseDir(), transferID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, `{"error":"storage error"}`, http.StatusInternalServerError)
		return
	}

	totalExpected := t.TotalSize()
	var totalRead int64
	filePaths := make(map[string]string)
	compressed := make(map[string]bool)
	lastBroadcast := time.Now()

	bufSize := t.Settings.ChunkSizeMB * 1024 * 1024
	if bufSize < 256*1024 {
		bufSize = 256 * 1024
	}
	if bufSize > 16*1024*1024 {
		bufSize = 16 * 1024 * 1024
	}

	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			h.logger.Error("multipart read error", "error", err)
			break
		}

		filename := partFullFileName(part)
		if filename == "" {
			filename = part.FileName()
		}
		if filename == "" {
			part.Close()
			continue
		}
		if decoded, err := url.QueryUnescape(filename); err == nil {
			filename = decoded
		}

		safeName := sanitizeRelPath(filename)
		shouldCompress := t.Settings.Compression && transfer.ShouldCompress(safeName)

		destPath := filepath.Join(dir, safeName)
		if shouldCompress {
			destPath += ".gz"
		}
		if subDir := filepath.Dir(destPath); subDir != dir {
			_ = os.MkdirAll(subDir, 0700)
		}
		dest, err := os.Create(destPath)
		if err != nil {
			h.logger.Error("file create error", "file", filename, "error", err)
			part.Close()
			continue
		}

		var diskWriter io.Writer
		bw := bufio.NewWriterSize(dest, bufSize)
		diskWriter = bw

		var gz io.WriteCloser
		if shouldCompress {
			gz, _ = transfer.CompressStream(bw)
			diskWriter = gz
		}

		buf := make([]byte, bufSize)
		for {
			n, readErr := part.Read(buf)
			if n > 0 {
				if _, wErr := diskWriter.Write(buf[:n]); wErr != nil {
					h.logger.Error("file write error", "error", wErr)
					break
				}
				totalRead += int64(n)

				if time.Since(lastBroadcast) > 200*time.Millisecond {
					h.hub.BroadcastProgress(transferID, totalRead, totalExpected)
					lastBroadcast = time.Now()
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				h.logger.Error("part read error", "error", readErr)
				break
			}
		}

		if gz != nil {
			gz.Close()
		}
		bw.Flush()
		dest.Close()
		part.Close()
		filePaths[safeName] = destPath
		if shouldCompress {
			compressed[safeName] = true
		}
	}

	if totalRead == 0 || len(filePaths) == 0 {
		h.logger.Error("upload received 0 bytes", "id", transferID)
		h.hub.SetTransferStatus(transferID, "failed")
		http.Error(w, `{"error":"no file data received"}`, http.StatusBadRequest)
		return
	}

	h.hub.BroadcastProgress(transferID, totalExpected, totalExpected)

	h.hub.SetTransferFilePaths(transferID, filePaths)
	h.hub.SetTransferCompressed(transferID, compressed)
	h.hub.CompleteTransfer(transferID)

	h.logger.Info("upload complete", "id", transferID, "bytes", totalRead, "files", len(filePaths),
		"compression", t.Settings.Compression, "chunkMB", t.Settings.ChunkSizeMB)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "complete"})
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
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, baseName))
	w.Header().Set("Content-Type", "application/octet-stream")

	isCompressed := t.Compressed[reqPath] || t.Compressed[sanitizeRelPath(reqPath)]
	if isCompressed {
		gz, gzErr := transfer.DecompressStream(f)
		if gzErr != nil {
			http.Error(w, `{"error":"decompress error"}`, http.StatusInternalServerError)
			return
		}
		defer gz.Close()
		w.WriteHeader(http.StatusOK)
		io.Copy(w, gz)
		return
	}

	http.ServeContent(w, r, baseName, time.Time{}, f)
}

// ─── Peers ──────────────────────────────────────────────────────────────────

func (h *Handler) handlePeers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.hub.getAllPeers())
}

func (h *Handler) handleServerInfo(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.hub.ServerInfo)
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
