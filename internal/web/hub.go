package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// ─── WebSocket message protocol ─────────────────────────────────────────────

type WSMessage struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

type WelcomeData struct {
	SessionID  string `json:"session_id"`
	ServerName string `json:"server_name"`
	TunnelURL  string `json:"tunnel_url"`
}

type PeerInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	Kind   string `json:"kind"` // "sparkx" or "web"
	Online bool   `json:"online"`
	Tunnel bool   `json:"tunnel,omitempty"`
}

type TransferRequestData struct {
	ID         string         `json:"id"`
	FromID     string         `json:"from_id"`
	FromName   string         `json:"from_name"`
	Files      []TransferFile `json:"files"`
	FolderName string         `json:"folder_name,omitempty"`
	Text       string         `json:"text,omitempty"`
}

type TransferFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
}

type TransferProgressData struct {
	ID         string  `json:"id"`
	Percent    float64 `json:"percent"`
	BytesSent  int64   `json:"bytes_sent"`
	BytesTotal int64   `json:"bytes_total"`
}

type TransferCompleteData struct {
	ID    string             `json:"id"`
	Files []TransferFileLink `json:"files"`
}

type TransferTextData struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type TransferFileLink struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

// TransferSettings holds per-transfer options chosen by the sender.
type TransferSettings struct {
	Compression bool `json:"compression"`
	ChunkSizeMB int  `json:"chunk_size_mb"`
	E2E         bool `json:"e2e"`
}

// ─── WebTransfer tracks a web-based transfer ────────────────────────────────

type WebTransfer struct {
	ID         string
	FromID     string
	FromName   string
	ToID       string
	Files      []TransferFile
	FolderName string
	FilePaths  map[string]string // key = sanitized relative path, value = disk path
	Compressed map[string]bool   // key = sanitized relative path, true if gzip-compressed on disk
	Text       string
	Status     string // pending, accepted, uploading, complete, rejected
	Settings   TransferSettings
	CreatedAt  time.Time
}

// TotalSize returns the sum of all file sizes.
func (t *WebTransfer) TotalSize() int64 {
	var total int64
	for _, f := range t.Files {
		total += f.Size
	}
	return total
}

// ─── Client represents a single WebSocket connection ────────────────────────

type Client struct {
	ID        string
	Name      string
	IP        string
	Tunnel    bool
	hub       *Hub
	conn      *websocket.Conn
	send      chan []byte
	done      chan struct{}
	createdAt time.Time
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()
	c.conn.SetReadLimit(512 << 10)
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})
	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		c.hub.incoming <- &clientMessage{client: c, data: message}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *Client) sendJSON(msg WSMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case c.send <- data:
	default:
	}
}

type clientMessage struct {
	client *Client
	data   []byte
}

// ─── Hub ────────────────────────────────────────────────────────────────────

type ServerInfoData struct {
	DeviceName   string `json:"device_name"`
	Version      string `json:"version"`
	Fingerprint  string `json:"fingerprint"`
	TLSEnabled   bool   `json:"tls_enabled"`
	QUICEnabled  bool   `json:"quic_enabled"`
	Port         int    `json:"port"`
	ReceivePath  string `json:"receive_path,omitempty"` // where server saves received files
	DiscoveryTimeoutSec int `json:"discovery_timeout_sec"`
}

type Hub struct {
	mu         sync.RWMutex
	clients    map[string]*Client
	register   chan *Client
	unregister chan *Client
	incoming   chan *clientMessage
	logger     *slog.Logger
	blocked    map[string]bool

	transferMu sync.RWMutex
	transfers  map[string]*WebTransfer

	serverName string
	tunnelURL  string
	getPeers   func() []PeerInfo
	ServerInfo ServerInfoData
}

func NewHub(logger *slog.Logger, serverName, tunnelURL string, getPeers func() []PeerInfo) *Hub {
	return &Hub{
		clients:    make(map[string]*Client),
		register:   make(chan *Client, 16),
		unregister: make(chan *Client, 16),
		incoming:   make(chan *clientMessage, 256),
		logger:     logger,
		blocked:    make(map[string]bool),
		transfers:  make(map[string]*WebTransfer),
		serverName: serverName,
		tunnelURL:  tunnelURL,
		getPeers:   getPeers,
	}
}

