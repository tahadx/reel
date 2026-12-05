package export

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/media"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

func TestExportPresetsParseAndMapToTheirSizes(t *testing.T) {
	parseCases := []struct {
		in   string
		want media.Preset
		ok   bool
	}{
		{" Vertical ", media.PresetVertical, true},
		{"gif", media.PresetGif, true},
		{"mp4", media.PresetMp4, true},
		{"mkv", media.PresetMkv, true},
		{"wide", 0, false},
		{"web", 0, false},
		{"cinema", 0, false},
	}
	for _, test := range parseCases {
		got, ok := media.ParsePreset(test.in)
		if ok != test.ok || got != test.want {
			t.Errorf("media.ParsePreset(%q) = (%v, %v), want (%v, %v)", test.in, got, ok, test.want, test.ok)
		}
	}

	if len(media.Presets) != 6 {
		t.Fatalf("media.Presets has %d entries, want 6", len(media.Presets))
	}
	dimensions := []struct {
		preset media.Preset
		w, h   uint32
	}{
		{media.PresetVertical, 1080, 1920},
		{media.PresetSquare, 1080, 1080},
		{media.PresetPortrait, 1080, 1350},
	}
	for _, test := range dimensions {
		gotW, gotH := test.preset.Dimensions()
		if gotW != test.w || gotH != test.h {
			t.Errorf("%s.Dimensions() = %dx%d, want %dx%d", test.preset.Key(), gotW, gotH, test.w, test.h)
		}
	}
	if media.PresetWide.Aspect() != "16:9" {
		t.Errorf("Wide aspect = %q", media.PresetWide.Aspect())
	}
	if media.PresetMp4.Aspect() != "source" || media.PresetMkv.Aspect() != "source" {
		t.Errorf("container aspect = %q/%q, want source", media.PresetMp4.Aspect(), media.PresetMkv.Aspect())
	}
	if !media.PresetMp4.IsContainer() || !media.PresetMkv.IsContainer() {
		t.Error("Mp4 and Mkv must be container presets")
	}
	if media.PresetMp4.Extension() != "mp4" || media.PresetMkv.Extension() != "mkv" || media.PresetGif.Extension() != "gif" {
		t.Error("preset extensions are wrong")
	}
	if media.PresetWeb.UsesCanvas() || media.PresetGif.UsesCanvas() {
		t.Error("Web and Gif must not use a canvas")
	}
	if media.PresetWide.CRF() != "20" || media.PresetMkv.CRF() != "20" || media.PresetWeb.CRF() != "23" {
		t.Error("preset CRF values are wrong")
	}
}

func TestExportPlanCentresTheTakeWithEvenEdges(t *testing.T) {
	canvas := project.DefaultCanvas()
	padding := uint32(math.Round(1080 * 0.06))

	plan := media.Plan(2560, 1440, media.PresetVertical, canvas)
	if plan.CanvasWidth != 1080 || plan.CanvasHeight != 1920 {
		t.Errorf("canvas = %dx%d, want 1080x1920", plan.CanvasWidth, plan.CanvasHeight)
	}
	if plan.FitWidth%2 != 0 || plan.FitHeight%2 != 0 {
		t.Errorf("fit %dx%d is not even", plan.FitWidth, plan.FitHeight)
	}
	if plan.FitWidth > 1080-2*padding {
		t.Errorf("fit width %d exceeds padded canvas", plan.FitWidth)
	}
	if plan.X != (1080-plan.FitWidth)/2 || plan.Y != (1920-plan.FitHeight)/2 {
		t.Errorf("take is not centred: %d,%d", plan.X, plan.Y)
	}
	if plan.Radius != 24 {
		t.Errorf("radius = %d, want 24", plan.Radius)
	}

	vertical := media.Plan(1080, 1920, media.PresetVertical, canvas)
	if vertical.FitWidth != 1080-2*padding {
		t.Errorf("vertical fit width = %d, want %d", vertical.FitWidth, 1080-2*padding)
	}
	if vertical.X != padding {
		t.Errorf("vertical x = %d, want %d", vertical.X, padding)
	}
	if vertical.Radius != 24 {
		t.Errorf("vertical radius = %d, want 24", vertical.Radius)
	}
}

