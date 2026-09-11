package transfer

import "time"

// TransferStatus represents the state of a transfer.
type TransferStatus string

const (
	StatusPending  TransferStatus = "pending"
	StatusAccepted TransferStatus = "accepted"
	StatusComplete TransferStatus = "complete"
	StatusRejected TransferStatus = "rejected"
)

// TransferKind distinguishes file vs text transfers.
type TransferKind string

const (
	KindFile TransferKind = "file"
	KindText TransferKind = "text"
)

// FileInfo describes a single file in a transfer request.
type FileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// TransferRequest is sent by the sender to initiate a transfer.
type TransferRequest struct {
	ID        string         `json:"id"`
	Kind      TransferKind   `json:"kind"`
	Files     []FileInfo     `json:"files,omitempty"`
	Text      string         `json:"text,omitempty"`
	Status    TransferStatus `json:"status"`
	CreatedAt time.Time      `json:"created_at"`
}

// TransferResponse is returned after a transfer is created.
type TransferResponse struct {
	ID     string         `json:"id"`
	Status TransferStatus `json:"status"`
}
