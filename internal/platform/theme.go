package platform

import (
	"os"
	"path/filepath"
	"strings"
)

const themeFallbackAccent = "#ffffff"

// ThemeAccent is the active Omarchy accent.
func ThemeAccent() string {
	return ThemeColor("accent", themeFallbackAccent)
}

// ThemeColor reads one color role from the active Omarchy theme.
func ThemeColor(key, fallback string) string {
	var candidates []string
	if state := stateRoot(); state != "" {
		candidates = append(candidates, filepath.Join(state, "omarchy/current/theme/colors.toml"))
	}
	if home := homeDir(); home != "" {
		candidates = append(candidates, filepath.Join(home, ".config/omarchy/current/theme/colors.toml"))
	}
	for _, path := range candidates {
		if color, ok := colorIn(path, key); ok {
			return color
		}
	}
	return fallback
}

func stateRoot() string {
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return state
	}
	if home := homeDir(); home != "" {
		return filepath.Join(home, ".local", "state")
	}
	return ""
}

func homeDir() string {
	return os.Getenv("HOME")
}

func colorIn(path, wanted string) (string, bool) {
	text, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) != wanted {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		value = strings.Trim(value, `'`)
		if color, ok := ValidColor(value); ok {
			return color, true
		}
	}
	return "", false
}
