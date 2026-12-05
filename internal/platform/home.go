package platform

import (
	"os"
	"path/filepath"
	"strings"
)

// ExpandHome expands a leading ~ or ~/ in a configured path.
func ExpandHome(raw string) string {
	home := os.Getenv("HOME")
	if home == "" {
		home = "/tmp"
	}
	if raw == "~" {
		return home
	}
	if rest, found := strings.CutPrefix(raw, "~/"); found {
		return filepath.Join(home, rest)
	}
	return raw
}

// UserVideosDir is the XDG videos directory, falling back to ~/Videos.
func UserVideosDir() string {
	if dir := os.Getenv("XDG_VIDEOS_DIR"); dir != "" {
		return dir
	}
	home := os.Getenv("HOME")
	if home == "" {
		home = "/tmp"
	}
	userDirs := filepath.Join(home, ".config", "user-dirs.dirs")
	if text, err := os.ReadFile(userDirs); err == nil {
		for _, line := range strings.Split(string(text), "\n") {
			line = strings.TrimSpace(line)
			value, found := strings.CutPrefix(line, "XDG_VIDEOS_DIR=")
			if !found {
				continue
			}
			value = strings.Trim(value, `"`)
			value = strings.ReplaceAll(value, "$HOME", home)
			if value != "" {
				return value
			}
		}
	}
	return filepath.Join(home, "Videos")
}

// DefaultOutputDir is ~/Videos/Reel.
func DefaultOutputDir() string {
	return filepath.Join(UserVideosDir(), "Reel")
}
