package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/estra/sparkx/internal/transfer"
)

// TransferStore holds in-memory transfer queue.
type TransferStore struct {
	mu        sync.RWMutex
	transfers map[string]*pendingTransfer
}

type pendingTransfer struct {
	request transfer.TransferRequest
	files   map[string]string // filename -> temp path
	text    string
}

func NewTransferStore() *TransferStore {
	return &TransferStore{
		transfers: make(map[string]*pendingTransfer),
	}
}

func (ts *TransferStore) Put(pt *pendingTransfer) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.transfers[pt.request.ID] = pt
}

func (ts *TransferStore) Get(id string) (*pendingTransfer, bool) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	pt, ok := ts.transfers[id]
	return pt, ok
}

func (ts *TransferStore) SetStatus(id string, status transfer.TransferStatus) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	pt, ok := ts.transfers[id]
	if !ok {
		return false
	}
	pt.request.Status = status
	return true
}

func (ts *TransferStore) Delete(id string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if pt, ok := ts.transfers[id]; ok {
		for _, path := range pt.files {
			_ = os.Remove(path)
		}
	}
	delete(ts.transfers, id)
}

func generateID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func saveDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/sparkx-transfers"
	}
	return filepath.Join(home, ".sparkx", "transfers")
}

// handleSend accepts multipart file uploads.
func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		http.Error(w, `{"error":"invalid multipart form"}`, http.StatusBadRequest)
		return
	}

	id := generateID()
	dir := filepath.Join(saveDir(), id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, `{"error":"cannot create storage dir"}`, http.StatusInternalServerError)
		return
	}

	files := make(map[string]string)
	var fileInfos []transfer.FileInfo

	for _, headers := range r.MultipartForm.File {
		for _, fh := range headers {
			savedPath, size, err := saveUploadedFile(fh, dir)
			if err != nil {
				s.logger.Error("failed to save uploaded file", "file", fh.Filename, "error", err)
				continue
			}
			files[fh.Filename] = savedPath
			fileInfos = append(fileInfos, transfer.FileInfo{Name: fh.Filename, Size: size})
		}
	}

	if len(files) == 0 {
		http.Error(w, `{"error":"no files uploaded"}`, http.StatusBadRequest)
		return
	}

	pt := &pendingTransfer{
		request: transfer.TransferRequest{
			ID:        id,
			Kind:      transfer.KindFile,
			Files:     fileInfos,
			Status:    transfer.StatusPending,
			CreatedAt: time.Now().UTC(),
		},
		files: files,
	}
	s.transfers.Put(pt)

	s.logger.Info("transfer received", "id", id, "file_count", len(files))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transfer.TransferResponse{ID: id, Status: transfer.StatusPending})
}

func saveUploadedFile(fh *multipart.FileHeader, dir string) (string, int64, error) {
	src, err := fh.Open()
	if err != nil {
		return "", 0, err
	}
	defer src.Close()

	destPath := filepath.Join(dir, filepath.Base(fh.Filename))
	dest, err := os.Create(destPath)
	if err != nil {
		return "", 0, err
	}
	defer dest.Close()

	n, err := io.Copy(dest, src)
	return destPath, n, err
}

// handleText accepts plain text and stores it.
func (s *Server) handleText(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text == "" {
		http.Error(w, `{"error":"text field required"}`, http.StatusBadRequest)
		return
	}

	id := generateID()
	pt := &pendingTransfer{
		request: transfer.TransferRequest{
			ID:        id,
			Kind:      transfer.KindText,
			Text:      body.Text,
			Status:    transfer.StatusPending,
			CreatedAt: time.Now().UTC(),
		},
		text: body.Text,
	}
	s.transfers.Put(pt)

	s.logger.Info("text transfer received", "id", id, "length", len(body.Text))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transfer.TransferResponse{ID: id, Status: transfer.StatusPending})
}

// handleAccept marks a transfer as accepted.
func (s *Server) handleAccept(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.transfers.SetStatus(id, transfer.StatusAccepted) {
		http.Error(w, `{"error":"transfer not found"}`, http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(transfer.TransferResponse{ID: id, Status: transfer.StatusAccepted})
}

// handleReceive streams file data or returns text for a given transfer.
func (s *Server) handleReceive(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pt, ok := s.transfers.Get(id)
	if !ok {
		http.Error(w, `{"error":"transfer not found"}`, http.StatusNotFound)
		return
	}

	if pt.request.Status != transfer.StatusAccepted && pt.request.Status != transfer.StatusPending {
		http.Error(w, fmt.Sprintf(`{"error":"transfer status is %s"}`, pt.request.Status), http.StatusConflict)
		return
	}

	if pt.request.Kind == transfer.KindText {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(pt.text))
		s.transfers.SetStatus(id, transfer.StatusComplete)
		return
	}

	// For file transfers, serve the first file (multi-file handled later via chunking).
	for filename, path := range pt.files {
		f, err := os.Open(path)
		if err != nil {
			http.Error(w, `{"error":"file read error"}`, http.StatusInternalServerError)
			return
		}
		defer f.Close()

		stat, _ := f.Stat()
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", stat.Size()))
		_, _ = io.Copy(w, f)
		s.transfers.SetStatus(id, transfer.StatusComplete)
		return
	}

	http.Error(w, `{"error":"no files in transfer"}`, http.StatusInternalServerError)
}
