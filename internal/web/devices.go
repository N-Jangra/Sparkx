package web

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/estra/sparkx/internal/discovery"
	"github.com/estra/sparkx/internal/identity"
)

// SetIdentity gives the handler this device's key, the devices it trusts and
// the addresses added by hand.
func (h *Handler) SetIdentity(own tls.Certificate, trust *identity.Store, manual *discovery.Manual) {
	h.own, h.manual = own, manual
	h.hub.Trust = trust
	h.hub.ServerInfo.DeviceCode = identity.Code(identity.Of(own))
}

type peerClients struct {
	mu      sync.Mutex
	control map[string]*http.Client
	upload  map[string]*http.Client
}

// peerClient talks to the device holding the key fingerprint. Uploads have no
// overall timeout: large files take as long as they take.
func (h *Handler) peerClient(fingerprint string, upload bool) *http.Client {
	h.clients.mu.Lock()
	defer h.clients.mu.Unlock()
	if h.clients.control == nil {
		h.clients.control, h.clients.upload = map[string]*http.Client{}, map[string]*http.Client{}
	}
	cache, timeout := h.clients.control, 30*time.Second
	if upload {
		cache, timeout = h.clients.upload, 0
	}
	client := cache[fingerprint]
	if client == nil {
		client = &http.Client{Timeout: timeout, Transport: &http.Transport{
			TLSClientConfig: identity.ClientConfig(h.own, fingerprint),
		}}
		cache[fingerprint] = client
	}
	return client
}

// handleDevices lists (GET), trusts or adds (POST) and forgets (DELETE)
// devices. Only the host's own UI may call it.
func (h *Handler) handleDevices(w http.ResponseWriter, r *http.Request) {
	trust := h.hub.Trust
	if trust == nil || h.manual == nil {
		http.Error(w, `{"error":"not available"}`, http.StatusNotFound)
		return
	}
	var body struct {
		Fingerprint string `json:"fingerprint"`
		Name        string `json:"name"`
		Address     string `json:"address"`
	}
	// The content type also keeps other sites' forms out.
	if r.Method != http.MethodGet && (r.Header.Get("Content-Type") != "application/json" ||
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil) {
		http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
		return
	}
	var err error
	switch {
	case r.Method == http.MethodPost && body.Address != "":
		_, err = h.manual.Add(body.Address)
	case r.Method == http.MethodPost && len(body.Fingerprint) == 64:
		err = trust.Trust(body.Fingerprint, body.Name)
	case r.Method == http.MethodDelete && body.Address != "":
		err = h.manual.Remove(body.Address)
	case r.Method == http.MethodDelete && body.Fingerprint != "":
		err = trust.Forget(body.Fingerprint)
	case r.Method != http.MethodGet:
		http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
		return
	}
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	if r.Method != http.MethodGet {
		h.hub.broadcastPeers() // show the change at once
	}
	type device struct {
		Fingerprint string `json:"fingerprint"`
		Name        string `json:"name"`
		Code        string `json:"code"`
	}
	trusted := []device{}
	for fp, name := range trust.List() {
		trusted = append(trusted, device{fp, name, identity.Code(fp)})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"trusted": trusted, "added": h.manual.List()})
}

// handleQR draws the address other devices can open.
func (h *Handler) handleQR(w http.ResponseWriter, _ *http.Request) {
	png, err := qrcode.Encode(h.hub.TunnelURL(), qrcode.Medium, 320)
	if err != nil {
		http.Error(w, "cannot draw QR code", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}
