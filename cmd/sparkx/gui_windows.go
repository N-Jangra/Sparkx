package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// plainLoopback lets this computer use http://127.0.0.1, so the window does not
// open on a certificate warning. The network still gets TLS only.
const plainLoopback = true

func checkDesktop() error { return nil }

// openWindow shows url in an Edge app window (no tabs or address bar) and
// returns when it is closed.
func openWindow(url string) {
	browser := findBrowser()
	if browser == "" {
		fmt.Println("Edge or Chrome not found; opening your default browser. Press Ctrl+C to stop SparkX.")
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
		wait()
	}
	profile := filepath.Join(os.TempDir(), "sparkx-window")
	if home, err := os.UserHomeDir(); err == nil {
		profile = filepath.Join(home, ".sparkx", "window")
	}
	// A profile of its own gives a separate process that we can wait for.
	cmd := exec.Command(browser, "--app="+url, "--user-data-dir="+profile,
		"--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--window-size=1000,700")
	started := time.Now()
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "window failed: %v\nOpen %s in a browser. Press Ctrl+C to stop SparkX.\n", err, url)
		wait()
	}
	beforeRestart = func() { _ = cmd.Process.Kill() }
	_ = cmd.Wait()
	if time.Since(started) < 3*time.Second {
		// An already open window took over; keep serving it.
		fmt.Println("Press Ctrl+C to stop SparkX.")
		wait()
	}
}

func findBrowser() string {
	for _, app := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
			if root := os.Getenv(env); root != "" {
				if path := filepath.Join(root, app); fileExists(path) {
					return path
				}
			}
		}
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// wait sleeps until Ctrl+C. (An empty select would count as a deadlock when no
// server is running in this process.)
func wait() {
	for {
		time.Sleep(time.Hour)
	}
}
