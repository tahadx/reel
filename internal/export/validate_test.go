package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tahadx/reel/internal/media"
)

func writeExportTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateExportConversion(t *testing.T) {
	dir := t.TempDir()
	take := filepath.Join(dir, "take.mp4")
	writeExportTestFile(t, take)

	tests := []struct {
		name   string
		output string
		preset media.Preset
		want   string
	}{
		{name: "same path", output: take, preset: media.PresetMkv, want: "overwrite the original"},
		{name: "container change", output: filepath.Join(dir, "take.mkv"), preset: media.PresetMkv},
		{name: "gif", output: filepath.Join(dir, "take.gif"), preset: media.PresetGif},
		{name: "same container", output: filepath.Join(dir, "take-copy.mp4"), preset: media.PresetMp4, want: "already an MP4 take"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateExportConversion(take, test.output, test.preset)
			if test.want == "" {
				if err != nil {
					t.Fatalf("validateExportConversion = %v; want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validateExportConversion = %v; want error containing %q", err, test.want)
			}
		})
	}
}

func TestValidateExportDestination(t *testing.T) {
	dir := t.TempDir()
	take := filepath.Join(dir, "take.mp4")
	writeExportTestFile(t, take)

	t.Run("free name", func(t *testing.T) {
		if err := validateExportDestination(take, filepath.Join(dir, "take.mkv"), media.PresetMkv, false); err != nil {
			t.Fatalf("free destination = %v; want nil", err)
		}
	})

	t.Run("existing file without replace", func(t *testing.T) {
		output := filepath.Join(dir, "busy.mkv")
		writeExportTestFile(t, output)
		err := validateExportDestination(take, output, media.PresetMkv, false)
		if err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("existing destination = %v; want an already-exists error", err)
		}
	})

	t.Run("existing source take with replace", func(t *testing.T) {
		output := filepath.Join(dir, "other.mp4")
		writeExportTestFile(t, output)
		err := validateExportDestination(take, output, media.PresetMkv, true)
		if err == nil || !strings.Contains(err.Error(), "source take") {
			t.Fatalf("source-take destination = %v; want a source-take error", err)
		}
	})

	t.Run("existing export variant with replace", func(t *testing.T) {
		input := filepath.Join(dir, "clip.mp4")
		output := filepath.Join(dir, "clip.mkv")
		writeExportTestFile(t, input)
		writeExportTestFile(t, output)
		older := time.Now().Add(-time.Hour)
		if err := os.Chtimes(input, older, older); err != nil {
			t.Fatal(err)
		}
		if err := validateExportDestination(input, output, media.PresetMkv, true); err != nil {
			t.Fatalf("export variant destination = %v; want nil", err)
		}
	})

	t.Run("legacy container name", func(t *testing.T) {
		input := filepath.Join(dir, "old.mp4")
		writeExportTestFile(t, input)
		writeExportTestFile(t, input+".mkv")
		err := validateExportDestination(input, filepath.Join(dir, "old.mkv"), media.PresetMkv, false)
		if err == nil || !strings.Contains(err.Error(), "old name") {
			t.Fatalf("legacy destination = %v; want an old-name error", err)
		}
	})
}
