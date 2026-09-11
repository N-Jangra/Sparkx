package transfer

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
)

const defaultParallel = 8

// ChunkedSender sends a file in parallel chunks.
type ChunkedSender struct {
	client      *Client
	host        string
	port        int
	chunkSize   int
	parallelism int
}

func NewChunkedSender(client *Client, host string, port, chunkSize int) *ChunkedSender {
	return &ChunkedSender{
		client:      client,
		host:        host,
		port:        port,
		chunkSize:   chunkSize,
		parallelism: defaultParallel,
	}
}

// SessionCreateRequest is sent to the receiver to set up a chunked session.
type SessionCreateRequest struct {
	SessionID string        `json:"session_id"`
	Files     []SessionFile `json:"files"`
}

// SendFileChunked splits a file into chunks and sends them in parallel.
func (cs *ChunkedSender) SendFileChunked(filePath string, onProgress func(sent, total int64)) error {
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat file: %w", err)
	}

	fileSize := stat.Size()
	chunkCount := int((fileSize + int64(cs.chunkSize) - 1) / int64(cs.chunkSize))

	sessionID := randomHex(16)
	fileID := randomHex(8)

	sessionFile := SessionFile{
		ID:         fileID,
		Name:       stat.Name(),
		Size:       fileSize,
		ChunkSize:  cs.chunkSize,
		ChunkCount: chunkCount,
	}

	// Register session on receiver.
	if err := cs.createRemoteSession(sessionID, []SessionFile{sessionFile}); err != nil {
		return fmt.Errorf("create session: %w", err)
	}

	var sent atomic.Int64
	var wg sync.WaitGroup
	errCh := make(chan error, chunkCount)
	sem := make(chan struct{}, cs.parallelism)

	for i := 0; i < chunkCount; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int) {
			defer wg.Done()
			defer func() { <-sem }()

			offset := int64(idx) * int64(cs.chunkSize)
			size := int64(cs.chunkSize)
			if offset+size > fileSize {
				size = fileSize - offset
			}

			chunk := make([]byte, size)
			if _, err := f.ReadAt(chunk, offset); err != nil && err != io.EOF {
				errCh <- fmt.Errorf("read chunk %d: %w", idx, err)
				return
			}

			if err := cs.sendChunk(sessionID, fileID, idx, chunk); err != nil {
				errCh <- fmt.Errorf("send chunk %d: %w", idx, err)
				return
			}

			newSent := sent.Add(size)
			if onProgress != nil {
				onProgress(newSent, fileSize)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			return err
		}
	}

	return nil
}

func (cs *ChunkedSender) createRemoteSession(sessionID string, files []SessionFile) error {
	body := SessionCreateRequest{
		SessionID: sessionID,
		Files:     files,
	}
	payload, _ := json.Marshal(body)
	url := fmt.Sprintf("https://%s:%d/transfer/session", cs.host, cs.port)

	resp, err := cs.client.http.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("create session: server returned %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}

func (cs *ChunkedSender) sendChunk(sessionID, fileID string, index int, data []byte) error {
	url := fmt.Sprintf("https://%s:%d/transfer/chunk/%s/%s/%d", cs.host, cs.port, sessionID, fileID, index)

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := cs.client.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("server returned %d: %s", resp.StatusCode, string(respBody))
	}
	return nil
}

// ResumeFileChunked queries the receiver for missing chunks and resends them.
func (cs *ChunkedSender) ResumeFileChunked(sessionID, fileID, filePath string, onProgress func(sent, total int64)) error {
	missing, err := cs.fetchMissingChunks(sessionID)
	if err != nil {
		return fmt.Errorf("fetch missing chunks: %w", err)
	}

	chunks, ok := missing[fileID]
	if !ok || len(chunks) == 0 {
		return nil // nothing to resend
	}

	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		return err
	}
	fileSize := stat.Size()

	var sent atomic.Int64
	var wg sync.WaitGroup
	errCh := make(chan error, len(chunks))
	sem := make(chan struct{}, cs.parallelism)

	for _, idx := range chunks {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int) {
			defer wg.Done()
			defer func() { <-sem }()

			offset := int64(idx) * int64(cs.chunkSize)
			size := int64(cs.chunkSize)
			if offset+size > fileSize {
				size = fileSize - offset
			}

			chunk := make([]byte, size)
			if _, err := f.ReadAt(chunk, offset); err != nil && err != io.EOF {
				errCh <- fmt.Errorf("read chunk %d: %w", idx, err)
				return
			}

			if err := cs.sendChunk(sessionID, fileID, idx, chunk); err != nil {
				errCh <- fmt.Errorf("send chunk %d: %w", idx, err)
				return
			}

			newSent := sent.Add(size)
			if onProgress != nil {
				onProgress(newSent, fileSize)
			}
		}(idx)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func (cs *ChunkedSender) fetchMissingChunks(sessionID string) (map[string][]int, error) {
	url := fmt.Sprintf("https://%s:%d/transfer/missing/%s", cs.host, cs.port, sessionID)
	resp, err := cs.client.http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result map[string][]int
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
