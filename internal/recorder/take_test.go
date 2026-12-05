package recorder

import (
	"testing"

	"github.com/tahadx/reel/internal/config"
)

func TestNeedsPointerTelemetry(t *testing.T) {
	tests := []struct {
		name   string
		cursor bool
		auto   bool
		effect string
		want   bool
	}{
		{"pointer recorded", true, false, "off", true},
		{"auto zoom", false, true, "off", true},
		{"click effect with pointer", true, false, "halo", true},
		{"click effect without pointer", false, false, "halo", false},
		{"everything off", false, false, "off", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			settings := &config.Settings{
				Cursor:       test.cursor,
				AutoZoom:     test.auto,
				ClickEffects: test.effect,
			}
			if got := needsPointerTelemetry(settings); got != test.want {
				t.Fatalf("needsPointerTelemetry() = %v, want %v", got, test.want)
			}
		})
	}
}