func TestExportPlanPaddingNamesAndPercentages(t *testing.T) {
	cases := []struct {
		padding string
		wantFit uint32
	}{
		{"none", 1080},
		{"10%", 864},
		{"8", 908},
		{"medium", 950},
		{"small", 1016},
		{"large", 864},
		{"junk", 950},
		{"20%", 648},
		{"25%", 648},
	}
	for _, test := range cases {
		canvas := project.DefaultCanvas()
		canvas.Padding = test.padding
		plan := media.Plan(1000, 1000, media.PresetSquare, canvas)
		if plan.FitWidth != test.wantFit {
			t.Errorf("padding %q: fit width = %d, want %d", test.padding, plan.FitWidth, test.wantFit)
		}
		if plan.X != (1080-plan.FitWidth)/2 {
			t.Errorf("padding %q: x = %d, want %d", test.padding, plan.X, (1080-plan.FitWidth)/2)
		}
	}
}

func TestExportPlainSizeNeverUpscales(t *testing.T) {
	cases := []struct {
		name   string
		w, h   uint32
		preset media.Preset
		wantW  uint32
		wantH  uint32
	}{
		{"wide 720p", 1280, 720, media.PresetWide, 1280, 720},
		{"wide 1440p", 2560, 1440, media.PresetWide, 1920, 1080},
		{"web 4k", 3840, 2160, media.PresetWeb, 1920, 1080},
		{"gif landscape", 1280, 720, media.PresetGif, 720, 406},
		{"gif portrait", 1080, 1920, media.PresetGif, 406, 720},
		{"gif small", 640, 360, media.PresetGif, 640, 360},
		{"container mkv", 2880, 1620, media.PresetMkv, 2880, 1620},
		{"container odd edges", 1279, 719, media.PresetMkv, 1280, 720},
	}
	for _, test := range cases {
		gotW, gotH := media.PlainSize(test.w, test.h, test.preset)
		if gotW != test.wantW || gotH != test.wantH {
			t.Errorf("%s: media.PlainSize(%d, %d, %s) = %dx%d, want %dx%d",
				test.name, test.w, test.h, test.preset.Key(), gotW, gotH, test.wantW, test.wantH)
		}
		if gotW%2 != 0 || gotH%2 != 0 {
			t.Errorf("%s: plain size %dx%d is not even", test.name, gotW, gotH)
		}
	}
}

func TestExportVariantsAreRecognisedByTheirSuffix(t *testing.T) {
	cases := []struct {
		path string
		want media.Preset
		ok   bool
	}{
		{"/videos/reel.vertical.mp4", media.PresetVertical, true},
		{"/videos/reel.vertical.vertical.mp4", media.PresetVertical, true},
		{"/videos/reel.vertical.mkv", media.PresetVertical, true},
		{"/videos/reel.web.mp4", media.PresetWeb, true},
		{"/videos/reel.gif", media.PresetGif, true},
		{"/videos/reel.mp4.mkv", media.PresetMkv, true},
		{"/videos/reel.mkv.mp4", media.PresetMp4, true},
		{"/videos/reel.vertical.mp4.mkv", media.PresetMkv, true},
		{"/videos/reel.mp4", 0, false},
		{"/videos/reel.mkv", 0, false},
	}
	for _, test := range cases {
		got, ok := media.VariantOfTake(test.path)
		if ok != test.ok || got != test.want {
			t.Errorf("media.VariantOfTake(%q) = (%v, %v), want (%v, %v)", test.path, got, ok, test.want, test.ok)
		}
	}
}

