package web

import (
	"io"
	"time"
)

const (
	minChunk   = 64 << 10
	startChunk = 512 << 10
	maxChunk   = 8 << 20
)

// adaptiveWriter batches small writes into chunks sized to the storage: larger
// while it keeps up, smaller when a chunk takes long enough to stall progress.
type adaptiveWriter struct {
	dst  io.Writer
	buf  []byte
	size int
	now  func() time.Time
}

func newAdaptiveWriter(dst io.Writer) *adaptiveWriter {
	return &adaptiveWriter{dst: dst, size: startChunk, now: time.Now}
}

func (w *adaptiveWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	if len(w.buf) < w.size {
		return len(p), nil
	}
	return len(p), w.Flush()
}

// Flush writes what is buffered and picks the next chunk size.
func (w *adaptiveWriter) Flush() error {
	if len(w.buf) == 0 {
		return nil
	}
	full := len(w.buf) >= w.size
	start := w.now()
	_, err := w.dst.Write(w.buf)
	w.buf = w.buf[:0]
	if took := w.now().Sub(start); full {
		switch {
		case took < 50*time.Millisecond && w.size < maxChunk:
			w.size *= 2
		case took > 250*time.Millisecond && w.size > minChunk:
			w.size /= 2
		}
	}
	return err
}
