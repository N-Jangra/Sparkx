package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/estra/sparkx/internal/identity"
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
	SaveDir    string `json:"save_dir,omitempty"` // set when this client is the server's own device
}

type PeerInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Port   int    `json:"port"`
	URL    string `json:"url,omitempty"`
	Kind   string `json:"kind"` // "sparkx" or "web"
	Online bool   `json:"online"`
	Tunnel bool   `json:"tunnel,omitempty"`
	// Identity of a SparkX device: its key, the code to compare and whether
	// the user trusts it.
	Fingerprint string `json:"fingerprint,omitempty"`
	Code        string `json:"code,omitempty"`
	Trust       string `json:"trust,omitempty"`
	Address     string `json:"address,omitempty"` // set when added by hand
}

type TransferRequestData struct {
	ID         string         `json:"id"`
	FromID     string         `json:"from_id"`
	FromName   string         `json:"from_name"`
	Files      []TransferFile `json:"files"`
	FolderName string         `json:"folder_name,omitempty"`
	Text       string         `json:"text,omitempty"`
	// Set for transfers from another SparkX device.
	Device      string `json:"device,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Code        string `json:"code,omitempty"`
	Trust       string `json:"trust,omitempty"`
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
	// SavedTo is set when the files are already at their final destination.
	SavedTo string `json:"saved_to,omitempty"`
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
}

// ─── WebTransfer tracks a web-based transfer ────────────────────────────────

type WebTransfer struct {
	ID               string
	FromID           string
	FromName         string
	ToID             string
	Files            []TransferFile
	FolderName       string
	FilePaths        map[string]string // key = sanitized relative path, value = disk path
	Text             string
	Status           string // pending, accepted, uploading, complete, rejected
	Settings         TransferSettings
	CreatedAt        time.Time
	Relay            *RelayTransfer
	RelayToken       string
	RelayProgressURL string
	// The sending SparkX device: its name and proven key fingerprint.
	FromDevice      string
	FromFingerprint string

	// Guarded by Hub.transferMu.
	Delivered bool             // the receiving device really has every file
	Received  int64            // bytes the receiving side has written so far
	served    map[string]int64 // bytes sent to a downloading browser, per file
}

// RelayTransfer describes the server-to-server leg of a transfer.
// It is kept private to the web package and never exposed to browsers.
type RelayTransfer struct {
	RemoteID    string
	RemoteURL   string
	Token       string
	ProgressURL string
	Fingerprint string // the receiver's key, which every request must show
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
	Local     bool // connected from the machine running this server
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
	DeviceName          string `json:"device_name"`
	Version             string `json:"version"`
	Fingerprint         string `json:"fingerprint"`
	DeviceCode          string `json:"device_code,omitempty"`
	TLSEnabled          bool   `json:"tls_enabled"`
	Port                int    `json:"port"`
	ReceivePath         string `json:"receive_path,omitempty"` // where server saves received files
	DiscoveryTimeoutSec int    `json:"discovery_timeout_sec"`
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
	// TunnelURLFunc, when set, re-reads the address as networks change.
	TunnelURLFunc func() string
	getPeers      func() []PeerInfo
	ServerInfo    ServerInfoData
	// Trust holds the devices the user has verified.
	Trust *identity.Store
	// hasSink reports whether local clients get files written straight to disk.
	hasSink bool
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

// TunnelURL is the address other devices can use to open this one.
func (h *Hub) TunnelURL() string {
	if h.TunnelURLFunc != nil {
		return h.TunnelURLFunc()
	}
	return h.tunnelURL
}

// ServerInfoSnapshot returns a best-effort server info payload with fallbacks.
func (h *Hub) ServerInfoSnapshot() ServerInfoData {
	h.mu.RLock()
	info := h.ServerInfo
	serverName := h.serverName
	h.mu.RUnlock()
	tunnelURL := h.TunnelURL()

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
	address := h.TunnelURL()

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
				TunnelURL:  h.TunnelURL(),
				SaveDir:    h.saveDirFor(client),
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
			if now := h.TunnelURL(); now != address {
				address = now
				h.broadcastAddress(now)
			}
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
		var d struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(wsMsg.Data, &d)
		if d.Name != "" {
			msg.client.Name = d.Name
			h.broadcastPeers()
		}

	case "accept_transfer":
		var d struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(wsMsg.Data, &d)
		if h.isReceiver(msg.client, d.ID) {
			h.acceptTransfer(d.ID)
		}

	case "reject_transfer":
		var d struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(wsMsg.Data, &d)
		if h.isReceiver(msg.client, d.ID) {
			h.rejectTransfer(d.ID)
		}
	}
}

// broadcastAddress tells open pages that the network changed.
func (h *Hub) broadcastAddress(url string) {
	data, _ := json.Marshal(url)
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.clients {
		c.sendJSON(WSMessage{Type: "address", Data: data})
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
		for _, p := range h.getPeers() {
			if p.Fingerprint != "" && h.Trust != nil {
				p.Code = identity.Code(p.Fingerprint)
				p.Trust = h.Trust.Status(p.Fingerprint, p.Name)
			}
			peers = append(peers, p)
		}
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

// FindPeer returns a discovered SparkX peer by its stable device ID.
func (h *Hub) FindPeer(id string) (PeerInfo, bool) {
	for _, p := range h.getAllPeers() {
		if p.ID == id {
			return p, true
		}
	}
	return PeerInfo{}, false
}

// LocalClient returns a UI running on this device, if one is open.
func (h *Hub) LocalClient() (*Client, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.clients {
		if c.Local {
			return c, true
		}
	}
	return nil, false
}

// FirstWebClient prefers this device's own UI over remote browsers.
func (h *Hub) FirstWebClient() (*Client, bool) {
	if c, ok := h.LocalClient(); ok {
		return c, true
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.clients {
		return c, true
	}
	return nil, false
}

func (h *Hub) saveDirFor(c *Client) string {
	if !c.Local || !h.hasSink {
		return ""
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.ServerInfo.ReceivePath
}

func (h *Hub) send(clientID, kind string, data any) {
	d, _ := json.Marshal(data)
	h.mu.RLock()
	defer h.mu.RUnlock()
	if c, ok := h.clients[clientID]; ok {
		c.sendJSON(WSMessage{Type: kind, Data: d})
	}
}

// MarkDelivered records that the receiver has the files and tells both ends.
func (h *Hub) MarkDelivered(transferID string) {
	h.transferMu.Lock()
	t, ok := h.transfers[transferID]
	if !ok || t.Delivered {
		h.transferMu.Unlock()
		return
	}
	t.Delivered = true
	t.Status = "complete"
	h.transferMu.Unlock()
	h.send(t.FromID, "transfer_delivered", map[string]string{"id": transferID})
}

// State returns a consistent view of a transfer for the sending side.
func (h *Hub) State(transferID string) (status string, received int64) {
	h.transferMu.RLock()
	defer h.transferMu.RUnlock()
	t, ok := h.transfers[transferID]
	if !ok {
		return "", 0
	}
	if t.Status == "complete" && !t.Delivered {
		return "staged", t.Received
	}
	return t.Status, t.Received
}

// Fail marks a transfer as failed and tells both ends.
func (h *Hub) Fail(transferID string) {
	h.SetTransferStatus(transferID, "failed")
	t, ok := h.GetTransfer(transferID)
	if !ok {
		return
	}
	for _, id := range []string{t.FromID, t.ToID} {
		h.send(id, "transfer_failed", map[string]string{"id": transferID})
	}
}

func (h *Hub) NotifyTransfer(transferID, kind string) {
	t, ok := h.GetTransfer(transferID)
	if !ok {
		return
	}
	d, _ := json.Marshal(map[string]string{"id": transferID})
	h.mu.RLock()
	defer h.mu.RUnlock()
	if c, ok := h.clients[t.FromID]; ok {
		c.sendJSON(WSMessage{Type: kind, Data: d})
	}
}

func (h *Hub) NotifyProgress(transferID string, bytesSent, bytesTotal int64) {
	t, ok := h.GetTransfer(transferID)
	if !ok {
		return
	}
	pct := float64(0)
	if bytesTotal > 0 {
		pct = float64(bytesSent) / float64(bytesTotal) * 100
	}
	d, _ := json.Marshal(TransferProgressData{ID: transferID, Percent: pct, BytesSent: bytesSent, BytesTotal: bytesTotal})
	h.mu.RLock()
	defer h.mu.RUnlock()
	if c, ok := h.clients[t.FromID]; ok {
		c.sendJSON(WSMessage{Type: "transfer_progress", Data: d})
	}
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
		request := TransferRequestData{
			ID: t.ID, FromID: t.FromID, FromName: t.FromName,
			Files: t.Files, FolderName: t.FolderName, Text: t.Text,
		}
		if t.FromFingerprint != "" && h.Trust != nil {
			request.Device, request.Fingerprint = t.FromDevice, t.FromFingerprint
			request.Code = identity.Code(t.FromFingerprint)
			request.Trust = h.Trust.Status(t.FromFingerprint, t.FromDevice)
		}
		reqData, _ := json.Marshal(request)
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
		h.transferMu.Lock()
		t.Delivered = true
		h.transferMu.Unlock()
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
	h.transferMu.Lock()
	t.Received = bytesSent
	h.transferMu.Unlock()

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
			URL: "/api/download/" + transferID + "/" + encodedPath,
		})
	}

	completeData, _ := json.Marshal(TransferCompleteData{ID: transferID, Files: links})
	stagedData, _ := json.Marshal(map[string]string{"id": transferID})

	h.mu.RLock()
	defer h.mu.RUnlock()
	if c, ok := h.clients[t.ToID]; ok {
		c.sendJSON(WSMessage{Type: "transfer_complete", Data: completeData})
	}
	// The files are on this host only; delivery happens when they are downloaded.
	if c, ok := h.clients[t.FromID]; ok {
		c.sendJSON(WSMessage{Type: "transfer_staged", Data: stagedData})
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

// isReceiver stops one client from answering a request addressed to another.
func (h *Hub) isReceiver(c *Client, transferID string) bool {
	h.transferMu.RLock()
	defer h.transferMu.RUnlock()
	t, ok := h.transfers[transferID]
	return ok && t.ToID == c.ID
}
