package platform

import "os"

// Notify sends a desktop notification when the user has them on.
func Notify(title, body, urgency string) {
	if os.Getenv("REEL_NO_NOTIFY") != "" {
		return
	}
	if !ToolAvailable("omarchy-notification-send") {
		return
	}
	args := []string{"-u", urgency, "-t", "5000", title}
	if body != "" {
		args = append(args, body)
	}
	_ = RunOK("omarchy-notification-send", args...)
}
