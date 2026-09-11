package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/estra/sparkx/internal/transfer"
)

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req transfer.SessionCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}

	if req.SessionID == "" || len(req.Files) == 0 {
		http.Error(w, `{"error":"session_id and files required"}`, http.StatusBadRequest)
		return
	}

	session := transfer.NewSession(req.SessionID, req.Files)
	s.transferMgr.CreateSession(session)

	// Pre-allocate files on disk.
	dir := filepath.Join(saveDir(), "chunked", req.SessionID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, `{"error":"cannot create session dir"}`, http.StatusInternalServerError)
		return
	}

	for _, f := range req.Files {
		fp := filepath.Join(dir, f.Name)
		out, err := os.Create(fp)
		if err != nil {
			s.logger.Error("pre-allocate file failed", "file", f.Name, "error", err)
			continue
		}
		if err := out.Truncate(f.Size); err != nil {
			s.logger.Error("truncate file failed", "file", f.Name, "error", err)
		}
		_ = out.Close()
	}

	s.logger.Info("chunked session created", "session_id", req.SessionID, "files", len(req.Files))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"session_id": req.SessionID, "status": "active"})
}

func (s *Server) handleChunk(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionID")
	fileID := r.PathValue("fileID")
	chunkIndexStr := r.PathValue("chunkIndex")

	chunkIndex, err := strconv.Atoi(chunkIndexStr)
	if err != nil {
		http.Error(w, `{"error":"invalid chunk index"}`, http.StatusBadRequest)
		return
	}

	session, ok := s.transferMgr.GetSession(sessionID)
	if !ok {
		http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		return
	}

	if session.Status == transfer.SessionCancelled {
		http.Error(w, `{"error":"session cancelled"}`, http.StatusGone)
		return
	}

	// Find the file in the session.
	var file *transfer.SessionFile
	for i := range session.Files {
		if session.Files[i].ID == fileID {
			file = &session.Files[i]
			break
		}
	}
	if file == nil {
		http.Error(w, `{"error":"file not found in session"}`, http.StatusNotFound)
		return
	}

	data, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"read body failed"}`, http.StatusInternalServerError)
		return
	}

	// Write chunk at correct offset using WriteAt.
	offset := int64(chunkIndex) * int64(file.ChunkSize)
	dir := filepath.Join(saveDir(), "chunked", sessionID)
	fp := filepath.Join(dir, file.Name)

	f, err := os.OpenFile(fp, os.O_WRONLY, 0600)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"open file: %s"}`, err), http.StatusInternalServerError)
		return
	}
	defer f.Close()

	if _, err := f.WriteAt(data, offset); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"write chunk: %s"}`, err), http.StatusInternalServerError)
		return
	}

	if err := session.MarkChunkReceived(fileID, chunkIndex, len(data)); err != nil {
		s.logger.Warn("mark chunk received", "error", err)
	}

	if session.IsComplete() {
		_ = s.transferMgr.CompleteSession(sessionID)
		s.logger.Info("chunked transfer complete", "session_id", sessionID)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleSessionMeta(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionID")
	session, ok := s.transferMgr.GetSession(sessionID)
	if !ok {
		http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(session)
}

func (s *Server) handleSessionProgress(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionID")
	session, ok := s.transferMgr.GetSession(sessionID)
	if !ok {
		http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		return
	}

	received, total := session.Progress()
	var pct float64
	if total > 0 {
		pct = float64(received) / float64(total) * 100
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"session_id":     sessionID,
		"status":         session.Status,
		"bytes_received": received,
		"bytes_total":    total,
		"percent":        pct,
	})
}

func (s *Server) handleMissingChunks(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionID")
	session, ok := s.transferMgr.GetSession(sessionID)
	if !ok {
		http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		return
	}

	result := make(map[string][]int)
	for _, f := range session.Files {
		missing := session.MissingChunks(f.ID)
		if len(missing) > 0 {
			result[f.ID] = missing
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (s *Server) handleCancelSession(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("sessionID")
	if err := s.transferMgr.CancelSession(sessionID); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%s"}`, err), http.StatusNotFound)
		return
	}

	// Clean up partial files.
	dir := filepath.Join(saveDir(), "chunked", sessionID)
	_ = os.RemoveAll(dir)

	s.transferMgr.RemoveSession(sessionID)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "cancelled"})
}
