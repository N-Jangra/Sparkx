package identity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// How a device stands with this one.
const (
	Trusted = "trusted" // its code was checked before
	New     = "new"
	Changed = "changed" // a trusted name, but a different key
)

// Store remembers the devices the user has verified.
type Store struct {
	mu      sync.Mutex
	path    string
	devices map[string]string // fingerprint -> name
}

func NewStore(path string) *Store {
	s := &Store{path: path, devices: map[string]string{}}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &s.devices)
		if s.devices == nil {
			s.devices = map[string]string{}
		}
	}
	return s
}

func (s *Store) Status(fingerprint, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.devices[fingerprint]; ok && fingerprint != "" {
		return Trusted
	}
	for _, known := range s.devices {
		if strings.EqualFold(known, name) {
			return Changed
		}
	}
	return New
}

func (s *Store) Trust(fingerprint, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices[fingerprint] = name
	return s.save()
}

func (s *Store) Forget(fingerprint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.devices, fingerprint)
	return s.save()
}

// List returns a copy of the trusted devices.
func (s *Store) List() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.devices))
	for k, v := range s.devices {
		out[k] = v
	}
	return out
}

func (s *Store) save() error {
	data, err := json.MarshalIndent(s.devices, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o600)
}
