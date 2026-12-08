package export

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/platform"
)

func TestTrimSplitIsFirstKeyframeAfterCut(t *testing.T) {
	keyframes := []float64{0, 2, 4, 6}
	tests := []struct {
		name      string
		sourceEnd float64
		trim      float64
		keyframes []float64
		want      float64
		ok        bool
	}{
		{name: "first keyframe", sourceEnd: 10, trim: 0.1, keyframes: keyframes, want: 2, ok: true},
		{name: "after cut", sourceEnd: 10, trim: 2.4, keyframes: keyframes, want: 4, ok: true},
		{name: "no usable keyframe", sourceEnd: 10, trim: 0.1, keyframes: []float64{0}},
		{name: "split at the end", sourceEnd: 2.02, trim: 0.1, keyframes: keyframes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := trimSplit(tt.sourceEnd, tt.trim, tt.keyframes)
			if ok != tt.ok || got != tt.want {
				t.Fatalf("trimSplit = %v, %v; want %v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestConcatListUsesAbsolutePaths(t *testing.T) {
	// ffmpeg resolves list entries relative to the list file, which lives
	// inside the parts directory, so a relative entry would be doubled.
	quoted := concatQuote(".take-parts/head.mp4")
	if !filepath.IsAbs(quoted) {
		t.Fatalf("concat entry is not absolute: %q", quoted)
	}
	if !strings.HasSuffix(quoted, ".take-parts/head.mp4") {
		t.Fatalf("concat entry lost its path: %q", quoted)
	}
}

func TestSavedNotificationOffersOpenAndCut(t *testing.T) {
	got := savedNotificationArgv("", "00:12", "", "/videos/take.mp4")
	want := []string{
		"Recording saved",
		"00:12",
		"-t",
		"10000",
		"--action",
		"Open",
		"mpv",
		"--force-window=yes",
		"--",
		"--action",
		"Cut",
		"omacut",
		"--with",
		"/videos/take.mp4",
	}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("notification argv = %#v, want %#v", got, want)
	}

	withPreview := savedNotificationArgv("", "00:12", "/tmp/take.png", "/videos/take.mp4")
	if len(withPreview) < 8 || withPreview[4] != "--image" || withPreview[5] != "/tmp/take.png" {
		t.Fatalf("preview argv = %#v", withPreview)
	}
}

func TestAudioFilterOnlyDenoisesWhenRequested(t *testing.T) {
	plain := audioFilter(false)
	if !strings.Contains(plain, "loudnorm") {
		t.Fatalf("plain filter missing loudnorm: %q", plain)
	}
	if strings.Contains(plain, "afftdn") {
		t.Fatalf("plain filter denoises: %q", plain)
	}

	denoised := audioFilter(true)
	if !strings.Contains(denoised, "afftdn=nf=-30") || !strings.Contains(denoised, "loudnorm") {
		t.Fatalf("denoised filter = %q", denoised)
	}
	if strings.Index(denoised, "afftdn") > strings.Index(denoised, "loudnorm") {
		t.Fatalf("denoise must run before loudnorm: %q", denoised)
	}
}

func TestWorkPathIsAHiddenPartialNextToOutput(t *testing.T) {
	got := platform.WorkPath("/videos/take.mp4", "/videos/out.mp4")
	if filepath.Ext(got) != ".mp4" {
		t.Fatalf("work path keeps the source extension: %q", got)
	}
	if !strings.Contains(filepath.Base(got), ".part.") {
		t.Fatalf("work path is not a partial: %q", got)
	}
	if filepath.Dir(got) != "/videos" {
		t.Fatalf("work path dir = %q", filepath.Dir(got))
	}
}
