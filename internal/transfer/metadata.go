package transfer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// TransferMeta persists session state to disk for resume.
type TransferMeta struct {
	SessionID      string   `json:"session_id"`
	FileID         string   `json:"file_id"`
	FileName       string   `json:"file_name"`
	Size           int64    `json:"size"`
	ChunkSize      int      `json:"chunk_size"`
	ChunkCount     int      `json:"chunk_count"`
	ReceivedChunks []int    `json:"received_chunks"`
}

func metaDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/tmp/sparkx-meta"
	}
	return filepath.Join(home, ".sparkx", "meta")
}

func metaPath(sessionID, fileID string) string {
	return filepath.Join(metaDir(), fmt.Sprintf("%s-%s.json", sessionID, fileID))
}

// SaveMeta persists transfer metadata to disk.
func SaveMeta(m TransferMeta) error {
	dir := metaDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(metaPath(m.SessionID, m.FileID), data, 0600)
}

// LoadMeta loads transfer metadata from disk.
func LoadMeta(sessionID, fileID string) (TransferMeta, error) {
	data, err := os.ReadFile(metaPath(sessionID, fileID))
	if err != nil {
		return TransferMeta{}, err
	}
	var m TransferMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return TransferMeta{}, err
	}
	return m, nil
}

// DeleteMeta removes metadata file.
func DeleteMeta(sessionID, fileID string) error {
	return os.Remove(metaPath(sessionID, fileID))
}

// MissingFromMeta computes which chunks are still needed.
func MissingFromMeta(m TransferMeta) []int {
	received := make(map[int]bool, len(m.ReceivedChunks))
	for _, idx := range m.ReceivedChunks {
		received[idx] = true
	}
	var missing []int
	for i := 0; i < m.ChunkCount; i++ {
		if !received[i] {
			missing = append(missing, i)
		}
	}
	sort.Ints(missing)
	return missing
}
