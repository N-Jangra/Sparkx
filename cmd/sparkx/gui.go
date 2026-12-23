package main

import (
	"fmt"
	"net"
	"os"

	"github.com/estra/sparkx/internal/config"
)

// runGUI shows SparkX in a native desktop window and runs the server behind it
// for as long as the window is open.
func runGUI(args []string) {
	if err := checkDesktop(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cfg, err := config.Load(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}
	// If SparkX is already running, only open a window onto it.
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		scheme := "https"
		if cfg.NoTLS || plainLoopback {
			scheme = "http"
		}
		openWindow(fmt.Sprintf("%s://127.0.0.1:%d/", scheme, cfg.Port))
		return
	}
	_ = ln.Close()
	serve(args, serverOptions{onReady: openWindow})
}
