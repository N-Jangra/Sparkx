package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/estra/sparkx/internal/config"
	"github.com/estra/sparkx/internal/discovery"
	"github.com/estra/sparkx/internal/logging"
	"github.com/estra/sparkx/internal/server"
	"github.com/estra/sparkx/internal/transfer"
	"github.com/estra/sparkx/internal/web"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "send":
			runSend(os.Args[2:])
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

func runServer(args []string) {
	cfg, err := config.Load(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	logger := logging.New(cfg)
	slog.SetDefault(logger)

	if cfg.Debug {
		logger.Debug(
			"loaded config",
			"port", cfg.Port,
			"device_name", cfg.DeviceName,
			"chunk_size", cfg.ChunkSize,
			"debug", cfg.Debug,
			"log_format", cfg.LogFormat,
		)
	}

	localPeerID := fmt.Sprintf("%s-%d", cfg.DeviceName, cfg.Port)
	if host, err := os.Hostname(); err == nil && host != "" {
		localPeerID = fmt.Sprintf("%s-%d", host, cfg.Port)
	}

	peerRegistry := discovery.NewRegistry()
	srv := server.New(cfg, logger, peerRegistry)

	tunnelURL := buildTunnelURL(cfg.Port, cfg.NoTLS)

	// Create the web frontend hub and handler.
	getPeers := func() []web.PeerInfo {
		var peers []web.PeerInfo
		for _, p := range peerRegistry.List() {
			peers = append(peers, web.PeerInfo{
				ID:     p.ID,
				Name:   p.Name,
				IP:     p.IP,
				Port:   p.Port,
				Kind:   "sparkx",
				Online: true,
			})
		}
		return peers
	}

	hub := web.NewHub(logger, cfg.DeviceName, tunnelURL, getPeers)

	receiveDir := cfg.ReceiveDir
	if receiveDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			receiveDir = filepath.Join(home, ".sparkx", "web-transfers")
		} else {
			receiveDir = "/tmp/sparkx-web-transfers"
		}
	}
	if abs, err := filepath.Abs(receiveDir); err == nil {
		receiveDir = abs
	}

	hub.ServerInfo = web.ServerInfoData{
		DeviceName:  cfg.DeviceName,
		Version:     server.Version,
		Fingerprint: srv.Fingerprint(),
		TLSEnabled:  !cfg.NoTLS,
		QUICEnabled: false,
		Port:        cfg.Port,
		ReceivePath: receiveDir,
	}
	go hub.Run()

	webHandler := web.NewHandler(hub, logger, receiveDir)
	webHandler.Register(srv.Mux())

	announcer := discovery.NewAnnouncer(cfg.DeviceName, localPeerID, cfg.Port)
	browser := discovery.NewBrowser()

	go func() {
		if err := srv.Start(); err != nil {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	discoveryCtx, discoveryCancel := context.WithCancel(context.Background())
	defer discoveryCancel()

	go peerRegistry.StartCleanup(discoveryCtx, 30*time.Second, 10*time.Second)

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

	udpBroadcaster := discovery.NewUDPBroadcaster(localPeerID, cfg.DeviceName, cfg.Port, 0)
	if err := udpBroadcaster.Start(discoveryCtx); err != nil {
		logger.Warn("failed to start UDP broadcaster", "error", err)
	} else {
		logger.Info("UDP broadcaster started")
	}

	udpListener := discovery.NewUDPListener(0, localPeerID)
	if err := udpListener.Start(discoveryCtx, onPeerDiscovered); err != nil {
		logger.Warn("failed to start UDP listener", "error", err)
	} else {
		logger.Info("UDP listener started")
	}

	// Print startup banner.
	fmt.Println()
	fmt.Println("  ⚡ SparkX is running")
	fmt.Println()
	scheme := "https"
	if cfg.NoTLS {
		scheme = "http"
	}
	fmt.Printf("  Server:    %s://localhost:%d\n", scheme, cfg.Port)
	fmt.Printf("  Tunnel:    %s\n", tunnelURL)
	fmt.Printf("  Device:    %s\n", cfg.DeviceName)
	fmt.Println()
	fmt.Println("  Open the tunnel URL in any browser on your network to share files.")
	fmt.Println("  Press Ctrl+C to stop.")
	fmt.Println()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs

	discoveryCancel()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Stop(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
}

func runSend(args []string) {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: sparkx send <file|folder|--text \"message\"> <host:port|peer-id>")
		os.Exit(1)
	}

	var isText bool
	var filePath, text, target string

	if args[0] == "--text" {
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: sparkx send --text \"message\" <host:port>")
			os.Exit(1)
		}
		isText = true
		text = args[1]
		target = args[2]
	} else {
		filePath = args[0]
		target = args[1]
	}

	host, port, err := parseTarget(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid target %q: %v\n", target, err)
		os.Exit(1)
	}

	client := transfer.NewClient()

	if isText {
		resp, err := client.SendText(host, port, text)
		if err != nil {
			fmt.Fprintf(os.Stderr, "send text failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Text sent. Transfer ID: %s\n", resp.ID)
		return
	}

	info, err := os.Stat(filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot access %q: %v\n", filePath, err)
		os.Exit(1)
	}

	if info.IsDir() {
		sendFolder(client, host, port, filePath)
	} else {
		sendSingleFile(client, host, port, filePath)
	}
}

