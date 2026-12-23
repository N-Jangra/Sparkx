package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/estra/sparkx/internal/config"
	"github.com/estra/sparkx/internal/identity"
	"github.com/estra/sparkx/internal/web"
)

const tuiHelp = `
  list                     show devices
  send <number> <path>     send a file or folder
  text <number> <message>  send a message
  add <address>            add a device by IP address
  trust <number>           trust a device after checking its code
  code                     show this device's code
  quit
`

// runTUI shows SparkX in the terminal, for machines without a desktop.
func runTUI(args []string) {
	cfg, err := config.Load(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}
	// If SparkX is already running, attach to it.
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Port))
	if err != nil {
		scheme := "https"
		if cfg.NoTLS || plainLoopback {
			scheme = "http"
		}
		tuiSession(fmt.Sprintf("%s://127.0.0.1:%d/", scheme, cfg.Port))
		return
	}
	_ = ln.Close()
	serve(args, serverOptions{quiet: true, onReady: tuiSession})
}

type tui struct {
	base    string
	client  *http.Client
	ws      *websocket.Conn
	peers   []web.PeerInfo
	pending []web.TransferRequestData
}

func tuiSession(url string) {
	// The server is this machine's own, on loopback.
	local := &tls.Config{InsecureSkipVerify: true}
	t := &tui{base: strings.TrimSuffix(url, "/"), client: &http.Client{Transport: &http.Transport{TLSClientConfig: local}}}
	dialer := websocket.Dialer{TLSClientConfig: local}
	var err error
	for range 50 {
		if t.ws, _, err = dialer.Dial("ws"+strings.TrimPrefix(t.base, "http")+"/ws", nil); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot reach SparkX: %v\n", err)
		return
	}
	defer t.ws.Close()

	messages := make(chan web.WSMessage)
	go func() {
		defer close(messages)
		for {
			var m web.WSMessage
			if t.ws.ReadJSON(&m) != nil {
				return
			}
			messages <- m
		}
	}()
	lines := make(chan string)
	go func() {
		defer close(lines)
		for in := bufio.NewScanner(os.Stdin); in.Scan(); {
			lines <- strings.TrimSpace(in.Text())
		}
	}()

	fmt.Print("SparkX terminal. Code of this device: ", t.ownCode(), "\n", tuiHelp, "> ")
	for {
		select {
		case m, ok := <-messages:
			if !ok {
				fmt.Println("\nSparkX stopped.")
				return
			}
			t.receive(m)
		case line, ok := <-lines:
			if !ok || !t.command(line) {
				return
			}
			fmt.Print("> ")
		}
	}
}

func (t *tui) receive(m web.WSMessage) {
	switch m.Type {
	case "peers":
		var all []web.PeerInfo
		if json.Unmarshal(m.Data, &all) == nil {
			t.peers = t.peers[:0]
			for _, p := range all {
				if p.Kind == "sparkx" {
					t.peers = append(t.peers, p)
				}
			}
		}
	case "transfer_request":
		var r web.TransferRequestData
		if json.Unmarshal(m.Data, &r) != nil {
			return
		}
		t.pending = append(t.pending, r)
		if len(t.pending) == 1 {
			t.ask()
		}
	case "transfer_progress":
		var p web.TransferProgressData
		if json.Unmarshal(m.Data, &p) == nil {
			fmt.Printf("\r  %5.1f%%", p.Percent)
		}
	case "transfer_complete":
		var c web.TransferCompleteData
		if json.Unmarshal(m.Data, &c) == nil {
			fmt.Printf("\r  Saved %d file(s): %s\n> ", len(c.Files), c.SavedTo)
		}
	}
}

// ask shows the oldest unanswered request.
func (t *tui) ask() {
	r := t.pending[0]
	var total int64
	for _, f := range r.Files {
		total += f.Size
	}
	fmt.Printf("\n\nIncoming from %q: %d file(s), %d bytes\n", r.FromName, len(r.Files), total)
	for _, f := range r.Files[:min(len(r.Files), 10)] {
		fmt.Printf("    %q\n", f.Name)
	}
	if r.Code == "" {
		fmt.Println("  The sender's identity cannot be verified.")
	} else {
		fmt.Printf("  Sender's code: %s (%s)\n", r.Code, r.Trust)
	}
	fmt.Print("Accept? y = yes, t = yes and trust this device, n = no: ")
}

