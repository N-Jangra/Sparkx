package transfer

import (
	"compress/gzip"
	"io"
	"path/filepath"
	"strings"
)

// Extensions that are already compressed and should not be gzipped.
var alreadyCompressed = map[string]bool{
	".mp4":  true,
	".mkv":  true,
	".avi":  true,
	".mov":  true,
	".mp3":  true,
	".flac": true,
	".aac":  true,
	".ogg":  true,
	".zip":  true,
	".gz":   true,
	".bz2":  true,
	".xz":   true,
	".zst":  true,
	".7z":   true,
	".rar":  true,
	".tar.gz":  true,
	".tar.bz2": true,
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".webp": true,
	".webm": true,
	".woff": true,
	".woff2": true,
}

// Extensions that benefit from compression.
var compressible = map[string]bool{
	".txt":  true,
	".json": true,
	".xml":  true,
	".html": true,
	".css":  true,
	".js":   true,
	".csv":  true,
	".log":  true,
	".md":   true,
	".yaml": true,
	".yml":  true,
	".toml": true,
	".go":   true,
	".py":   true,
	".java": true,
	".c":    true,
	".h":    true,
	".cpp":  true,
	".rs":   true,
	".ts":   true,
	".tsx":  true,
	".jsx":  true,
	".svg":  true,
}

// ShouldCompress returns true if the file should be gzip compressed before transfer.
func ShouldCompress(filename string) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	if alreadyCompressed[ext] {
		return false
	}
	return compressible[ext]
}

// CompressStream wraps a writer with gzip compression.
func CompressStream(dst io.Writer) (*gzip.Writer, error) {
	return gzip.NewWriterLevel(dst, gzip.BestSpeed)
}

// DecompressStream wraps a reader with gzip decompression.
func DecompressStream(src io.Reader) (*gzip.Reader, error) {
	return gzip.NewReader(src)
}
