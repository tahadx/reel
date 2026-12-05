package history

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

func TestTrashMissingTakeRemovesItsPreviews(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := platform.ForTest(root)
	writeTestSettings(t, paths, map[string]any{"outputDir": videos})

	file := filepath.Join(videos, "reel-1.mp4")
	cached := paths.PreviewPath(file)
	oldCache := paths.CachePreviewPath(file)
	legacy := platform.LegacyPreviewPath(file)
	for _, path := range []string{cached, oldCache, legacy} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("jpg"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := New(paths).Trash(file); err != nil {
		t.Fatalf("a missing take should still be removable: %v", err)
	}
	for _, path := range []string{cached, oldCache, legacy} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("preview %q still exists: %v", path, err)
		}
	}
}

func TestTrashMissingPathOutsideRecordingsIsRefused(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	elsewhere := filepath.Join(root, "elsewhere")
	for _, dir := range []string{videos, elsewhere} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	paths := platform.ForTest(root)
	writeTestSettings(t, paths, map[string]any{"outputDir": videos})

	outside := filepath.Join(elsewhere, "missing.mp4")
	legacy := platform.LegacyPreviewPath(outside)
	if err := os.WriteFile(legacy, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := New(paths).Trash(outside); err == nil {
		t.Fatal("a missing path outside recordings should be refused")
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("refused trash removed the preview: %v", err)
	}
}
