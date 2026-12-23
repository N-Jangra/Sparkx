package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Sink stores received files directly at their final destination on the device
// running this server, so that a finished transfer really is a saved file.
type Sink interface {
	Create(relPath string) (SinkFile, error)
}

// SinkFile is one file being written. Commit publishes it and returns where it
// ended up; Abort discards it.
type SinkFile interface {
	io.Writer
	Commit() (string, error)
	Abort()
}

// DirSettings are the folders the host's own UI can change.
type DirSettings struct {
	Dir       string `json:"dir"`
	MediaDir  string `json:"media_dir"`
	MediaSave bool   `json:"media_save"`
}

// SwitchableDirSink is a DirSink whose folders can be changed at runtime.
type SwitchableDirSink struct {
	mu    sync.RWMutex
	cfg   DirSettings
	store string // file the settings are remembered in, if any
}

func NewSwitchableDirSink(dir string) *SwitchableDirSink {
	return &SwitchableDirSink{cfg: DirSettings{Dir: dir}}
}

// Persist restores the settings saved in path and keeps it up to date.
func (s *SwitchableDirSink) Persist(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store = path
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved DirSettings
	if json.Unmarshal(b, &saved) == nil && saved.Dir != "" {
		s.cfg = saved
	}
}

func (s *SwitchableDirSink) Settings() DirSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *SwitchableDirSink) Update(cfg DirSettings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	if s.store == "" {
		return
	}
	if b, err := json.Marshal(cfg); err == nil && os.MkdirAll(filepath.Dir(s.store), 0o700) == nil {
		_ = os.WriteFile(s.store, b, 0o600)
	}
}

var mediaExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true,
	".mp4": true, ".mkv": true, ".mov": true, ".avi": true, ".webm": true,
	".mp3": true, ".wav": true, ".flac": true, ".aac": true, ".ogg": true,
}

func (s *SwitchableDirSink) Create(relPath string) (SinkFile, error) {
	cfg := s.Settings()
	dir := cfg.Dir
	if cfg.MediaSave && cfg.MediaDir != "" && mediaExtensions[strings.ToLower(filepath.Ext(relPath))] {
		dir = cfg.MediaDir
	}
	return DirSink{Dir: func() string { return dir }}.Create(relPath)
}

// DirSink writes into a directory, using a .part file until the data is complete.
type DirSink struct{ Dir func() string }

type dirFile struct {
	*os.File
	final string
}

func (s DirSink) Create(relPath string) (SinkFile, error) {
	final := filepath.Join(s.Dir(), sanitizeRelPath(relPath))
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(filepath.Dir(final), ".sparkx-*.part")
	if err != nil {
		return nil, err
	}
	return &dirFile{File: f, final: final}, nil
}

var commitMu sync.Mutex

// Commit never overwrites an existing file; it picks "name (1).ext" instead.
func (f *dirFile) Commit() (string, error) {
	if err := f.Close(); err != nil {
		f.Abort()
		return "", err
	}
	commitMu.Lock()
	defer commitMu.Unlock()
	ext := filepath.Ext(f.final)
	stem := strings.TrimSuffix(f.final, ext)
	path := f.final
	for i := 1; ; i++ {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			break
		}
		path = fmt.Sprintf("%s (%d)%s", stem, i, ext)
	}
	_ = os.Chmod(f.Name(), 0o644)
	if err := os.Rename(f.Name(), path); err != nil {
		f.Abort()
		return "", err
	}
	return path, nil
}

func (f *dirFile) Abort() {
	_ = f.Close()
	_ = os.Remove(f.Name())
}

// LocalIPTowards returns the local address used to reach host. Unlike
// enumerating interfaces this also works on Android. No packets are sent.
func LocalIPTowards(host string) string {
	c, err := net.Dial("udp", net.JoinHostPort(host, "9"))
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}