// ServerInfoSnapshot returns a best-effort server info payload with fallbacks.
func (h *Hub) ServerInfoSnapshot() ServerInfoData {
	h.mu.RLock()
	info := h.ServerInfo
	tunnelURL := h.tunnelURL
	serverName := h.serverName
	h.mu.RUnlock()

	if info.DeviceName == "" {
		info.DeviceName = serverName
	}
	if info.TLSEnabled == false && info.Port == 0 && tunnelURL != "" {
		if u, err := url.Parse(tunnelURL); err == nil {
			info.TLSEnabled = u.Scheme == "https"
			if p := u.Port(); p != "" {
				if v, err := strconv.Atoi(p); err == nil {
					info.Port = v
				}
			}
		}
	}
	return info
}

// SetReceivePath updates the server info receive path (e.g. when user picks folder in GUI).
func (h *Hub) SetReceivePath(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ServerInfo.ReceivePath = path
}

func (h *Hub) Run() {
	peerTicker := time.NewTicker(3 * time.Second)
	defer peerTicker.Stop()

	for {
		select {
		case client := <-h.register:
			h.mu.Lock()
			if h.blocked[client.ID] || h.blocked[client.IP] {
				h.mu.Unlock()
				client.conn.Close()
				continue
			}
			h.clients[client.ID] = client
			h.mu.Unlock()

			h.logger.Info("web client connected", "id", client.ID, "ip", client.IP)

			welcome, _ := json.Marshal(WelcomeData{
				SessionID:  client.ID,
				ServerName: h.serverName,
				TunnelURL:  h.tunnelURL,
			})
			client.sendJSON(WSMessage{Type: "welcome", Data: welcome})
			h.broadcastPeers()

		case client := <-h.unregister:
			h.mu.Lock()
			if _, ok := h.clients[client.ID]; ok {
				delete(h.clients, client.ID)
				close(client.send)
			}
			h.mu.Unlock()
			h.logger.Info("web client disconnected", "id", client.ID)
			h.broadcastPeers()

		case msg := <-h.incoming:
			h.handleMessage(msg)

		case <-peerTicker.C:
			h.broadcastPeers()
		}
	}
}

func (h *Hub) CloseClient(id string) error {
	h.mu.RLock()
	c, ok := h.clients[id]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("not found")
	}
	close(c.done)
	return nil
}

func (h *Hub) BlockClient(id string) error {
	h.mu.RLock()
	c, ok := h.clients[id]
	h.mu.RUnlock()
	if !ok {
		return fmt.Errorf("not found")
	}
	h.mu.Lock()
	h.blocked[id] = true
	if c.IP != "" {
		h.blocked[c.IP] = true
	}
	h.mu.Unlock()
	close(c.done)
	return nil
}

func (h *Hub) handleMessage(msg *clientMessage) {
	var wsMsg WSMessage
	if err := json.Unmarshal(msg.data, &wsMsg); err != nil {
		return
	}

	switch wsMsg.Type {
	case "set_name":
		var d struct{ Name string `json:"name"` }
		_ = json.Unmarshal(wsMsg.Data, &d)
		if d.Name != "" {
			msg.client.Name = d.Name
			h.broadcastPeers()
		}

	case "accept_transfer":
		var d struct{ ID string `json:"id"` }
		_ = json.Unmarshal(wsMsg.Data, &d)
		h.acceptTransfer(d.ID)

	case "reject_transfer":
		var d struct{ ID string `json:"id"` }
		_ = json.Unmarshal(wsMsg.Data, &d)
		h.rejectTransfer(d.ID)
	}
}

func (h *Hub) broadcastPeers() {
	peers := h.getAllPeers()
	data, _ := json.Marshal(peers)
	msg := WSMessage{Type: "peers", Data: data}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.clients {
		c.sendJSON(msg)
	}
}

