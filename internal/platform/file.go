package platform

import (
	"bytes"
	"os"
)

// ReadBounded reads a regular file no larger than limit.
func ReadBounded(path string, limit int64) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, false
	}
	text, err := os.ReadFile(path)
	if err != nil || int64(len(text)) > limit {
		return nil, false
	}
	return bytes.TrimSpace(text), true
}

// IsRegularFile reports a path that exists as a regular file.
func IsRegularFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