// command runs one line of input and reports whether to keep going.
func (t *tui) command(line string) bool {
	word, rest, _ := strings.Cut(line, " ")
	if len(t.pending) > 0 {
		t.answer(strings.ToLower(word))
		return true
	}
	switch word {
	case "":
	case "quit", "exit", "q":
		return false
	case "list", "l":
		if len(t.peers) == 0 {
			fmt.Println("No devices yet. Try: add <address>")
		}
		for i, p := range t.peers {
			fmt.Printf("  %d. %s  %s:%d  %s %s\n", i+1, strconv.Quote(p.Name), p.IP, p.Port, p.Code, p.Trust)
		}
	case "code":
		fmt.Println(t.ownCode())
	case "add":
		if t.api(map[string]string{"address": rest}) {
			fmt.Println("Added.")
		}
	case "trust", "send", "text":
		number, value, _ := strings.Cut(rest, " ")
		n, err := strconv.Atoi(number)
		if err != nil || n < 1 || n > len(t.peers) || (word != "trust" && value == "") {
			fmt.Print(tuiHelp)
			return true
		}
		peer := t.peers[n-1]
		if word == "trust" {
			if peer.Code != "" && t.api(map[string]string{"fingerprint": peer.Fingerprint, "name": peer.Name}) {
				fmt.Println("Trusted", peer.Code)
			}
			return true
		}
		if peer.Trust != identity.Trusted {
			fmt.Printf("Not verified. Its code should be %s; use \"trust %d\" after checking.\n", peer.Code, n)
		}
		if err := sendTo(peer, word == "text", value); err != nil {
			fmt.Println("\nsend failed:", err)
		} else {
			fmt.Println("\nDelivered.")
		}
	default:
		fmt.Print(tuiHelp)
	}
	return true
}

func sendTo(peer web.PeerInfo, isText bool, value string) error {
	if isText {
		return send(peer.IP, peer.Port, peer.Code, value, nil, nil, nil, false)
	}
	files, paths, names, err := collectFiles(value)
	if err != nil {
		return err
	}
	return send(peer.IP, peer.Port, peer.Code, "", files, paths, names, false)
}

func (t *tui) answer(word string) {
	if word != "y" && word != "n" && word != "t" {
		fmt.Print("Type y, t or n: ")
		return
	}
	r := t.pending[0]
	t.pending = t.pending[1:]
	kind := "accept_transfer"
	if word == "n" {
		kind = "reject_transfer"
	}
	if word == "t" && r.Fingerprint != "" {
		t.api(map[string]string{"fingerprint": r.Fingerprint, "name": r.Device})
	}
	data, _ := json.Marshal(map[string]string{"id": r.ID})
	if err := t.ws.WriteJSON(web.WSMessage{Type: kind, Data: data}); err != nil {
		fmt.Println("cannot answer:", err)
		return
	}
	if word != "n" && r.Text != "" {
		fmt.Printf("Message: %q\n", r.Text)
	}
	if len(t.pending) > 0 {
		t.ask()
	}
}

func (t *tui) ownCode() string {
	resp, err := t.client.Get(t.base + "/api/server-info")
	if err != nil {
		return "unknown"
	}
	defer resp.Body.Close()
	var info web.ServerInfoData
	_ = json.NewDecoder(resp.Body).Decode(&info)
	return info.DeviceCode
}

func (t *tui) api(body map[string]string) bool {
	data, _ := json.Marshal(body)
	resp, err := t.client.Post(t.base+"/api/devices", "application/json", bytes.NewReader(data))
	if err != nil {
		fmt.Println(err)
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		fmt.Println(strings.TrimSpace(string(message)))
		return false
	}
	return true
}
