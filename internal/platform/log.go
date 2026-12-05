package platform

import (
	"fmt"
	"os"
)

// Debugf prints a line when REEL_DEBUG is set.
func Debugf(format string, args ...any) {
	if os.Getenv("REEL_DEBUG") == "" {
		return
	}
	fmt.Fprintf(os.Stderr, "[reel] "+format+"\n", args...)
}
