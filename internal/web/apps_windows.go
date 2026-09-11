//go:build windows

package web

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// ListApps returns user-installed apps on Windows using HKCU uninstall registry.
func ListApps() ([]AppInfo, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.READ)
	if err != nil {
		return nil, nil
	}
	defer key.Close()

	names, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil, nil
	}

	var apps []AppInfo
	for _, n := range names {
		sub, err := registry.OpenKey(key, n, registry.READ)
		if err != nil {
			continue
		}
		displayName, _, _ := sub.GetStringValue("DisplayName")
		displayVer, _, _ := sub.GetStringValue("DisplayVersion")
		displayIcon, _, _ := sub.GetStringValue("DisplayIcon")
		installLoc, _, _ := sub.GetStringValue("InstallLocation")
		sub.Close()

		if displayName == "" {
			continue
		}

		path := parseWinPath(displayIcon)
		if path == "" && installLoc != "" {
			path = findExe(installLoc)
		}
		if path == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}

		apps = append(apps, AppInfo{
			Name:     displayName,
			Version:  displayVer,
			Size:     info.Size(),
			Platform: "windows",
			FileName: filepath.Base(path),
			Path:     path,
			IsDir:    false,
		})
	}
	return apps, nil
}

func parseWinPath(v string) string {
	if v == "" {
		return ""
	}
	// Strip ,0 or ,1 suffixes
	if idx := strings.LastIndex(v, ","); idx > 0 {
		v = v[:idx]
	}
	v = strings.Trim(v, "\"")
	if _, err := os.Stat(v); err == nil {
		return v
	}
	return ""
}

func findExe(dir string) string {
	var found string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(path), ".exe") {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if found != "" {
		return found
	}
	return ""
}