func (h *Hub) getAllPeers() []PeerInfo {
	var peers []PeerInfo
	if h.getPeers != nil {
		peers = append(peers, h.getPeers()...)
	}
	h.mu.RLock()
	for _, c := range h.clients {
		peers = append(peers, PeerInfo{
			ID: c.ID, Name: c.Name, IP: c.IP,
			Port: 0, Kind: "web", Online: true, Tunnel: c.Tunnel,
		})
	}
	h.mu.RUnlock()
	return peers
}

func (h *Hub) GetClient(id string) (*Client, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	c, ok := h.clients[id]
	return c, ok
}

// ─── Transfer lifecycle ─────────────────────────────────────────────────────

// CreateTransfer stores a metadata-only transfer and notifies the receiver.
// Files are NOT uploaded yet — that happens after acceptance.
func (h *Hub) CreateTransfer(t *WebTransfer) {
	h.transferMu.Lock()
	h.transfers[t.ID] = t
	h.transferMu.Unlock()

	h.mu.RLock()
	target, ok := h.clients[t.ToID]
	h.mu.RUnlock()

	if ok {
		reqData, _ := json.Marshal(TransferRequestData{
			ID: t.ID, FromID: t.FromID, FromName: t.FromName,
			Files: t.Files, FolderName: t.FolderName, Text: t.Text,
		})
		target.sendJSON(WSMessage{Type: "transfer_request", Data: reqData})
	}
}

func (h *Hub) GetTransfer(id string) (*WebTransfer, bool) {
	h.transferMu.RLock()
	defer h.transferMu.RUnlock()
	t, ok := h.transfers[id]
	return t, ok
}

func (h *Hub) SetTransferStatus(id, status string) {
	h.transferMu.Lock()
	defer h.transferMu.Unlock()
	if t, ok := h.transfers[id]; ok {
		t.Status = status
	}
}

func (h *Hub) SetTransferFilePaths(id string, paths map[string]string) {
	h.transferMu.Lock()
	defer h.transferMu.Unlock()
	if t, ok := h.transfers[id]; ok {
		t.FilePaths = paths
	}
}

func (h *Hub) SetTransferCompressed(id string, compressed map[string]bool) {
	h.transferMu.Lock()
	defer h.transferMu.Unlock()
	if t, ok := h.transfers[id]; ok {
		t.Compressed = compressed
	}
}

// acceptTransfer: receiver accepted → tell sender to start uploading.
func (h *Hub) acceptTransfer(transferID string) {
	h.transferMu.Lock()
	t, ok := h.transfers[transferID]
	if !ok {
		h.transferMu.Unlock()
		return
	}
	t.Status = "accepted"
	h.transferMu.Unlock()

	// Text-only transfer: deliver immediately, no upload.
	if t.Text != "" && len(t.Files) == 0 {
		h.SetTransferStatus(transferID, "complete")
		textData, _ := json.Marshal(TransferTextData{ID: transferID, Text: t.Text})
		deliveredData, _ := json.Marshal(map[string]string{"id": transferID})

		h.mu.RLock()
		defer h.mu.RUnlock()
		if c, ok := h.clients[t.ToID]; ok {
			c.sendJSON(WSMessage{Type: "transfer_text", Data: textData})
		}
		if c, ok := h.clients[t.FromID]; ok {
			c.sendJSON(WSMessage{Type: "transfer_delivered", Data: deliveredData})
		}
		return
	}

	// Tell the SENDER to begin uploading.
	h.mu.RLock()
	sender, senderOK := h.clients[t.FromID]
	h.mu.RUnlock()

	d, _ := json.Marshal(map[string]string{"id": transferID})
	if senderOK {
		sender.sendJSON(WSMessage{Type: "upload_ready", Data: d})
	}

	// Tell the RECEIVER it's now waiting for data.
	h.mu.RLock()
	receiver, receiverOK := h.clients[t.ToID]
	h.mu.RUnlock()
	if receiverOK {
		receiver.sendJSON(WSMessage{Type: "transfer_accepted", Data: d})
	}
}

