//go:build linux

package web

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// ListApps returns user-installed apps on Linux from ~/.local/share/applications.
func ListApps() ([]AppInfo, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil
	}
	root := filepath.Join(home, ".local", "share", "applications")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, nil
	}

	var apps []AppInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".desktop") {
			continue
		}
		path := filepath.Join(root, e.Name())
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		var name, execPath string
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(line, "Name=") && name == "" {
				name = strings.TrimPrefix(line, "Name=")
			}
			if strings.HasPrefix(line, "Exec=") && execPath == "" {
				execPath = strings.TrimPrefix(line, "Exec=")
				if idx := strings.IndexAny(execPath, " "); idx > 0 {
					execPath = execPath[:idx]
				}
				execPath = strings.Trim(execPath, "\"")
			}
		}
		_ = f.Close()
		if execPath == "" || !filepath.IsAbs(execPath) {
			continue
		}
		info, err := os.Stat(execPath)
		if err != nil {
			continue
		}
		if name == "" {
			name = strings.TrimSuffix(e.Name(), ".desktop")
		}
		apps = append(apps, AppInfo{
			Name:     name,
			Version:  "",
			Size:     info.Size(),
			Platform: "linux",
			FileName: filepath.Base(execPath),
			Path:     execPath,
			IsDir:    false,
		})
	}
	return apps, nil
}
