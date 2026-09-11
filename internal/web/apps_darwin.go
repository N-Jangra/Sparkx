//go:build darwin

package web

import (
	"os"
	"path/filepath"
)

// ListApps returns user-installed apps on macOS.
func ListApps() ([]AppInfo, error) {
	var roots []string
	roots = append(roots, "/Applications")
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Applications"))
	}

	var apps []AppInfo
	for _, root := range roots {
		matches, _ := filepath.Glob(filepath.Join(root, "*.app"))
		for _, p := range matches {
			name := filepath.Base(p)
			size := DirSize(p)
			apps = append(apps, AppInfo{
				Name:     name[:len(name)-len(".app")],
				Version:  "",
				Size:     size,
				Platform: "darwin",
				FileName: name + ".zip",
				Path:     p,
				IsDir:    true,
			})
		}
	}
	return apps, nil
}
