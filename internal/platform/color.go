package platform

import "strings"

// ValidColor normalizes a project color to lowercase #rrggbb. Empty and junk
// return ok=false so the renderer can fall back to the live theme.
func ValidColor(color string) (string, bool) {
	raw := strings.TrimSpace(color)
	raw = strings.TrimPrefix(raw, "#")
	if len(raw) != 6 {
		return "", false
	}
	for _, ch := range raw {
		if !isHexDigit(ch) {
			return "", false
		}
	}
	return "#" + strings.ToLower(raw), true
}

func isHexDigit(ch rune) bool {
	return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}
