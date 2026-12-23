// Package mobile exposes the SparkX server to gomobile bindings.
package mobile

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/estra/sparkx/internal/config"
	"github.com/estra/sparkx/internal/discovery"
	"github.com/estra/sparkx/internal/identity"
	"github.com/estra/sparkx/internal/logging"
	"github.com/estra/sparkx/internal/netaddr"
	"github.com/estra/sparkx/internal/server"
	"github.com/estra/sparkx/internal/web"
)

// Handle owns one embedded SparkX server instance.
type Handle struct {
	server    *server.Server
	cancel    context.CancelFunc
	announcer *discovery.Announcer
	mu        sync.Mutex
	stopped   bool
}

// FileSink is implemented by the app to write received files directly into the
// folder the user chose.
type FileSink interface {
	Open(relPath string) (FileOut, error)
}

// FileOut is one file being written.
type FileOut interface {
	Append(data []byte) error
	Commit() (string, error)
	Abort()
}

type sinkAdapter struct{ sink FileSink }

func (a sinkAdapter) Create(relPath string) (web.SinkFile, error) {
	out, err := a.sink.Open(relPath)
	if err != nil {
		return nil, err
	}
	return outAdapter{out}, nil
}

type outAdapter struct{ FileOut }

func (o outAdapter) Write(p []byte) (int, error) {
	if err := o.Append(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// StartDefault starts SparkX on the supplied port. Other devices must use TLS;
// the app's own WebView uses plain HTTP over loopback.
// Android supplies its private files directory as storageDir.
func StartDefault(storageDir, deviceName string, port int, sink FileSink) (*Handle, error) {
	if storageDir == "" {
		return nil, fmt.Errorf("storage directory is required")
	}
	if err := os.MkdirAll(storageDir, 0700); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	if deviceName == "" {
		deviceName = "SparkX Android"
	}
	if port == 0 {
		port = 53317
	}

	cfg := config.Config{
		Port: port, DeviceName: deviceName,
		LogFormat: "text", PlainLoopback: true, CertDir: storageDir, DiscoveryTimeoutSec: 30,
		ReceiveDir: filepath.Join(storageDir, "web-transfers"),
	}
	logger := logging.New(cfg)
	peers := discovery.NewRegistry()
	localID := discovery.DeviceID(storageDir)
	cfg.DeviceID = localID
	own, err := server.LoadIdentity(storageDir)
	if err != nil {
		return nil, fmt.Errorf("device certificate: %w", err)
	}
	fingerprint := identity.Of(own)
	trust := identity.NewStore(filepath.Join(storageDir, "known-devices.json"))
	manual := discovery.NewManual(filepath.Join(storageDir, "added-devices.json"), localID, peers.Add)
	srv := server.New(cfg, logger, peers)

	ctx, cancel := context.WithCancel(context.Background())
	hub := web.NewHub(logger, deviceName, localTunnelURL(port), func() []web.PeerInfo {
		var result []web.PeerInfo
		for _, peer := range peers.List() {
			result = append(result, web.PeerInfo{ID: peer.ID, Name: peer.Name, IP: peer.IP, Port: peer.Port, Kind: "sparkx", Online: true, URL: peer.URL,
				Fingerprint: peer.Fingerprint, Address: peer.Address})
		}
		return result
	})
	hub.ServerInfo.ReceivePath = cfg.ReceiveDir
	hub.TunnelURLFunc = func() string { return localTunnelURL(port) }
	handler := web.NewHandler(hub, logger, cfg.ReceiveDir, nil, nil)
	if sink != nil {
		handler.SetSink(sinkAdapter{sink}, "the folder chosen in the app")
	}
	handler.SetSecure()
	hub.ServerInfo.TLSEnabled = true
	hub.ServerInfo.Port = port
	hub.ServerInfo.DeviceName = deviceName
	handler.SetIdentity(own, trust, manual)
	handler.Register(srv.Mux())

	h := &Handle{server: srv, cancel: cancel}
	h.announcer = discovery.NewAnnouncerWithProtocol(deviceName, localID, port, "https")
	go hub.Run()
	go peers.StartCleanup(ctx, 30*time.Second, 10*time.Second)
	go manual.Run(ctx)
	h.announcer.Fingerprint = fingerprint
	onPeer := func(peer discovery.Peer) {
		if peer.ID != localID {
			peers.Add(peer)
		}
	}
	if err := discovery.NewBrowser().Start(ctx, onPeer); err != nil {
		logger.Warn("mDNS browser unavailable", "error", err)
	}
	broadcaster := discovery.NewUDPBroadcasterWithProtocol(localID, deviceName, port, 0, "https")
	broadcaster.Fingerprint = fingerprint
	go broadcaster.Start(ctx)
	listener := discovery.NewUDPListener(0, localID)
	listener.SetReply(deviceName, port, "https", fingerprint)
	if err := listener.Start(ctx, onPeer); err != nil {
		logger.Warn("UDP discovery unavailable", "error", err)
	}
	go func() {
		if err := srv.Start(); err != nil {
			logger.Error("mobile server stopped", "error", err)
		}
	}()
	if err := h.announcer.Start(); err != nil {
		logger.Warn("mDNS unavailable", "error", err)
	}
	return h, nil
}

func localTunnelURL(port int) string {
	ip := netaddr.Best() // the Wi-Fi or hotspot address, never mobile data
	if ip == "" {
		ip = "127.0.0.1"
	}
	return fmt.Sprintf("https://%s:%d", ip, port)
}

// Stop shuts down the embedded server. It is safe to call more than once.
func (h *Handle) Stop() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return nil
	}
	h.stopped = true
	h.cancel()
	if h.announcer != nil {
		h.announcer.Stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return h.server.Stop(ctx)
}

// Version returns the embedded SparkX version.
func Version() string { return server.Version }
