package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/config"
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

func TestConfigSetWritesAJSONValue(t *testing.T) {
	svc := &Engine{Paths: platform.ForTest(t.TempDir())}
	if err := configSet(svc, "fps", "30"); err != nil {
		t.Fatal(err)
	}
	settings := config.LoadSettings(svc.Paths)
	if settings.FPS != 30 {
		t.Fatalf("fps = %d, want 30", settings.FPS)
	}

	if err := configSet(svc, "filenamePrefix", "Demo"); err != nil {
		t.Fatal(err)
	}
	settings = config.LoadSettings(svc.Paths)
	if settings.FilenamePrefix != "Demo" {
		t.Fatalf("filenamePrefix = %q, want Demo", settings.FilenamePrefix)
	}
	if settings.FPS != 30 {
		t.Fatalf("set lost the earlier key: %+v", settings)
	}
}

func TestConfigInitWritesDefaultsOnlyOnce(t *testing.T) {
	svc := &Engine{Paths: platform.ForTest(t.TempDir())}
	if err := configInit(svc); err != nil {
		t.Fatal(err)
	}
	if settings := config.LoadSettings(svc.Paths); settings.Quality != "very_high" {
		t.Fatalf("defaults were not written: %+v", settings)
	}

	if err := configSet(svc, "fps", "120"); err != nil {
		t.Fatal(err)
	}
	if err := configInit(svc); err != nil {
		t.Fatal(err)
	}
	if got := config.LoadSettings(svc.Paths).FPS; got != 120 {
		t.Fatalf("init overwrote the settings: fps = %d", got)
	}
}

func TestConfigPathAndShow(t *testing.T) {
	svc := &Engine{Paths: platform.ForTest(t.TempDir())}
	result := configPath(svc)
	if result.Text != svc.Paths.Config {
		t.Fatalf("path = %q, want %q", result.Text, svc.Paths.Config)
	}
	result = configShow(svc)
	if !result.Pretty {
		t.Fatal("config show should render pretty JSON")
	}
	if _, ok := result.JSON.(config.Settings); !ok {
		t.Fatalf("show JSON = %#v, want Settings", result.JSON)
	}
}

func TestConfigApplyRejectsNonObjects(t *testing.T) {
	svc := &Engine{Paths: platform.ForTest(t.TempDir())}
	for _, patch := range []string{"[]", "null", "not json"} {
		if err := configApply(svc, patch); err == nil ||
			!strings.Contains(err.Error(), "expects a JSON object") {
			t.Fatalf("apply(%q) error = %v", patch, err)
		}
	}
}

func TestConfigApplyMergesAnObject(t *testing.T) {
	svc := &Engine{Paths: platform.ForTest(t.TempDir())}
	if err := configSet(svc, "fps", "60"); err != nil {
		t.Fatal(err)
	}
	if err := configApply(svc, `{"fps":30,"cursor":false}`); err != nil {
		t.Fatal(err)
	}
	settings := config.LoadSettings(svc.Paths)
	if settings.FPS != 30 || settings.Cursor {
		t.Fatalf("apply did not merge: %+v", settings)
	}
}
