//go:build !windows

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

//go:embed gui.py
var guiScript string

// plainLoopback is off: the GTK window accepts our own certificate itself.
const plainLoopback = false

func checkDesktop() error {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("sparkx gui needs a desktop session; on a headless machine run \"sparkx\" or \"sparkx receive\".")
	}
	return nil
}

// openWindow shows url and returns when the window is closed.
func openWindow(url string) {
	cmd := exec.Command("/usr/bin/python3", "-I", "-c", guiScript, url)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Start()
	if err == nil {
		beforeRestart = func() { _ = cmd.Process.Kill() }
		err = cmd.Wait()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "window failed: %v\nInstall: sudo apt install python3-gi gir1.2-gtk-3.0 gir1.2-webkit2-4.1\n", err)
	}
}
