package server

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/estra/sparkx/internal/config"
	"github.com/estra/sparkx/internal/discovery"
	"github.com/estra/sparkx/internal/transfer"
)

// Version is set at build time via ldflags.
var Version = "dev"

type PeerStore interface {
	List() []discovery.Peer
	Add(peer discovery.Peer)
	Get(id string) (discovery.Peer, bool)
}

type Server struct {
	cfg         config.Config
	logger      *slog.Logger
	mux         *http.ServeMux
	http        *http.Server
	peers       PeerStore
	tlsCert     tls.Certificate
	fingerprint string
	transfers   *TransferStore
	transferMgr *transfer.TransferManager
}

func New(cfg config.Config, logger *slog.Logger, peers PeerStore) *Server {
	mux := http.NewServeMux()

	s := &Server{
		cfg:         cfg,
		logger:      logger,
		mux:         mux,
		peers:       peers,
		transfers:   NewTransferStore(),
		transferMgr: transfer.NewTransferManager(),
	}

	s.registerRoutes()

	s.http = &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	return s
}

func (s *Server) Start() error {
	if s.cfg.NoTLS {
		s.logger.Warn("TLS DISABLED — running plain HTTP (use only on trusted networks)")
		s.logger.Info("starting server (HTTP)", "addr", s.http.Addr)
		if err := s.http.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	}

	cert, err := LoadOrGenerateTLS()
	if err != nil {
		return fmt.Errorf("load tls: %w", err)
	}
	s.tlsCert = cert
	s.fingerprint = CertFingerprint(cert)
	s.logger.Info("TLS certificate loaded", "fingerprint", s.fingerprint)

	s.http.TLSConfig = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{
			tls.X25519,
			tls.CurveP256,
		},
	}

	s.logger.Info("starting server (HTTPS)", "addr", s.http.Addr)
	if err := s.http.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *Server) Stop(ctx context.Context) error {
	s.logger.Info("stopping server")
	return s.http.Shutdown(ctx)
}

func (s *Server) Fingerprint() string {
	return s.fingerprint
}

// Mux returns the server's HTTP mux for registering additional routes (e.g. web frontend).
func (s *Server) Mux() *http.ServeMux {
	return s.mux
}

// Config returns the server config.
func (s *Server) Config() config.Config {
	return s.cfg
}

// PeerStore returns the server's peer store.
func (s *Server) Peers() PeerStore {
	return s.peers
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /info", s.handleInfo)
	s.mux.HandleFunc("GET /peers", s.handleListPeers)
	s.mux.HandleFunc("POST /peers", s.handleAddPeer)
	s.mux.HandleFunc("POST /send", s.handleSend)
	s.mux.HandleFunc("POST /text", s.handleText)
	s.mux.HandleFunc("GET /receive/{id}", s.handleReceive)
	s.mux.HandleFunc("POST /accept/{id}", s.handleAccept)

	// Chunked transfer routes.
	s.mux.HandleFunc("POST /transfer/session", s.handleCreateSession)
	s.mux.HandleFunc("GET /transfer/meta/{sessionID}", s.handleSessionMeta)
	s.mux.HandleFunc("POST /transfer/chunk/{sessionID}/{fileID}/{chunkIndex}", s.handleChunk)
	s.mux.HandleFunc("GET /transfer/progress/{sessionID}", s.handleSessionProgress)
	s.mux.HandleFunc("GET /transfer/missing/{sessionID}", s.handleMissingChunks)
	s.mux.HandleFunc("DELETE /transfer/{sessionID}", s.handleCancelSession)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"device_name": s.cfg.DeviceName,
		"port":        fmt.Sprintf("%d", s.cfg.Port),
		"fingerprint": s.fingerprint,
		"version":     Version,
	})
}

func (s *Server) handleListPeers(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.peers == nil {
		_ = json.NewEncoder(w).Encode([]discovery.Peer{})
		return
	}
	_ = json.NewEncoder(w).Encode(s.peers.List())
}

func (s *Server) handleAddPeer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IP   string `json:"ip"`
		Port int    `json:"port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}
	if body.IP == "" || body.Port == 0 {
		http.Error(w, `{"error":"ip and port required"}`, http.StatusBadRequest)
		return
	}

	peer := discovery.Peer{
		ID:   fmt.Sprintf("manual-%s:%d", body.IP, body.Port),
		Name: fmt.Sprintf("%s:%d", body.IP, body.Port),
		IP:   body.IP,
		Port: body.Port,
	}
	s.peers.Add(peer)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(peer)
}
