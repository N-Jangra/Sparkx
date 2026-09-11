package transfer

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// SessionStatus describes the state of a chunked transfer session.
type SessionStatus string

const (
	SessionActive    SessionStatus = "active"
	SessionComplete  SessionStatus = "complete"
	SessionCancelled SessionStatus = "cancelled"
	SessionFailed    SessionStatus = "failed"
)

// SessionFile describes a single file in a chunked session.
type SessionFile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	ChunkSize  int    `json:"chunk_size"`
	ChunkCount int    `json:"chunk_count"`
}

// TransferSession tracks a chunked file transfer.
type TransferSession struct {
	ID        string        `json:"id"`
	Files     []SessionFile `json:"files"`
	Status    SessionStatus `json:"status"`
	CreatedAt time.Time     `json:"created_at"`

	mu             sync.Mutex
	receivedChunks map[string]map[int]bool // fileID -> set of received chunk indices
	bytesReceived  atomic.Int64
	totalBytes     int64
}

// NewSession creates a new transfer session.
func NewSession(id string, files []SessionFile) *TransferSession {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	s := &TransferSession{
		ID:             id,
		Files:          files,
		Status:         SessionActive,
		CreatedAt:      time.Now().UTC(),
		receivedChunks: make(map[string]map[int]bool),
		totalBytes:     total,
	}
	for _, f := range files {
		s.receivedChunks[f.ID] = make(map[int]bool)
	}
	return s
}

// MarkChunkReceived marks a chunk as received. Returns error if already received.
func (s *TransferSession) MarkChunkReceived(fileID string, chunkIndex int, size int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	chunks, ok := s.receivedChunks[fileID]
	if !ok {
		return fmt.Errorf("unknown file %s", fileID)
	}
	if chunks[chunkIndex] {
		return fmt.Errorf("chunk %d already received for file %s", chunkIndex, fileID)
	}
	chunks[chunkIndex] = true
	s.bytesReceived.Add(int64(size))
	return nil
}

// IsComplete checks if all chunks for all files have been received.
func (s *TransferSession) IsComplete() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, f := range s.Files {
		chunks := s.receivedChunks[f.ID]
		if len(chunks) < f.ChunkCount {
			return false
		}
	}
	return true
}

// MissingChunks returns chunk indices not yet received for a file.
func (s *TransferSession) MissingChunks(fileID string) []int {
	s.mu.Lock()
	defer s.mu.Unlock()

	var file *SessionFile
	for i := range s.Files {
		if s.Files[i].ID == fileID {
			file = &s.Files[i]
			break
		}
	}
	if file == nil {
		return nil
	}

	chunks := s.receivedChunks[fileID]
	var missing []int
	for i := 0; i < file.ChunkCount; i++ {
		if !chunks[i] {
			missing = append(missing, i)
		}
	}
	return missing
}

// Progress returns bytes received and total bytes.
func (s *TransferSession) Progress() (received int64, total int64) {
	return s.bytesReceived.Load(), s.totalBytes
}

// ReceivedChunksForFile returns the set of received chunk indices.
func (s *TransferSession) ReceivedChunksForFile(fileID string) []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	chunks := s.receivedChunks[fileID]
	result := make([]int, 0, len(chunks))
	for idx := range chunks {
		result = append(result, idx)
	}
	return result
}
