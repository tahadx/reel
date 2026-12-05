package capture

import (
	"encoding/json"
	"os"

	"github.com/tahadx/reel/internal/platform"
)

// Monitors reads the compositor's outputs.
func Monitors() []Monitor {
	text, err := platform.RunStdout("hyprctl", "monitors", "-j")
	if err != nil {
		platform.Debugf("target: hyprctl monitors failed")
		return nil
	}
	var monitors []Monitor
	if err := json.Unmarshal([]byte(text), &monitors); err != nil {
		platform.Debugf("target: cannot parse monitors: " + err.Error())
		return nil
	}
	return monitors
}

// Clients reads the compositor's windows.
func Clients() []Client {
	text, err := platform.RunStdout("hyprctl", "clients", "-j")
	if err != nil {
		return nil
	}
	var clients []Client
	if err := json.Unmarshal([]byte(text), &clients); err != nil {
		return nil
	}
	return clients
}

// FocusedMonitor is the name of the focused output, when there is one.
func FocusedMonitor() (string, bool) {
	for _, monitor := range Monitors() {
		if monitor.Focused && monitor.Name != "" {
			return monitor.Name, true
		}
	}
	return "", false
}

// KMSConnector reports whether /sys/class/drm lists the connector a monitor
// is named after. ok=false means the directory could not be read.
func KMSConnector(name string) (present, ok bool) {
	entries, err := os.ReadDir("/sys/class/drm")
	if err != nil {
		return false, false
	}
	for _, entry := range entries {
		if ConnectorEntryMatches(entry.Name(), name) {
			return true, true
		}
	}
	return false, true
}
