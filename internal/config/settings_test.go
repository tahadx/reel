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

func TestReplayLengthPresetsAndCustomClamp(t *testing.T) {
	settings := DefaultSettings()
	settings.ReplayLength = "120"
	if got := settings.ReplayLengthSeconds(); got != 120 {
		t.Fatalf("preset seconds = %d, want 120", got)
	}
	settings.ReplayLength = "custom"
	settings.ReplaySeconds = 1
	if got := settings.ReplayLengthSeconds(); got != 2 {
		t.Fatalf("custom low clamp = %d, want 2", got)
	}
	settings.ReplaySeconds = 9000
	if got := settings.ReplayLengthSeconds(); got != 3600 {
		t.Fatalf("custom high clamp = %d, want 3600", got)
	}
	settings.ReplayLength = "stale"
	if got := settings.ReplayLengthSeconds(); got != 30 {
		t.Fatalf("unknown preset = %d, want 30", got)
	}
}

func TestReplayStorageAndSwitchCoercion(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	body := `{"replayBuffer":"on","replayStorage":"DISK","replaySeconds":"45","replayFps":"60"}`
	if err := os.WriteFile(paths.Config, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := LoadSettings(paths)
	if !settings.ReplayBuffer {
		t.Fatal("replayBuffer = false, want true")
	}
	if settings.ReplaySeconds != 45 {
		t.Fatalf("replaySeconds = %d, want 45", settings.ReplaySeconds)
	}
	if got := settings.ReplayStorageValue(); got != "disk" {
		t.Fatalf("storage = %q, want disk", got)
	}
	if settings.ReplayLength != "30" {
		t.Fatalf("default length = %q, want 30", settings.ReplayLength)
	}
	if got, err := settings.ReplayFrames(); err != nil || got != 60 {
		t.Fatalf("replay fps = %d, err = %v, want 60", got, err)
	}
}

func TestReplayFramesFollowRecordingByDefault(t *testing.T) {
	settings := DefaultSettings()
	if got, err := settings.ReplayFrames(); err != nil || got != 60 {
		t.Fatalf("default buffer fps = %d, err = %v, want the recording rate 60", got, err)
	}
	settings.FPS = 120
	if got, err := settings.ReplayFrames(); err != nil || got != 120 {
		t.Fatalf("matching buffer fps = %d, err = %v, want 120", got, err)
	}
	settings.ReplayFPS = 30
	if got, err := settings.ReplayFrames(); err != nil || got != 30 {
		t.Fatalf("pinned buffer fps = %d, err = %v, want 30", got, err)
	}
}

func TestReplayFramesRejectsUnsupportedRates(t *testing.T) {
	settings := DefaultSettings()
	settings.ReplayFPS = 24
	if _, err := settings.ReplayFrames(); err == nil {
		t.Fatal("an unsupported buffer frame rate was accepted")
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
