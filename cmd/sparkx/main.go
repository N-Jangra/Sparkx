package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/estra/sparkx/internal/config"
	"github.com/estra/sparkx/internal/discovery"
	"github.com/estra/sparkx/internal/identity"
	"github.com/estra/sparkx/internal/logging"
	"github.com/estra/sparkx/internal/netaddr"
	"github.com/estra/sparkx/internal/server"
	"github.com/estra/sparkx/internal/web"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "gui":
			runGUI(os.Args[2:])
			return
		case "send":
			runSend(os.Args[2:])
			return
		case "tui":
			runTUI(os.Args[2:])
			return
		case "receive":
			runReceive(os.Args[2:])
			return
		case "--version", "version":
			fmt.Printf("SparkX %s\n", server.Version)
			return
		}
	}

	runServer(os.Args[1:])
}

// serverOptions adjusts how the server runs for the receive and gui modes.
type serverOptions struct {
	autoAccept bool             // save incoming transfers without a prompt
	quiet      bool             // no banner or log output; the terminal is in use
	onReady    func(url string) // runs alongside the server; returning stops it
}

func runServer(args []string) { serve(args, serverOptions{}) }

func serve(args []string, opts serverOptions) {
	cfg, err := config.Load(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	cfg.PlainLoopback = plainLoopback
	logger := logging.New(cfg)
	if opts.quiet && !cfg.Debug {
		logger = slog.New(slog.DiscardHandler)
		log.SetOutput(io.Discard) // net/http and zeroconf log directly
	}
	slog.SetDefault(logger)

	if cfg.Debug {
		logger.Debug(
			"loaded config",
			"port", cfg.Port,
			"device_name", cfg.DeviceName,
			"debug", cfg.Debug,
			"log_format", cfg.LogFormat,
		)
	}

	stateDir := filepath.Join(os.TempDir(), "sparkx")
	if home, err := os.UserHomeDir(); err == nil {
		stateDir = filepath.Join(home, ".sparkx")
	}
	// The port keeps two instances on one computer apart.
	localPeerID := fmt.Sprintf("%s-%d", discovery.DeviceID(stateDir), cfg.Port)

	peerRegistry := discovery.NewRegistry()
	cfg.DeviceID = localPeerID
	// Loaded before the server starts so that discovery can announce it.
	own, err := server.LoadIdentity(cfg.CertDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "certificate error: %v\n", err)
		os.Exit(1)
	}
	fingerprint := identity.Of(own)
	if cfg.NoTLS {
		fingerprint = ""
	}
	trust := identity.NewStore(filepath.Join(stateDir, "known-devices.json"))
	manual := discovery.NewManual(filepath.Join(stateDir, "added-devices.json"), localPeerID, peerRegistry.Add)
	srv := server.New(cfg, logger, peerRegistry)

	tunnelURL := buildTunnelURL(cfg.Port, cfg.NoTLS)

	// Create the web frontend hub and handler.
	getPeers := func() []web.PeerInfo {
		var peers []web.PeerInfo
		for _, p := range peerRegistry.List() {
			peers = append(peers, web.PeerInfo{
				ID:          p.ID,
				Name:        p.Name,
				IP:          p.IP,
				Port:        p.Port,
				Kind:        "sparkx",
				Online:      true,
				URL:         p.URL,
				Fingerprint: p.Fingerprint,
				Address:     p.Address,
			})
		}
		return peers
	}

	hub := web.NewHub(logger, cfg.DeviceName, tunnelURL, getPeers)
	hub.TunnelURLFunc = func() string { return buildTunnelURL(cfg.Port, cfg.NoTLS) }

	// Staging area for files waiting to be downloaded by remote browsers.
	receiveDir := filepath.Join(os.TempDir(), "sparkx-web-transfers")
	if home, err := os.UserHomeDir(); err == nil {
		receiveDir = filepath.Join(home, ".sparkx", "web-transfers")
	}
	if abs, err := filepath.Abs(receiveDir); err == nil {
		receiveDir = abs
	}

	hub.ServerInfo = web.ServerInfoData{
		DeviceName:          cfg.DeviceName,
		Version:             server.Version,
		Fingerprint:         srv.Fingerprint(),
		TLSEnabled:          !cfg.NoTLS,
		Port:                cfg.Port,
		ReceivePath:         receiveDir,
		DiscoveryTimeoutSec: cfg.DiscoveryTimeoutSec,
	}
	go hub.Run()

	restartTLS := makeRestartTLSFunc(os.Args[1:], logger)
	restartServer := makeRestartServerFunc(os.Args[1:], logger)
	webHandler := web.NewHandler(hub, logger, receiveDir, restartTLS, restartServer)
	// Files sent to this machine are written straight to the save folder.
	saveDir := cfg.ReceiveDir
	if saveDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = os.TempDir()
		}
		saveDir = filepath.Join(home, "Downloads", "SparkX")
	}
	if abs, err := filepath.Abs(saveDir); err == nil {
		saveDir = abs
	}
	folders := web.NewSwitchableDirSink(saveDir)
	// An explicit folder on the command line wins over the remembered one.
	if home, err := os.UserHomeDir(); err == nil && !hasFlag(args, "receive-dir", "save-dir") {
		folders.Persist(filepath.Join(home, ".sparkx", "folders.json"))
	}
	webHandler.SetSink(folders, folders.Settings().Dir)
	webHandler.SetAutoAccept(opts.autoAccept)
	webHandler.SetIdentity(own, trust, manual)
	webHandler.Register(srv.Mux())

	protocol := "https"
	if cfg.NoTLS {
		protocol = "http"
	}
	announcer := discovery.NewAnnouncerWithProtocol(cfg.DeviceName, localPeerID, cfg.Port, protocol)
	announcer.Fingerprint = fingerprint
	browser := discovery.NewBrowser()

	go func() {
		if err := srv.Start(); err != nil {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()
	go func() {
		for i := 0; i < 50; i++ {
			if fp := srv.Fingerprint(); fp != "" {
				hub.ServerInfo.Fingerprint = fp
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()

	discoveryCtx, discoveryCancel := context.WithCancel(context.Background())
	defer discoveryCancel()

	ttl := time.Duration(cfg.DiscoveryTimeoutSec) * time.Second
	interval := ttl / 3
	if interval < 2*time.Second {
		interval = 2 * time.Second
	}
	go peerRegistry.StartCleanup(discoveryCtx, ttl, interval)
	go manual.Run(discoveryCtx)

	if err := announcer.Start(); err != nil {
		logger.Warn("failed to start mDNS announcer", "error", err)
	} else {
		logger.Info("mDNS announcer started", "service", "_sparkx._tcp", "port", cfg.Port)
	}
	defer announcer.Stop()

	onPeerDiscovered := func(peer discovery.Peer) {
		if peer.ID == localPeerID {
			return
		}
		peerRegistry.Add(peer)
	}

	if err := browser.Start(discoveryCtx, onPeerDiscovered); err != nil {
		logger.Warn("failed to start mDNS browser", "error", err)
	} else {
		logger.Info("mDNS browser started", "service", "_sparkx._tcp")
	}

	udpBroadcaster := discovery.NewUDPBroadcasterWithProtocol(localPeerID, cfg.DeviceName, cfg.Port, 0, protocol)
	udpBroadcaster.Fingerprint = fingerprint
	if err := udpBroadcaster.Start(discoveryCtx); err != nil {
		logger.Warn("failed to start UDP broadcaster", "error", err)
	} else {
		logger.Info("UDP broadcaster started")
	}

	udpListener := discovery.NewUDPListener(0, localPeerID)
	udpListener.SetReply(cfg.DeviceName, cfg.Port, protocol, fingerprint)
	if err := udpListener.Start(discoveryCtx, onPeerDiscovered); err != nil {
		logger.Warn("failed to start UDP listener", "error", err)
	} else {
		logger.Info("UDP listener started")
	}

	scheme := "https"
	if cfg.NoTLS {
		scheme = "http"
	}

	if !opts.quiet {
		// Print startup banner.
		fmt.Println()
		fmt.Println("  ⚡ SparkX is running")
		fmt.Println()
		fmt.Printf("  Server:    %s://localhost:%d\n", scheme, cfg.Port)
		fmt.Printf("  Tunnel:    %s\n", tunnelURL)
		fmt.Printf("  Code:      %s\n", identity.Code(fingerprint))
		fmt.Printf("  Device:    %s\n", cfg.DeviceName)
		fmt.Println()
		fmt.Println("  Open the tunnel URL in any browser on your network to share files.")
		fmt.Println("  Press Ctrl+C to stop.")
		fmt.Println()
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	if opts.onReady != nil {
		go func() {
			local := scheme
			if plainLoopback {
				local = "http"
			}
			opts.onReady(fmt.Sprintf("%s://127.0.0.1:%d/", local, cfg.Port))
			sigs <- syscall.SIGTERM
		}()
	}
	<-sigs

	discoveryCancel()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Stop(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
}

// beforeRestart closes anything the restarted process will open again.
var beforeRestart = func() {}

func makeRestartTLSFunc(args []string, logger *slog.Logger) func(enable bool) error {
	return func(enable bool) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		newArgs := make([]string, 0, len(args)+1)
		hasNoTLS := false
		for _, a := range args {
			if a == "--no-tls" {
				hasNoTLS = true
				continue
			}
			newArgs = append(newArgs, a)
		}
		if !enable && !hasNoTLS {
			newArgs = append(newArgs, "--no-tls")
		}

		logger.Info("restarting server with tls", "tls_enabled", enable)
		execArgs := append([]string{exe}, newArgs...)
		go func() {
			time.Sleep(200 * time.Millisecond)
			beforeRestart()
			if err := syscall.Exec(exe, execArgs, os.Environ()); err != nil {
				// Fallback for platforms without exec replacement
				cmd := exec.Command(exe, newArgs...)
				cmd.Stdout = os.Stdout
				cmd.Stderr = os.Stderr
				cmd.Env = os.Environ()
				if err := cmd.Start(); err != nil {
					logger.Error("restart failed", "error", err)
					return
				}
				os.Exit(0)
			}
		}()
		return nil
	}
}

func makeRestartServerFunc(args []string, logger *slog.Logger) func(opts web.RestartOptions) error {
	return func(opts web.RestartOptions) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		newArgs := make([]string, 0, len(args)+2)
		skipNext := false
		for _, a := range args {
			if skipNext {
				skipNext = false
				continue
			}
			if a == "--no-tls" || a == "--port" || a == "--discovery-timeout" {
				if a == "--port" || a == "--discovery-timeout" {
					skipNext = true
				}
				continue
			}
			if strings.HasPrefix(a, "--port=") || strings.HasPrefix(a, "--discovery-timeout=") {
				continue
			}
			newArgs = append(newArgs, a)
		}
		if opts.TLSEnabled != nil && !*opts.TLSEnabled {
			newArgs = append(newArgs, "--no-tls")
		}
		if opts.Port != nil && *opts.Port > 0 {
			newArgs = append(newArgs, "--port", strconv.Itoa(*opts.Port))
		}
		if opts.DiscoveryTimeoutSec != nil && *opts.DiscoveryTimeoutSec > 0 {
			newArgs = append(newArgs, "--discovery-timeout", strconv.Itoa(*opts.DiscoveryTimeoutSec))
		}

		logger.Info("restarting server with settings", "tls", opts.TLSEnabled, "port", opts.Port, "discovery_timeout", opts.DiscoveryTimeoutSec)
		execArgs := append([]string{exe}, newArgs...)
		go func() {
			time.Sleep(200 * time.Millisecond)
			beforeRestart()
			if err := syscall.Exec(exe, execArgs, os.Environ()); err != nil {
				cmd := exec.Command(exe, newArgs...)
				cmd.Stdout = os.Stdout
				cmd.Stderr = os.Stderr
				cmd.Env = os.Environ()
				if err := cmd.Start(); err != nil {
					logger.Error("restart failed", "error", err)
					return
				}
				os.Exit(0)
			}
		}()
		return nil
	}
}

// runReceive accepts everything sent to this machine, for headless hosts.
func runReceive(args []string) {
	serverArgs := make([]string, 0, len(args))
	for _, a := range args {
		serverArgs = append(serverArgs, strings.Replace(a, "--save-dir", "--receive-dir", 1))
	}
	fmt.Println("SparkX receiver mode: incoming transfers are accepted and saved without a prompt.")
	serve(serverArgs, serverOptions{autoAccept: true})
}

func parseTarget(target string) (string, int, error) {
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		if !strings.Contains(target, ":") {
			return target, 53317, nil
		}
		return "", 0, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return "", 0, fmt.Errorf("invalid port: %w", err)
	}
	return host, port, nil
}

// buildTunnelURL is the address other devices on the local network can open.
func buildTunnelURL(port int, noTLS bool) string {
	scheme := "https"
	if noTLS {
		scheme = "http"
	}
	ip := netaddr.Best()
	if ip == "" {
		ip = "localhost"
	}
	return fmt.Sprintf("%s://%s:%d", scheme, ip, port)
}

func hasFlag(args []string, names ...string) bool {
	for _, a := range args {
		a = strings.TrimLeft(a, "-")
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
	}
	return false
}
