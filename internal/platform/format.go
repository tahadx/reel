package platform

import "fmt"

// FormatDuration renders whole seconds as HH:MM:SS.
func FormatDuration(total int64) string {
	return fmt.Sprintf("%02d:%02d:%02d", total/3600, (total%3600)/60, total%60)
}
