package transfer

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Client sends files and text to a SparkX peer.
type Client struct {
	http *http.Client
}

// NewClient creates a transfer client with TLS configured to skip verification
// for self-signed certificates (trust is managed via fingerprints).
func NewClient() *Client {
	return &Client{
		http: &http.Client{
			Timeout: 0, // no global timeout; large files need unlimited time
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true, //nolint:gosec // trust via fingerprint
				},
				WriteBufferSize:    512 * 1024,
				ReadBufferSize:     512 * 1024,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     90 * time.Second,
				DisableCompression:  true,
				ForceAttemptHTTP2:   true,
				DialContext: (&net.Dialer{
					Timeout:   10 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
			},
		},
	}
}

// PeerInfo returned by /info endpoint.
type PeerInfo struct {
	DeviceName  string `json:"device_name"`
	Port        string `json:"port"`
	Fingerprint string `json:"fingerprint"`
	Version     string `json:"version"`
}

// GetInfo fetches remote peer info.
func (c *Client) GetInfo(host string, port int) (PeerInfo, error) {
	url := fmt.Sprintf("https://%s:%d/info", host, port)
	resp, err := c.http.Get(url)
	if err != nil {
		return PeerInfo{}, fmt.Errorf("get info: %w", err)
	}
	defer resp.Body.Close()

	var info PeerInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return PeerInfo{}, fmt.Errorf("decode info: %w", err)
	}
	return info, nil
}

// SendFile uploads a file to the peer's /send endpoint using streaming
// (pipe) to avoid buffering the entire file in memory.
func (c *Client) SendFile(host string, port int, filePath string, progress func(sent, total int64)) (TransferResponse, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return TransferResponse{}, fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return TransferResponse{}, fmt.Errorf("stat file: %w", err)
	}

	pr, pw := io.Pipe()
	writer := multipart.NewWriter(pw)

	// Write multipart data in a goroutine so the HTTP request streams it.
	errCh := make(chan error, 1)
	go func() {
		defer pw.Close()
		part, err := writer.CreateFormFile("file", filepath.Base(filePath))
		if err != nil {
			errCh <- err
			return
		}

		var reader io.Reader = f
		if progress != nil {
			reader = &progressReader{reader: f, total: stat.Size(), onProgress: progress}
		}

		if _, err := io.CopyBuffer(part, reader, make([]byte, 512*1024)); err != nil {
			errCh <- err
			return
		}
		errCh <- writer.Close()
	}()

	url := fmt.Sprintf("https://%s:%d/send", host, port)
	req, err := http.NewRequest(http.MethodPost, url, pr)
	if err != nil {
		return TransferResponse{}, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.http.Do(req)
	if err != nil {
		return TransferResponse{}, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if pipeErr := <-errCh; pipeErr != nil {
		return TransferResponse{}, fmt.Errorf("multipart write: %w", pipeErr)
	}

	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return TransferResponse{}, fmt.Errorf("server returned %d: %s", resp.StatusCode, string(respBody))
	}

	var tr TransferResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return TransferResponse{}, fmt.Errorf("decode response: %w", err)
	}
	return tr, nil
}

// SendText sends text to the peer's /text endpoint.
func (c *Client) SendText(host string, port int, text string) (TransferResponse, error) {
	payload, _ := json.Marshal(map[string]string{"text": text})
	url := fmt.Sprintf("https://%s:%d/text", host, port)

	resp, err := c.http.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		return TransferResponse{}, fmt.Errorf("send text: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return TransferResponse{}, fmt.Errorf("server returned %d: %s", resp.StatusCode, string(respBody))
	}

	var tr TransferResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return TransferResponse{}, fmt.Errorf("decode response: %w", err)
	}
	return tr, nil
}

// ReceiveFile downloads a transfer by ID to the given directory.
func (c *Client) ReceiveFile(host string, port int, transferID, saveDir string) (string, error) {
	url := fmt.Sprintf("https://%s:%d/receive/%s", host, port, transferID)
	resp, err := c.http.Get(url)
	if err != nil {
		return "", fmt.Errorf("receive request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("server returned %d: %s", resp.StatusCode, string(respBody))
	}

	filename := "received_file"
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if idx := bytes.Index([]byte(cd), []byte(`filename="`)); idx >= 0 {
			rest := cd[idx+len(`filename="`):]
			if end := bytes.IndexByte([]byte(rest), '"'); end >= 0 {
				filename = rest[:end]
			}
		}
	}

	if err := os.MkdirAll(saveDir, 0755); err != nil {
		return "", err
	}

	destPath := filepath.Join(saveDir, filename)
	out, err := os.Create(destPath)
	if err != nil {
		return "", err
	}
	defer out.Close()

	bw := io.Writer(out)
	buf := make([]byte, 512*1024)
	if _, err := io.CopyBuffer(bw, resp.Body, buf); err != nil {
		return "", fmt.Errorf("save file: %w", err)
	}
	return destPath, nil
}

// progressReader wraps an io.Reader and reports progress.
type progressReader struct {
	reader     io.Reader
	total      int64
	sent       int64
	onProgress func(sent, total int64)
	lastReport time.Time
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.reader.Read(p)
	pr.sent += int64(n)
	if pr.onProgress != nil && time.Since(pr.lastReport) > 200*time.Millisecond {
		pr.onProgress(pr.sent, pr.total)
		pr.lastReport = time.Now()
	}
	return n, err
}