func sendSingleFile(client *transfer.Client, host string, port int, filePath string) {
	fmt.Printf("Sending %s to %s:%d ...\n", filepath.Base(filePath), host, port)
	resp, err := client.SendFile(host, port, filePath, func(sent, total int64) {
		pct := float64(sent) / float64(total) * 100
		fmt.Printf("\r  %.1f%% (%d / %d bytes)", pct, sent, total)
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "\nsend failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("\nFile sent. Transfer ID: %s\n", resp.ID)
}

func sendFolder(client *transfer.Client, host string, port int, dirPath string) {
	var files []string
	baseDir := filepath.Clean(dirPath)
	err := filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to scan folder: %v\n", err)
		os.Exit(1)
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "folder is empty, nothing to send")
		os.Exit(1)
	}

	fmt.Printf("Sending folder %s (%d files) to %s:%d ...\n", filepath.Base(baseDir), len(files), host, port)
	for i, f := range files {
		rel, _ := filepath.Rel(filepath.Dir(baseDir), f)
		fmt.Printf("\n[%d/%d] %s\n", i+1, len(files), rel)
		_, err := client.SendFile(host, port, f, func(sent, total int64) {
			pct := float64(sent) / float64(total) * 100
			fmt.Printf("\r  %.1f%% (%d / %d bytes)", pct, sent, total)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "\n  failed: %v\n", err)
			continue
		}
		fmt.Println("\n  done")
	}
	fmt.Printf("\nFolder transfer complete. %d file(s) sent.\n", len(files))
}

func runReceive(args []string) {
	saveDir := "./downloads"
	for i := 0; i < len(args); i++ {
		if args[i] == "--save-dir" && i+1 < len(args) {
			saveDir = args[i+1]
			i++
		}
	}

	fmt.Printf("SparkX receiver mode. Files will be saved to: %s\n", saveDir)
	fmt.Println("Starting server to receive transfers...")

	serverArgs := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--save-dir" {
			i++
			continue
		}
		serverArgs = append(serverArgs, args[i])
	}

	runServer(serverArgs)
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

// buildTunnelURL discovers the first non-loopback IPv4 address and builds the HTTPS URL.
func buildTunnelURL(port int, noTLS bool) string {
	scheme := "https"
	if noTLS {
		scheme = "http"
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return fmt.Sprintf("%s://localhost:%d", scheme, port)
	}
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
			return fmt.Sprintf("%s://%s:%d", scheme, ipNet.IP.String(), port)
		}
	}
	return fmt.Sprintf("%s://localhost:%d", scheme, port)
}
