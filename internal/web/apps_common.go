package web

import (
	"archive/zip"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
)

// AppInfo represents an installed app that can be transferred.
type AppInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Size        int64  `json:"size"`
	Platform    string `json:"platform"`
	FileName    string `json:"file_name"`
	DownloadURL string `json:"download_url"`
	Path        string `json:"-"`
	IsDir       bool   `json:"-"`
}

// AppID returns a stable id from a path.
func AppID(path string) string {
	h := sha1.Sum([]byte(path))
	return hex.EncodeToString(h[:8])
}

// DirSize computes total size of a directory.
func DirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// ZipDir streams a zip of a directory to w.
func ZipDir(w io.Writer, dir string) error {
	zw := zip.NewWriter(w)
	defer zw.Close()
	return filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		fh, err := zip.FileInfoHeader(info)
		if err != nil {
			return nil
		}
		fh.Name = rel
		fh.Method = zip.Deflate
		wr, err := zw.CreateHeader(fh)
		if err != nil {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		_, _ = io.Copy(wr, f)
		return nil
	})
}
