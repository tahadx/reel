package migrate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

func testPaths(t *testing.T) (string, platform.Paths) {
	t.Helper()
	root := t.TempDir()
	paths := platform.ForTest(root)
	for _, dir := range []string{paths.Previews, paths.LegacyPreviews, paths.Saves} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return root, paths
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readDocument(t *testing.T, path string) map[string]any {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		t.Fatal(err)
	}
	return document
}

func TestATakeMovesWithItsPreviewAndStatePaths(t *testing.T) {
	root, paths := testPaths(t)
	legacy := filepath.Join(root, "Videos", "Reel")
	current := filepath.Join(root, "Videos", "reel")

	take := filepath.Join(legacy, "reel-1.mp4")
	writeFile(t, take, "take")
	writeFile(t, filepath.Join(legacy, ".reel", "reel-1.project.json"), "{}")
	preview := paths.PreviewPath(take)
	writeFile(t, preview, "jpg")
	cachePreview := paths.CachePreviewPath(take)
	writeFile(t, cachePreview, "cache-jpg")
	canonical, ok := canonicalize(take)
	if !ok {
		t.Fatal("cannot canonicalize the take")
	}

	writeFile(t, paths.State, `{"status":"idle","file":`+quote(take)+`,"pendingCapture":`+quote(filepath.Join(legacy, "reel-missing.mp4"))+`}`)
	writeFile(t, paths.Last, `{"path":`+quote(take)+`,"preview":`+quote(preview)+`}`)
	writeFile(t, paths.Pending, `{"version":1,"captures":[{"path":`+quote(canonical)+`,"reason":"countdown"}]}`)
	writeFile(t, paths.Config, `{"outputDir":`+quote(legacy)+`,"fps":60}`)

	migrate(paths, legacy, current, legacy)

	if isDir(legacy) {
		t.Fatal("the old folder still exists")
	}
	if !platform.IsRegularFile(filepath.Join(current, "reel-1.mp4")) {
		t.Fatal("the take did not move")
	}
	if !platform.IsRegularFile(filepath.Join(current, ".reel", "reel-1.project.json")) {
		t.Fatal("the sidecar did not move")
	}
	movedTake := filepath.Join(current, "reel-1.mp4")
	movedPreview := paths.PreviewPath(movedTake)
	if !platform.IsRegularFile(movedPreview) {
		t.Fatal("the preview did not move to the new key")
	}
	if platform.IsRegularFile(preview) {
		t.Fatal("the old preview key still exists")
	}
	movedCache := paths.CachePreviewPath(movedTake)
	if !platform.IsRegularFile(movedCache) {
		t.Fatal("the cache preview did not move to the new key")
	}
	if platform.IsRegularFile(cachePreview) {
		t.Fatal("the old cache preview key still exists")
	}

	takeState := readDocument(t, paths.State)
	if takeState["file"] != movedTake {
		t.Fatalf("state file = %v, want %q", takeState["file"], movedTake)
	}
	if takeState["pendingCapture"] != filepath.Join(current, "reel-missing.mp4") {
		t.Fatalf("pendingCapture = %v", takeState["pendingCapture"])
	}
	last := readDocument(t, paths.Last)
	if last["path"] != movedTake {
		t.Fatalf("last path = %v, want %q", last["path"], movedTake)
	}
	if last["preview"] != movedPreview {
		t.Fatalf("last preview = %v, want %q", last["preview"], movedPreview)
	}
	pending := readDocument(t, paths.Pending)
	captures, ok := pending["captures"].([]any)
	if !ok || len(captures) != 1 {
		t.Fatalf("captures = %#v", pending["captures"])
	}
	capture, ok := captures[0].(map[string]any)
	if !ok {
		t.Fatalf("capture = %#v", captures[0])
	}
	movedCanonical, ok := canonicalize(movedTake)
	if !ok {
		t.Fatal("cannot canonicalize the moved take")
	}
	if capture["path"] != movedCanonical {
		t.Fatalf("pending path = %v, want %q", capture["path"], movedCanonical)
	}
	settings := readDocument(t, paths.Config)
	if settings["outputDir"] != "" {
		t.Fatalf("outputDir = %v, want empty", settings["outputDir"])
	}
	if settings["fps"] != json.Number("60") {
		t.Fatalf("fps = %v, want 60", settings["fps"])
	}
}

