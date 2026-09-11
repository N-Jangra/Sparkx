//go:build !windows && !darwin && !linux

package web

// ListApps returns empty list for unsupported platforms.
func ListApps() ([]AppInfo, error) {
	return []AppInfo{}, nil
}