func (h *Hub) rejectTransfer(transferID string) {
	h.transferMu.Lock()
	t, ok := h.transfers[transferID]
	if !ok {
		h.transferMu.Unlock()
		return
	}
	t.Status = "rejected"
	h.transferMu.Unlock()

	h.mu.RLock()
	sender, senderOK := h.clients[t.FromID]
	h.mu.RUnlock()
	if senderOK {
		d, _ := json.Marshal(map[string]string{"id": transferID})
		sender.sendJSON(WSMessage{Type: "transfer_rejected", Data: d})
	}
}

// BroadcastProgress sends progress to BOTH sender and receiver.
func (h *Hub) BroadcastProgress(transferID string, bytesSent, bytesTotal int64) {
	t, ok := h.GetTransfer(transferID)
	if !ok {
		return
	}
	var pct float64
	if bytesTotal > 0 {
		pct = float64(bytesSent) / float64(bytesTotal) * 100
	}

	d, _ := json.Marshal(TransferProgressData{
		ID: transferID, Percent: pct,
		BytesSent: bytesSent, BytesTotal: bytesTotal,
	})
	msg := WSMessage{Type: "transfer_progress", Data: d}

	h.mu.RLock()
	defer h.mu.RUnlock()
	if c, ok := h.clients[t.FromID]; ok {
		c.sendJSON(msg)
	}
	if c, ok := h.clients[t.ToID]; ok {
		c.sendJSON(msg)
	}
}

// CompleteTransfer sends download links to receiver and "delivered" to sender.
func (h *Hub) CompleteTransfer(transferID string) {
	t, ok := h.GetTransfer(transferID)
	if !ok {
		return
	}
	h.SetTransferStatus(transferID, "complete")

	var links []TransferFileLink
	for relPath := range t.FilePaths {
		var size int64
		for _, f := range t.Files {
			metaName := sanitizeRelPath(f.Name)
			if decoded, err := url.QueryUnescape(metaName); err == nil {
				metaName = sanitizeRelPath(decoded)
			}
			if metaName == relPath {
				size = f.Size
				break
			}
		}
		encodedPath := url.PathEscape(relPath)
		encodedPath = strings.ReplaceAll(encodedPath, "%2F", "/")
		links = append(links, TransferFileLink{
			Name: relPath, Size: size,
			URL:  "/api/download/" + transferID + "/" + encodedPath,
		})
	}

	completeData, _ := json.Marshal(TransferCompleteData{ID: transferID, Files: links})
	deliveredData, _ := json.Marshal(map[string]string{"id": transferID})

	h.mu.RLock()
	defer h.mu.RUnlock()
	if c, ok := h.clients[t.ToID]; ok {
		c.sendJSON(WSMessage{Type: "transfer_complete", Data: completeData})
	}
	if c, ok := h.clients[t.FromID]; ok {
		c.sendJSON(WSMessage{Type: "transfer_delivered", Data: deliveredData})
	}
}

func (h *Hub) Broadcast(msg WSMessage) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.clients {
		c.sendJSON(msg)
	}
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var adjectives = []string{
	"Swift", "Bright", "Silent", "Cosmic", "Neon",
	"Turbo", "Mystic", "Solar", "Cyber", "Nova",
	"Lunar", "Pixel", "Storm", "Blaze", "Frost",
	"Zen", "Echo", "Dash", "Pulse", "Spark",
	"Shadow", "Crystal", "Thunder", "Velvet", "Iron",
	"Golden", "Arctic", "Amber", "Ruby", "Jade",
}

var animals = []string{
	"Fox", "Hawk", "Wolf", "Panda", "Tiger",
	"Eagle", "Otter", "Lynx", "Raven", "Falcon",
	"Bear", "Cobra", "Dolphin", "Jaguar", "Phoenix",
	"Owl", "Shark", "Viper", "Crane", "Bison",
	"Koala", "Mantis", "Panther", "Gecko", "Heron",
	"Moose", "Osprey", "Badger", "Coyote", "Drake",
}

func RandomName() string {
	ab := make([]byte, 2)
	_, _ = rand.Read(ab)
	adj := adjectives[int(ab[0])%len(adjectives)]
	ani := animals[int(ab[1])%len(animals)]
	return adj + " " + ani
}
