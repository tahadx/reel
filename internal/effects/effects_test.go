package effects

import (
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

func TestValidColor(t *testing.T) {
	tests := map[string]string{
		"#AABBCC":   "#aabbcc",
		"aabbcc":    "#aabbcc",
		" #123456 ": "#123456",
	}
	for input, want := range tests {
		got, ok := platform.ValidColor(input)
		if !ok || got != want {
			t.Fatalf("platform.ValidColor(%q) = %q, %v; want %q", input, got, ok, want)
		}
	}
	for _, input := range []string{"", "#abc", "#1234567", "gggggg"} {
		if _, ok := platform.ValidColor(input); ok {
			t.Fatalf("platform.ValidColor(%q) should fail", input)
		}
	}
}

func TestValidEffectStyle(t *testing.T) {
	tests := map[string]string{
		"ripple": "ripple",
		"HALO":   "halo",
		"pulse":  "off",
		"":       "off",
	}
	for input, want := range tests {
		if got := project.ValidEffectStyle(input); got != want {
			t.Fatalf("project.ValidEffectStyle(%q) = %q; want %q", input, got, want)
		}
	}
}

func TestSubtitleScript(t *testing.T) {
	ripples := Ripples{
		Enabled: true,
		Style:   "ripple",
		Color:   "#ff0000",
		Clicks:  []RippleClick{project.NewRippleClick(1, 100, 100)},
	}
	script, ok := SubtitleScript(ripples, 1920, 1080, 5, "")
	if !ok {
		t.Fatal("expected a script")
	}
	for _, want := range []string{"[Script Info]", "PlayResX: 1920", "Dialogue:", "Effect"} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q", want)
		}
	}
	if _, ok := SubtitleScript(Ripples{Enabled: false}, 1920, 1080, 5, ""); ok {
		t.Fatal("a disabled effect must not render")
	}
}

func TestASSFilter(t *testing.T) {
	got := ASSFilter("/tmp/it's here.ass")
	want := `ass=filename='/tmp/it\'s here.ass'`
	if got != want {
		t.Fatalf("ASSFilter = %q; want %q", got, want)
	}
}
