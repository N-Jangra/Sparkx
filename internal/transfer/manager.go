package transfer

import (
	"fmt"
	"sync"
)

// TransferManager manages active chunked transfer sessions.
type TransferManager struct {
	mu       sync.RWMutex
	sessions map[string]*TransferSession
}

func NewTransferManager() *TransferManager {
	return &TransferManager{
		sessions: make(map[string]*TransferSession),
	}
}

// CreateSession registers a new transfer session.
func (m *TransferManager) CreateSession(session *TransferSession) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[session.ID] = session
}

// GetSession returns a session by ID.
func (m *TransferManager) GetSession(id string) (*TransferSession, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	return s, ok
}

// CancelSession marks a session as cancelled.
func (m *TransferManager) CancelSession(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	s.Status = SessionCancelled
	return nil
}

// CompleteSession marks a session as complete.
func (m *TransferManager) CompleteSession(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return fmt.Errorf("session %s not found", id)
	}
	s.Status = SessionComplete
	return nil
}

// RemoveSession deletes a session.
func (m *TransferManager) RemoveSession(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
}

// ListSessions returns all active sessions.
func (m *TransferManager) ListSessions() []*TransferSession {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*TransferSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		result = append(result, s)
	}
	return result
}
