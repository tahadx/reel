package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

func writeTestSettings(t *testing.T, paths platform.Paths, settings map[string]any) {
	t.Helper()
	body, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Config, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRecentTakesSkipUntrimmedPartialAndQuarantined(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := platform.ForTest(root)
	writeTestSettings(t, paths, map[string]any{"outputDir": videos})

	for _, name := range []string{
		"reel-1.mp4",
		"reel-2-untrimmed.mp4",
		"reel-3.part.4242.mp4",
		"reel-4.capture.99.mp4",
		"reel-5.gif",
		"notes.txt",
	} {
		if err := os.WriteFile(filepath.Join(videos, name), []byte("take"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	app := New(paths)
	takes := app.recentTakes(10)
	if len(takes) != 2 {
		t.Fatalf("recent takes = %d, want 2: %+v", len(takes), takes)
	}
	seen := map[string]string{}
	for _, take := range takes {
		seen[filepath.Base(take.path)] = take.variant
	}
	if _, ok := seen["reel-1.mp4"]; !ok {
		t.Fatalf("ordinary take missing: %+v", seen)
	}
	if variant := seen["reel-5.gif"]; variant != "gif" {
		t.Fatalf("gif variant = %q, want gif", variant)
	}

	blocked := filepath.Join(videos, "reel-1.mp4")
	state.RecordQuarantine(paths, blocked, "countdown")
	if takes := app.recentTakes(10); len(takes) != 1 {
		t.Fatalf("quarantined take still listed: %+v", takes)
	}
	state.ClearQuarantine(paths, blocked)
	if takes := app.recentTakes(10); len(takes) != 2 {
		t.Fatalf("cleared quarantine did not restore the take: %+v", takes)
	}
}

func TestRecentJSONShape(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := platform.ForTest(root)
	writeTestSettings(t, paths, map[string]any{"outputDir": videos})
	if err := os.WriteFile(filepath.Join(videos, "reel-1.mp4"), []byte("take"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := New(paths)
	result := app.Recent(true, 10)
	document, ok := result.JSON.(map[string]any)
	if !ok {
		t.Fatalf("JSON = %#v, want object", result.JSON)
	}
	recordings, ok := document["recordings"].([]map[string]any)
	if !ok || len(recordings) != 1 {
		t.Fatalf("recordings = %#v", document["recordings"])
	}
	for _, key := range []string{"path", "preview", "duration", "size", "mtime", "variant", "exports"} {
		if _, ok := recordings[0][key]; !ok {
			t.Fatalf("recording missing %q: %#v", key, recordings[0])
		}
	}
}

func TestTakePreviewAdoptsTheOldCache(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := platform.ForTest(root)
	if err := os.MkdirAll(paths.Previews, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(videos, "reel-1.mp4")
	if err := os.WriteFile(file, []byte("take"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldCache := paths.CachePreviewPath(file)
	if err := os.MkdirAll(filepath.Dir(oldCache), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldCache, []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := New(paths)
	adopted, ok := app.takePreview(file)
	if !ok {
		t.Fatal("preview was not adopted")
	}
	if adopted != paths.PreviewPath(file) {
		t.Fatalf("adopted = %q, want %q", adopted, paths.PreviewPath(file))
	}
	if _, err := os.Stat(paths.PreviewPath(file)); err != nil {
		t.Fatalf("cached preview missing: %v", err)
	}
	if _, err := os.Stat(oldCache); !os.IsNotExist(err) {
		t.Fatalf("old cache preview still exists: %v", err)
	}
}

func TestInsideDir(t *testing.T) {
	cases := []struct {
		path string
		dir  string
		want bool
	}{
		{"/videos/reel.mp4", "/videos", true},
		{"/videos", "/videos", true},
		{"/videos-old/reel.mp4", "/videos", false},
		{"/other/reel.mp4", "/videos", false},
	}
	for _, test := range cases {
		if got := platform.InsideDir(test.path, test.dir); got != test.want {
			t.Errorf("platform.InsideDir(%q, %q) = %v, want %v", test.path, test.dir, got, test.want)
		}
	}
}
