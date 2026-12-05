package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

func TestParseConfigValue(t *testing.T) {
	cases := []struct {
		raw  string
		want any
	}{
		{"60", json.Number("60")},
		{"true", true},
		{"null", nil},
		{`"on"`, "on"},
		{"plain text", "plain text"},
		{`{"a":1}`, map[string]any{"a": json.Number("1")}},
	}
	for _, test := range cases {
		if got := parseConfigValue(test.raw); !reflect.DeepEqual(got, test.want) {
			t.Errorf("parseConfigValue(%q) = %#v, want %#v", test.raw, got, test.want)
		}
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

func TestConfigSetWritesAJSONValue(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	app := New(paths)
	if _, err := app.Config(Args{Action: Set, Key: "fps", Value: "30"}); err != nil {
		t.Fatal(err)
	}
	settings := LoadSettings(paths)
	if settings.FPS != 30 {
		t.Fatalf("fps = %d, want 30", settings.FPS)
	}

	if _, err := app.Config(Args{Action: Set, Key: "filenamePrefix", Value: "Demo"}); err != nil {
		t.Fatal(err)
	}
	settings = LoadSettings(paths)
	if settings.FilenamePrefix != "Demo" {
		t.Fatalf("filenamePrefix = %q, want Demo", settings.FilenamePrefix)
	}
	if settings.FPS != 30 {
		t.Fatalf("set lost the earlier key: %+v", settings)
	}
}

func TestConfigInitWritesDefaultsOnlyOnce(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	app := New(paths)
	if _, err := app.Config(Args{Action: Init}); err != nil {
		t.Fatal(err)
	}
	if settings := LoadSettings(paths); settings.Quality != "very_high" {
		t.Fatalf("defaults were not written: %+v", settings)
	}

	if _, err := app.Config(Args{Action: Set, Key: "fps", Value: "120"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Config(Args{Action: Init}); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings(paths).FPS; got != 120 {
		t.Fatalf("init overwrote the settings: fps = %d", got)
	}
}

func TestConfigPathAndShow(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	app := New(paths)
	result, err := app.Config(Args{Action: Path})
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != paths.Config {
		t.Fatalf("path = %q, want %q", result.Text, paths.Config)
	}
	result, err = app.Config(Args{Action: Show})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Pretty {
		t.Fatal("config show should render pretty JSON")
	}
	if _, ok := result.JSON.(Settings); !ok {
		t.Fatalf("show JSON = %#v, want Settings", result.JSON)
	}
}

func TestConfigApplyRejectsNonObjects(t *testing.T) {
	app := New(platform.ForTest(t.TempDir()))
	for _, patch := range []string{"[]", "null", "not json"} {
		if _, err := app.Config(Args{Action: Apply, Patch: patch}); err == nil ||
			!strings.Contains(err.Error(), "expects a JSON object") {
			t.Fatalf("apply(%q) error = %v", patch, err)
		}
	}
}

func TestConfigApplyMergesAnObject(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	app := New(paths)
	if _, err := app.Config(Args{Action: Set, Key: "fps", Value: "60"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Config(Args{Action: Apply, Patch: `{"fps":30,"cursor":false}`}); err != nil {
		t.Fatal(err)
	}
	settings := LoadSettings(paths)
	if settings.FPS != 30 || settings.Cursor {
		t.Fatalf("apply did not merge: %+v", settings)
	}
}
