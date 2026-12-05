package media

import (
	"testing"

	"github.com/tahadx/reel/internal/project"
)

func TestPresetProperties(t *testing.T) {
	tests := []struct {
		value     string
		key       string
		aspect    string
		width     uint32
		height    uint32
		canvas    bool
		container bool
		crf       string
		ext       string
	}{
		{value: "vertical", key: "vertical", aspect: "9:16", width: 1080, height: 1920, canvas: true, crf: "20", ext: "mp4"},
		{value: "square", key: "square", aspect: "1:1", width: 1080, height: 1080, canvas: true, crf: "20", ext: "mp4"},
		{value: "portrait", key: "portrait", aspect: "4:5", width: 1080, height: 1350, canvas: true, crf: "20", ext: "mp4"},
		{value: "mp4", key: "mp4", aspect: "source", width: 0, height: 0, container: true, crf: "20", ext: "mp4"},
		{value: "mkv", key: "mkv", aspect: "source", width: 0, height: 0, container: true, crf: "20", ext: "mkv"},
		{value: "gif", key: "gif", aspect: "source", width: 720, height: 720, crf: "20", ext: "gif"},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			preset, ok := ParsePreset(tt.value)
			if !ok {
				t.Fatalf("ParsePreset(%q) failed", tt.value)
			}
			if preset.Key() != tt.key || preset.Aspect() != tt.aspect {
				t.Fatalf("key/aspect = %q/%q", preset.Key(), preset.Aspect())
			}
			width, height := preset.Dimensions()
			if width != tt.width || height != tt.height {
				t.Fatalf("dimensions = %d,%d", width, height)
			}
			if preset.UsesCanvas() != tt.canvas || preset.IsContainer() != tt.container {
				t.Fatalf("canvas/container = %v/%v", preset.UsesCanvas(), preset.IsContainer())
			}
			if preset.CRF() != tt.crf || preset.Extension() != tt.ext {
				t.Fatalf("crf/ext = %q/%q", preset.CRF(), preset.Extension())
			}
		})
	}
}

func TestCanvasPlan(t *testing.T) {
	preset, _ := ParsePreset("vertical")
	canvas := project.DefaultCanvas()
	canvas.Padding = "medium"
	plan := Plan(1920, 1080, preset, canvas)
	if plan.CanvasWidth != 1080 || plan.CanvasHeight != 1920 {
		t.Fatalf("canvas = %dx%d", plan.CanvasWidth, plan.CanvasHeight)
	}
	if plan.FitWidth%2 != 0 || plan.FitHeight%2 != 0 {
		t.Fatalf("fit is not even: %dx%d", plan.FitWidth, plan.FitHeight)
	}
	if plan.X != (1080-plan.FitWidth)/2 || plan.Y != (1920-plan.FitHeight)/2 {
		t.Fatalf("not centred: %d,%d", plan.X, plan.Y)
	}
	if plan.FitWidth > 1080 || plan.FitHeight > 1920 {
		t.Fatalf("fit exceeds canvas: %dx%d", plan.FitWidth, plan.FitHeight)
	}
}

func TestPlainSize(t *testing.T) {
	preset, _ := ParsePreset("gif")
	width, height := PlainSize(1920, 1080, preset)
	if width != 720 || height != 406 {
		t.Fatalf("gif size = %dx%d; want 720x406", width, height)
	}
	preset, _ = ParsePreset("mp4")
	width, height = PlainSize(1921, 1081, preset)
	if width != 1922 || height != 1082 {
		t.Fatalf("container size = %dx%d; want even edges", width, height)
	}
}

func TestVariantOf(t *testing.T) {
	tests := map[string]Preset{
		"/v/reel-1.vertical.mp4": PresetVertical,
		"/v/reel-1.square.mp4":   PresetSquare,
		"/v/reel-1.mp4.mkv":      PresetMkv,
		"/v/reel-1.gif":          PresetGif,
	}
	for name, want := range tests {
		got, ok := VariantOf(name)
		if !ok || got != want {
			t.Fatalf("VariantOf(%q) = %v, %v; want %v", name, got, ok, want)
		}
	}
	if _, ok := VariantOf("/v/reel-1.mp4"); ok {
		t.Fatal("a plain take must not look like a variant")
	}
}
