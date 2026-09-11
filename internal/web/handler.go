package web

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type Handler struct {
	hub    *Hub
	logger *slog.Logger
}

func NewHandler(hub *Hub, logger *slog.Logger) *Handler {
	return &Handler{hub: hub, logger: logger}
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
	mux.HandleFunc("GET /api/download/{transferID}/{fileName}", h.handleDownload)
	mux.HandleFunc("GET /api/peers", h.handlePeers)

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
		Name:      "Browser (" + clientIP + ")",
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
		Files []TransferFile `json:"files"`
		Text  string         `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if len(body.Files) == 0 && body.Text == "" {
		http.Error(w, `{"error":"files or text required"}`, http.StatusBadRequest)
		return
	}

	transferID := randomID()
	transfer := &WebTransfer{
		ID:        transferID,
		FromID:    senderID,
		FromName:  senderName,
		ToID:      peerID,
		Files:     body.Files,
		Text:      body.Text,
		Status:    "pending",
		CreatedAt: time.Now(),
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

	dir := filepath.Join(webTransferDir(), transferID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, `{"error":"storage error"}`, http.StatusInternalServerError)
		return
	}

	totalExpected := t.TotalSize()
	var totalRead int64
	filePaths := make(map[string]string)
	lastBroadcast := time.Now()

	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			h.logger.Error("multipart read error", "error", err)
			break
		}

		filename := part.FileName()
		if filename == "" {
			part.Close()
			continue
		}

		destPath := filepath.Join(dir, filepath.Base(filename))
		dest, err := os.Create(destPath)
		if err != nil {
			h.logger.Error("file create error", "file", filename, "error", err)
			part.Close()
			continue
		}

		buf := make([]byte, 64*1024) // 64KB read chunks
		for {
			n, readErr := part.Read(buf)
			if n > 0 {
				if _, wErr := dest.Write(buf[:n]); wErr != nil {
					h.logger.Error("file write error", "error", wErr)
					break
				}
				totalRead += int64(n)

				// Broadcast progress at most every 150ms.
				if time.Since(lastBroadcast) > 150*time.Millisecond {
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

		dest.Close()
		part.Close()
		filePaths[filename] = destPath
	}

	if totalRead == 0 || len(filePaths) == 0 {
		h.logger.Error("upload received 0 bytes", "id", transferID)
		h.hub.SetTransferStatus(transferID, "failed")
		http.Error(w, `{"error":"no file data received"}`, http.StatusBadRequest)
		return
	}

	// Final 100% broadcast.
	h.hub.BroadcastProgress(transferID, totalExpected, totalExpected)

	h.hub.SetTransferFilePaths(transferID, filePaths)
	h.hub.CompleteTransfer(transferID)

	h.logger.Info("upload complete", "id", transferID, "bytes", totalRead, "files", len(filePaths))

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "complete"})
}

// ─── Download ───────────────────────────────────────────────────────────────

func (h *Handler) handleDownload(w http.ResponseWriter, r *http.Request) {
	transferID := r.PathValue("transferID")
	fileName := r.PathValue("fileName")

	t, ok := h.hub.GetTransfer(transferID)
	if !ok {
		http.Error(w, `{"error":"transfer not found"}`, http.StatusNotFound)
		return
	}
	if t.Status != "complete" {
		http.Error(w, `{"error":"transfer not complete"}`, http.StatusConflict)
		return
	}

	filePath, ok := t.FilePaths[fileName]
	if !ok {
		http.Error(w, `{"error":"file not found"}`, http.StatusNotFound)
		return
	}

	f, err := os.Open(filePath)
	if err != nil {
		http.Error(w, `{"error":"file read error"}`, http.StatusInternalServerError)
		return
	}
	defer f.Close()

	stat, _ := f.Stat()
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", stat.Size()))
	_, _ = io.Copy(w, f)
}

// ─── Peers ──────────────────────────────────────────────────────────────────

func (h *Handler) handlePeers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.hub.getAllPeers())
}

func webTransferDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/sparkx-web-transfers"
	}
	return filepath.Join(home, ".sparkx", "web-transfers")
}
