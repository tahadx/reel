package project

import "strings"

// EffectStyles are the click-effect styles the panel and project accept.
var EffectStyles = []string{"ripple", "halo"}

const (
	fallbackAccent = "#ffffff"
	kappa          = 0.5522847498307936
)

// ValidEffectStyle keeps a style inside the contract. Anything unknown,
// including the off switch, reads as off.
func ValidEffectStyle(style string) string {
	style = strings.ToLower(strings.TrimSpace(style))
	for _, known := range EffectStyles {
		if known == style {
			return known
		}
	}
	return "off"
}