func TestACustomFolderIsLeftAlone(t *testing.T) {
	root, paths := testPaths(t)
	legacy := filepath.Join(root, "Videos", "Reel")
	current := filepath.Join(root, "Videos", "reel")
	take := filepath.Join(legacy, "reel-1.mp4")
	writeFile(t, take, "take")
	custom := filepath.Join(root, "Elsewhere")

	migrate(paths, legacy, current, custom)

	if !platform.IsRegularFile(take) {
		t.Fatal("the custom folder's take moved")
	}
	if pathExists(current) {
		t.Fatal("the default folder was created for a custom setting")
	}
}

func TestARecordingDefersTheMove(t *testing.T) {
	root, paths := testPaths(t)
	legacy := filepath.Join(root, "Videos", "Reel")
	current := filepath.Join(root, "Videos", "reel")
	take := filepath.Join(legacy, "reel-1.mp4")
	writeFile(t, take, "take")
	writeFile(t, paths.State, `{"status":"recording"}`)

	migrate(paths, legacy, current, "")

	if !platform.IsRegularFile(take) {
		t.Fatal("the take moved during a recording")
	}
	if pathExists(current) {
		t.Fatal("the new folder was created during a recording")
	}
}

func TestARunningSaveDefersTheMove(t *testing.T) {
	root, paths := testPaths(t)
	legacy := filepath.Join(root, "Videos", "Reel")
	current := filepath.Join(root, "Videos", "reel")
	take := filepath.Join(legacy, "reel-1.mp4")
	writeFile(t, take, "take")
	writeFile(t, filepath.Join(paths.Saves, "live.json"), "{}")

	migrate(paths, legacy, current, "")

	if !platform.IsRegularFile(take) {
		t.Fatal("the take moved during a save")
	}
	if pathExists(current) {
		t.Fatal("the new folder was created during a save")
	}
}

func TestAnExistingFolderMergesWithoutOverwriting(t *testing.T) {
	root, paths := testPaths(t)
	legacy := filepath.Join(root, "Videos", "Reel")
	current := filepath.Join(root, "Videos", "reel")
	writeFile(t, filepath.Join(legacy, "one.mp4"), "old-one")
	writeFile(t, filepath.Join(legacy, "dup.mp4"), "old-dup")
	writeFile(t, filepath.Join(current, "two.mp4"), "new-two")
	writeFile(t, filepath.Join(current, "dup.mp4"), "new-dup")

	migrate(paths, legacy, current, "")

	if body, err := os.ReadFile(filepath.Join(current, "one.mp4")); err != nil || string(body) != "old-one" {
		t.Fatalf("one.mp4 = %q, %v", body, err)
	}
	if body, err := os.ReadFile(filepath.Join(current, "two.mp4")); err != nil || string(body) != "new-two" {
		t.Fatalf("two.mp4 = %q, %v", body, err)
	}
	if body, err := os.ReadFile(filepath.Join(current, "dup.mp4")); err != nil || string(body) != "new-dup" {
		t.Fatalf("dup.mp4 = %q, %v", body, err)
	}
	if body, err := os.ReadFile(filepath.Join(legacy, "dup.mp4")); err != nil || string(body) != "old-dup" {
		t.Fatalf("legacy dup.mp4 = %q, %v", body, err)
	}
	if platform.IsRegularFile(filepath.Join(legacy, "one.mp4")) {
		t.Fatal("a merged take stayed in the old folder")
	}
}

func quote(value string) string {
	body, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(body)
}