func TestExportContainerPairUsesTheProjectSidecar(t *testing.T) {
	root := t.TempDir()
	if _, err := platform.EnsureSidecarDir(filepath.Join(root, "reel.mp4")); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "reel.mp4")
	converted := filepath.Join(root, "reel.mkv")
	if err := os.WriteFile(source, []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(converted, []byte("mkv"), 0o644); err != nil {
		t.Fatal(err)
	}
	takeProject := project.DefaultProject()
	takeProject.Take = "../reel.mp4"
	if err := project.SaveProject(project.ProjectPath(source), takeProject); err != nil {
		t.Fatal(err)
	}

	if _, ok := media.VariantOfTake(source); ok {
		t.Error("the sidecar source take must not be a variant")
	}
	if preset, ok := media.VariantOfTake(converted); !ok || preset != media.PresetMkv {
		t.Errorf("converted take = (%v, %v), want Mkv", preset, ok)
	}
}

func TestExportContainerPairFallsBackToTheNewerFile(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "reel.mp4")
	converted := filepath.Join(root, "reel.mkv")
	if err := os.WriteFile(source, []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(converted, []byte("mkv"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(source, old, old); err != nil {
		t.Fatal(err)
	}

	if preset, ok := media.VariantOfTake(converted); !ok || preset != media.PresetMkv {
		t.Errorf("newer mkv = (%v, %v), want Mkv", preset, ok)
	}
	if _, ok := media.VariantOfTake(source); ok {
		t.Error("the older mp4 must read as the source take")
	}
}

func TestExportsOnlyConvertToTheOtherContainerOrGif(t *testing.T) {
	cases := []struct {
		input  string
		target media.Preset
		ok     bool
	}{
		{"/videos/reel.mp4", media.PresetMkv, true},
		{"/videos/reel.mp4", media.PresetMp4, false},
		{"/videos/reel.mkv", media.PresetMp4, true},
		{"/videos/reel.mkv", media.PresetMkv, false},
		{"/videos/reel.mp4", media.PresetGif, true},
		{"/videos/reel.mp4", media.PresetVertical, true},
		{"/videos/reel.vertical.mp4", media.PresetMkv, true},
		{"/videos/reel.vertical.mp4", media.PresetGif, true},
		{"/videos/reel.vertical.mp4", media.PresetVertical, false},
		{"/videos/reel.vertical.mp4", media.PresetSquare, false},
		{"/videos/reel.vertical.mp4", media.PresetMp4, false},
		{"/videos/reel.vertical.mkv", media.PresetMp4, true},
		{"/videos/reel.vertical.mkv", media.PresetMkv, false},
		{"/videos/reel.mkv.mp4", media.PresetMkv, true},
		{"/videos/reel.mkv.mp4", media.PresetMp4, false},
		{"/videos/reel.gif", media.PresetMp4, true},
		{"/videos/reel.gif", media.PresetMkv, true},
		{"/videos/reel.gif", media.PresetGif, false},
		{"/videos/reel.web.mp4", media.PresetMkv, true},
		{"/videos/reel.web.mp4", media.PresetWeb, false},
	}
	for _, test := range cases {
		err := media.EnsureConvertible(test.input, test.target)
		if (err == nil) != test.ok {
			t.Errorf("media.EnsureConvertible(%q, %s) error = %v, want ok=%v", test.input, test.target.Key(), err, test.ok)
		}
	}
}

func TestExportDefaultOutputNames(t *testing.T) {
	cases := []struct {
		take   string
		preset media.Preset
		want   string
	}{
		{"/videos/reel.mp4", media.PresetGif, "/videos/reel.gif"},
		{"/videos/reel.gif", media.PresetMp4, "/videos/reel.gif.mp4"},
		{"/videos/reel.gif", media.PresetMkv, "/videos/reel.gif.mkv"},
		{"/videos/reel.vertical.mp4", media.PresetGif, "/videos/reel.vertical.gif"},
		{"/videos/reel.vertical.mp4", media.PresetMkv, "/videos/reel.vertical.mkv"},
		{"/videos/reel.mp4", media.PresetMkv, "/videos/reel.mkv"},
		{"/videos/reel.mkv", media.PresetMp4, "/videos/reel.mp4"},
		{"/videos/reel.mp4.mkv", media.PresetMp4, "/videos/reel.mp4"},
		{"/videos/reel.mp4", media.PresetVertical, "/videos/reel.vertical.mp4"},
		{"/videos/reel.gif", media.PresetVertical, "/videos/reel.gif.vertical.mp4"},
	}
	for _, test := range cases {
		if got := media.DefaultExportOutput(test.take, test.preset); got != test.want {
			t.Errorf("media.DefaultExportOutput(%q, %s) = %q, want %q", test.take, test.preset.Key(), got, test.want)
		}
	}

	if got := media.LegacyContainerOutput("/videos/reel.mp4", media.PresetMkv); got != "/videos/reel.mp4.mkv" {
		t.Errorf("media.LegacyContainerOutput = %q", got)
	}
}

func TestExportAspectLabelReducesTheSize(t *testing.T) {
	cases := []struct {
		width, height uint32
		want          string
	}{
		{720, 406, "360:203"},
		{1080, 1920, "9:16"},
		{0, 0, "16:9"},
	}
	for _, test := range cases {
		if got := media.AspectLabel(test.width, test.height); got != test.want {
			t.Errorf("media.AspectLabel(%d, %d) = %q, want %q", test.width, test.height, got, test.want)
		}
	}
}

func TestExportShadowMetricsAndMaskNames(t *testing.T) {
	cases := []struct {
		style string
		blur  uint32
		dy    uint32
		ok    bool
	}{
		{"small", 8, 6, true},
		{"large", 28, 16, true},
		{"none", 0, 0, false},
		{"medium", 16, 10, true},
		{"", 16, 10, true},
	}
	for _, test := range cases {
		blur, dy, ok := shadowMetrics(test.style)
		if blur != test.blur || dy != test.dy || ok != test.ok {
			t.Errorf("shadowMetrics(%q) = (%d, %d, %v), want (%d, %d, %v)",
				test.style, blur, dy, ok, test.blur, test.dy, test.ok)
		}
	}

	paths := platform.ForTest(t.TempDir())
	if got := maskPath(paths, 950, 950, 24); got != filepath.Join(paths.Runtime, "masks", "950x950-r24.png") {
		t.Errorf("maskPath = %q", got)
	}
	if got := shadowPath(paths, 950, 950, 24, 16, 26); got != filepath.Join(paths.Runtime, "masks", "950x950-r24-shadow16-p26.png") {
		t.Errorf("shadowPath = %q", got)
	}
}

func TestExportCanvasBackgroundAndImage(t *testing.T) {
	canvas := project.DefaultCanvas()
	canvas.Background = " #ABCDEF "
	if got := backgroundHex(canvas); got != "#abcdef" {
		t.Errorf("backgroundHex = %q, want #abcdef", got)
	}
	canvas.Background = "junk"
	if got := backgroundHex(canvas); got != "#1e1e2e" {
		t.Errorf("invalid background = %q, want #1e1e2e", got)
	}
	canvas.Background = "theme"
	if _, ok := platform.ValidColor(backgroundHex(canvas)); !ok {
		t.Error("theme background must resolve to a color")
	}

	root := t.TempDir()
	take := filepath.Join(root, "reel.mp4")
	if err := os.WriteFile(take, []byte("take"), 0o644); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(root, "canvas.png")
	if err := os.WriteFile(image, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	canvas.Image = "canvas.png"
	if got := backgroundImage(canvas, take); got != image {
		t.Errorf("relative canvas image = %q, want %q", got, image)
	}
	canvas.Image = image
	if got := backgroundImage(canvas, take); got != image {
		t.Errorf("absolute canvas image = %q, want %q", got, image)
	}
	canvas.Image = "missing.png"
	if got := backgroundImage(canvas, take); got != "" {
		t.Errorf("missing canvas image = %q, want empty", got)
	}
}

func TestExportPathFieldIsRelativeBesideTheTake(t *testing.T) {
	cases := []struct {
		input, output string
		want          string
	}{
		{"/videos/reel.mp4", "/videos/reel.vertical.mp4", "reel.vertical.mp4"},
		{"/videos/reel.mp4", "/elsewhere/reel.vertical.mp4", "/elsewhere/reel.vertical.mp4"},
	}
	for _, test := range cases {
		if got := media.ExportPathField(test.input, test.output); got != test.want {
			t.Errorf("media.ExportPathField(%q, %q) = %q, want %q", test.input, test.output, got, test.want)
		}
	}
}

func TestExportJobRecords(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	app := &Service{paths: paths}
	if got := app.exportJobCount(); got != 0 {
		t.Errorf("job count = %d, want 0", got)
	}
	output := filepath.Join(t.TempDir(), "reel.vertical.mp4")
	if _, err := history.CreateExport(paths, "/videos/reel.mp4", output, "vertical", platform.NowSecs()); err != nil {
		t.Fatal(err)
	}
	if got := app.exportJobCount(); got != 1 {
		t.Errorf("job count = %d, want 1", got)
	}
	if !app.exportRunningFor(output) {
		t.Error("an export to the recorded output must be seen as running")
	}
	if app.exportRunningFor(filepath.Join(t.TempDir(), "other.vertical.mp4")) {
		t.Error("an unrelated output must not be seen as running")
	}
}

func TestRunExportRejectsBadInput(t *testing.T) {
	app := &Service{paths: platform.ForTest(t.TempDir())}

	if _, err := app.RunExport(t.Context(), ExportArgs{Preset: "cinema"}); err == nil ||
		!strings.Contains(err.Error(), "unknown export preset: cinema") {
		t.Errorf("unknown preset error = %v", err)
	}
	if _, err := app.RunExport(t.Context(), ExportArgs{Preset: "vertical"}); err == nil ||
		!strings.Contains(err.Error(), "give a take to export, or pass --project") {
		t.Errorf("missing take error = %v", err)
	}

	root := t.TempDir()
	take := filepath.Join(root, "reel.mp4")
	if err := os.WriteFile(take, []byte("take"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := platform.EnsureSidecarDir(take); err != nil {
		t.Fatal(err)
	}
	takeProject := project.DefaultProject()
	takeProject.Take = "../reel.mp4"
	takeProject.Source.Width = 1280
	takeProject.Source.Height = 720
	takeProject.Source.FPS = 60
	takeProject.Source.Duration = 4
	if err := project.SaveProject(project.ProjectPath(take), takeProject); err != nil {
		t.Fatal(err)
	}
	if _, err := app.RunExport(t.Context(), ExportArgs{Take: take, Preset: "vertical", Output: take}); err == nil ||
		!strings.Contains(err.Error(), "an export cannot overwrite the original take") {
		t.Errorf("overwrite error = %v", err)
	}

	source := filepath.Join(root, "other.mp4")
	if err := os.WriteFile(source, []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.RunExport(t.Context(), ExportArgs{Take: take, Preset: "vertical", Output: source, Replace: true}); err == nil ||
		!strings.Contains(err.Error(), "is a source take; choose another export name") {
		t.Errorf("source output error = %v", err)
	}

	missing := filepath.Join(root, "missing", "out.vertical.mp4")
	if _, err := app.RunExport(t.Context(), ExportArgs{Take: take, Preset: "vertical", Output: missing}); err == nil ||
		!strings.Contains(err.Error(), "the export folder does not exist") {
		t.Errorf("missing folder error = %v", err)
	}
}
