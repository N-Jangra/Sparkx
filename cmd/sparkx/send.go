package main

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/estra/sparkx/internal/identity"
	"github.com/estra/sparkx/internal/server"
	"github.com/estra/sparkx/internal/web"
)

// runSend speaks the same protocol the apps use between themselves, so the
// receiver gets an accept prompt and progress reflects what it has stored.
func runSend(args []string) {
	compress, code := false, ""
	for len(args) > 0 {
		if args[0] == "--compress" {
			compress, args = true, args[1:]
		} else if args[0] == "--code" && len(args) > 1 {
			code, args = strings.ToUpper(args[1]), args[2:]
		} else {
			break
		}
	}
	usage := func() {
		fmt.Fprintln(os.Stderr, "usage: sparkx send [--compress] [--code CODE] <file|folder> <host[:port]>\n       sparkx send [--code CODE] --text \"message\" <host[:port]>")
		os.Exit(1)
	}
	var text string
	var paths []string
	var names []string
	var files []web.TransferFile
	if len(args) == 3 && args[0] == "--text" {
		text = args[1]
	} else if len(args) == 2 && args[0] != "--text" {
		var err error
		files, paths, names, err = collectFiles(args[0])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	} else {
		usage()
	}

	host, port, err := parseTarget(args[len(args)-1])
	if err != nil {
		usage()
	}
	if err := send(host, port, code, text, files, paths, names, compress); err != nil {
		fmt.Fprintf(os.Stderr, "\nsend failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("\nDelivered.")
}

// collectFiles lists the regular files at root, named relative to its parent.
func collectFiles(root string) (files []web.TransferFile, paths, names []string, err error) {
	root = filepath.Clean(root)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(root), path)
		if err != nil {
			return err
		}
		paths = append(paths, path)
		names = append(names, filepath.ToSlash(rel))
		files = append(files, web.TransferFile{Name: filepath.ToSlash(rel), Size: info.Size()})
		return nil
	})
	if err != nil || len(files) == 0 {
		return nil, nil, nil, fmt.Errorf("nothing to send from %q: %v", root, err)
	}
	return files, paths, names, nil
}

func send(host string, port int, code, text string, files []web.TransferFile, paths, names []string, compress bool) error {
	own, err := server.LoadIdentity("")
	if err != nil {
		return fmt.Errorf("device certificate: %w", err)
	}
	// With --code, refuse to talk to any other key. Otherwise show the code.
	config := identity.ClientConfig(own, "")
	var shown sync.Once
	config.VerifyConnection = func(state tls.ConnectionState) error {
		got := identity.Code(identity.Fingerprint(state.PeerCertificates[0].Raw))
		if code != "" && got != code {
			return fmt.Errorf("receiver's code is %s, not %s: not sending", got, code)
		}
		shown.Do(func() {
			fmt.Printf("Receiver code: %s   Your code: %s\n", got, identity.Code(identity.Of(own)))
		})
		return nil
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: config}}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	hostname, _ := os.Hostname()
	body, err := json.Marshal(map[string]any{
		"id": token, "token": token, "from_name": hostname, "files": files, "text": text,
		"settings": web.TransferSettings{},
	})
	if err != nil {
		return err
	}

	base := ""
	var created struct {
		ID string `json:"id"`
	}
	schemes := []string{"https", "http"}
	if code != "" {
		schemes = schemes[:1] // plain HTTP cannot prove an identity
	}
	for _, scheme := range schemes {
		base = scheme + "://" + host + ":" + strconv.Itoa(port)
		var resp *http.Response
		resp, err = client.Post(base+"/api/relay/request", "application/json", bytes.NewReader(body))
		if err != nil {
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
			return fmt.Errorf("receiver refused: %s", strings.TrimSpace(string(msg)))
		}
		err = json.NewDecoder(resp.Body).Decode(&created)
		break
	}
	if err != nil {
		return err
	}

	state := func() (string, int64) {
		req, err := http.NewRequest(http.MethodGet, base+"/api/relay/status/"+created.ID, nil)
		if err != nil {
			return "", 0
		}
		req.Header.Set("X-Relay-Token", token)
		resp, err := client.Do(req)
		if err != nil {
			return "", 0
		}
		defer resp.Body.Close()
		var s struct {
			Status   string `json:"status"`
			Received int64  `json:"received"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&s)
		return s.Status, s.Received
	}

	fmt.Println("Waiting for the receiver to accept...")
	for deadline := time.Now().Add(5 * time.Minute); ; time.Sleep(500 * time.Millisecond) {
		switch status, _ := state(); status {
		case "complete":
			return nil // text messages
		case "rejected":
			return fmt.Errorf("rejected by receiver")
		case "accepted":
			return upload(client, base+"/api/relay/upload/"+created.ID, token, files, paths, names, state, compress)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("no answer from receiver")
		}
	}
}

func upload(client *http.Client, url, token string, files []web.TransferFile, paths, names []string, state func() (string, int64), compress bool) error {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		pw.CloseWithError(func() error {
			for i, path := range paths {
				h := textproto.MIMEHeader{}
				h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files"; filename="%s"`, strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%25", "+", "%2B").Replace(names[i])))
				part, err := mw.CreatePart(h)
				if err != nil {
					return err
				}
				f, err := os.Open(path)
				if err != nil {
					return err
				}
				_, err = io.Copy(part, f)
				f.Close()
				if err != nil {
					return err
				}
			}
			return mw.Close()
		}())
	}()

	body, encoding := io.Reader(pr), ""
	if compress {
		body, encoding = web.GzipUpload(pr, files)
	}
	req, err := http.NewRequest(http.MethodPost, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Relay-Token", token)
	if encoding != "" {
		req.Header.Set("Content-Encoding", encoding)
	}

	done := make(chan struct{})
	defer close(done)
	report := func() {
		_, got := state()
		if total > 0 {
			fmt.Printf("\r  %5.1f%%  %d / %d bytes stored by receiver", float64(got)/float64(total)*100, got, total)
		}
	}
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(500 * time.Millisecond):
				report()
			}
		}
	}()

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("upload returned %s", resp.Status)
	}
	report()
	for {
		switch status, _ := state(); status {
		case "complete":
			return nil
		case "staged":
			fmt.Print("\n  Stored on the host; waiting for its browser to download...")
			for status == "staged" {
				time.Sleep(time.Second)
				status, _ = state()
			}
			continue
		default:
			return fmt.Errorf("transfer ended as %q", status)
		}
	}
}
