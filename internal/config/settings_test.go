package config

import (
	"os"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

func TestLoadSettingsCoercesShellText(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	body := `{"fps":"30","cursor":"off","zoomFollow":"push","countdown":"5","quality":8000}`
	if err := os.WriteFile(paths.Config, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	settings := LoadSettings(paths)
	if settings.FPS != 30 {
		t.Errorf("fps = %d, want 30", settings.FPS)
	}
	if settings.Cursor {
		t.Error("cursor = true, want false")
	}
	if settings.FollowPointer {
		t.Error("zoomFollow = follow, want push")
	}
	if settings.Countdown != 5 {
		t.Errorf("countdown = %d, want 5", settings.Countdown)
	}
	if settings.Quality != "8000" {
		t.Errorf("quality = %q, want the legacy numeric word", settings.Quality)
	}
}

func TestApplySettingsOverlaysThePatch(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := SaveSettings(paths, Settings{FPS: 60, OutputDir: "/videos"}); err != nil {
		t.Fatal(err)
	}
	settings, err := ApplySettings(paths, map[string]any{"fps": 30, "cursor": false})
	if err != nil {
		t.Fatal(err)
	}
	if settings.FPS != 30 {
		t.Fatalf("fps = %d, want 30", settings.FPS)
	}
	if settings.OutputDir != "/videos" {
		t.Fatalf("outputDir = %q, want /videos", settings.OutputDir)
	}
	if settings.Cursor {
		t.Fatal("cursor = true, want false")
	}
}

func TestSettingsKeepUnknownKeys(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	body := `{"fps":30,"futureOption":{"enabled":true}}`
	if err := os.WriteFile(paths.Config, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := LoadSettings(paths)
	if err := SaveSettings(paths, settings); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadSettings(paths)
	if _, ok := reloaded.Extra["futureOption"]; !ok {
		t.Fatalf("unknown key was dropped: %#v", reloaded.Extra)
	}
}

func TestAutoZoomPrefersThePanelKey(t *testing.T) {
	off := false
	cases := []struct {
		name     string
		settings Settings
		want     bool
	}{
		{"panel off wins over legacy on", Settings{AutoZoom: true, ZoomOnClicks: &off}, false},
		{"legacy on is read", Settings{AutoZoom: true}, true},
		{"stale build keys disable legacy", Settings{AutoZoom: true, Extra: map[string]any{"autoZoomMode": "x"}}, false},
	}
	for _, test := range cases {
		if got := test.settings.AutoZoomOn(); got != test.want {
			t.Errorf("%s: AutoZoomOn = %t, want %t", test.name, got, test.want)
		}
	}
}

func TestDefaultSettingsRoundTrip(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := SaveSettings(paths, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings(paths); got.FPS != 60 || got.Quality != "very_high" {
		t.Fatalf("round trip lost defaults: %+v", got)
	}
}
