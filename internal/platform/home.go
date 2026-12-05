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

// DefaultOutputDir is ~/Videos/reel.
func DefaultOutputDir() string {
	return filepath.Join(UserVideosDir(), "reel")
}

// LegacyOutputDir is the pre-lowercase default. It is kept so an upgrade can
// rename the folder once.
func LegacyOutputDir() string {
	return filepath.Join(UserVideosDir(), "Reel")
}

// IsLegacyOutputDir reports whether path is the old default folder. A stored
// setting or an old --output-dir value that still says Reel keeps meaning "the
// default" after the rename, so a stale shell setting cannot recreate the old
// folder.
func IsLegacyOutputDir(path string) bool {
	return path == LegacyOutputDir()
}

// ResolveOutputDir resolves a configured recordings folder. An empty value and
// the old default both follow the current default.
func ResolveOutputDir(configured string) string {
	if configured == "" {
		return effectiveOutputDir()
	}
	path := ExpandHome(configured)
	if IsLegacyOutputDir(path) {
		return effectiveOutputDir()
	}
	return path
}

// effectiveOutputDir keeps reading the old folder while the one-time rename is
// still pending, so an active take never sees an empty history.
func effectiveOutputDir() string {
	legacy := LegacyOutputDir()
	current := DefaultOutputDir()
	if info, err := os.Stat(legacy); err == nil && info.IsDir() {
		if _, err := os.Stat(current); err != nil {
			return legacy
		}
	}
	return current
}
