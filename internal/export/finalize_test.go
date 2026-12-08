package export

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
	"github.com/tahadx/reel/internal/state"
)

const testTelemetryFixture = `{"v":1,"type":"start","t":0.0,"t0_ns":123456789,"clock":"CLOCK_MONOTONIC","capture":{"kind":"monitor","target":"monitor:DP-1","monitor":"DP-1","x":0,"y":0,"width":2560,"height":1440,"scale":1.5,"transform":0},"fps":60,"source":"evdev","error":null}
{"v":1,"type":"move","t":1.234,"x":100.5,"y":200.25}
{"v":1,"type":"button","t":1.5,"button":"left","state":"down","x":100.5,"y":200.25}
{"v":1,"type":"button","t":1.62,"button":"left","state":"up","x":101.0,"y":200.5}
{"v":1,"type":"sync","t":2.0,"x":100.0,"y":200.0,"source":"hyprctl"}
{"v":1,"type":"scroll","t":2.5,"x":100.0,"y":200.0,"delta":1.0}
{"v":1,"type":"stop","t":10.0,"reason":"stopped","error":null}
`

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestProjectFromTelemetryBuildsProjectInSavedTakeTime(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	parsedTelemetry := filepath.Join(root, "take.telemetry.jsonl")
	writeTestFile(t, parsedTelemetry, testTelemetryFixture)
	take := filepath.Join(videos, "reel-2.mp4")
	input := filepath.Join(root, "missing.mp4")
	s := New(platform.ForTest(root))

	takeProject, err := s.projectFromTelemetry(
		parsedTelemetry, input, take, 1.0,
		takeOptions{enabled: true, depth: 2.0, clickEffects: "off"},
		"monitor:DP-1", "monitor",
	)
	if err != nil {
		t.Fatalf("projectFromTelemetry: %v", err)
	}

	if takeProject.Take != "../reel-2.mp4" {
		t.Fatalf("take = %q", takeProject.Take)
	}
	if takeProject.Source.Width != 2560 || takeProject.Source.Height != 1440 {
		t.Fatalf("source = %dx%d", takeProject.Source.Width, takeProject.Source.Height)
	}
	if takeProject.TrimStart != 1.0 {
		t.Fatalf("trimStart = %v", takeProject.TrimStart)
	}
	if takeProject.Telemetry != "reel-2.telemetry.jsonl" {
		t.Fatalf("telemetry = %q", takeProject.Telemetry)
	}
	if takeProject.Capture.Kind != "monitor" || takeProject.Capture.Target != "monitor:DP-1" {
		t.Fatalf("capture = %#v", takeProject.Capture)
	}
	if takeProject.Camera.Style != "auto" || takeProject.Camera.Depth != 2.0 {
		t.Fatalf("camera = %#v", takeProject.Camera)
	}

	// The click at t=1.5 lands at 0.5 in the saved take, and the 2x viewport
	// is clamped inside the 2560x1440 capture.
	var peak *project.Keyframe
	for index := range takeProject.Camera.Keyframes {
		if takeProject.Camera.Keyframes[index].Zoom > 1.9 {
			peak = &takeProject.Camera.Keyframes[index]
			break
		}
	}
	if peak == nil {
		t.Fatal("no zoomed keyframe")
	}
	if math.Abs(peak.T-0.5) > 1e-6 {
		t.Fatalf("peak t = %v", peak.T)
	}
	if math.Abs(peak.X-640) > 1e-6 || math.Abs(peak.Y-360) > 1e-6 {
		t.Fatalf("peak = (%v,%v)", peak.X, peak.Y)
	}
}

func TestAutoZoomOffStillRecordsProjectWithoutKeyframes(t *testing.T) {
	root := t.TempDir()
	parsedTelemetry := filepath.Join(root, "take.telemetry.jsonl")
	writeTestFile(t, parsedTelemetry, testTelemetryFixture)
	take := filepath.Join(root, "Videos", "reel-3.mp4")
	s := New(platform.ForTest(root))

	takeProject, err := s.projectFromTelemetry(
		parsedTelemetry, filepath.Join(root, "missing.mp4"), take, 0,
		takeOptions{enabled: false, depth: 2.0, clickEffects: "off"},
		"", "",
	)
	if err != nil {
		t.Fatalf("projectFromTelemetry: %v", err)
	}
	if takeProject.Camera.Style != "off" || len(takeProject.Camera.Keyframes) != 0 {
		t.Fatalf("camera = %#v", takeProject.Camera)
	}
	if takeProject.Camera.NeedsZoom() {
		t.Fatal("off camera needs zoom")
	}
	// The project still carries the capture facts for a later re-render.
	if takeProject.Source.Width != 2560 || takeProject.Capture.Monitor != "DP-1" {
		t.Fatalf("project = %#v", takeProject)
	}
}

func TestTelemetryWithoutCaptureSizeHasNoProject(t *testing.T) {
	root := t.TempDir()
	parsedTelemetry := filepath.Join(root, "take.telemetry.jsonl")
	writeTestFile(t, parsedTelemetry, `{"v":1,"type":"button","t":1.0,"state":"down","x":5.0,"y":6.0}`+"\n")
	s := New(platform.ForTest(root))

	_, err := s.projectFromTelemetry(
		parsedTelemetry, filepath.Join(root, "missing.mp4"), filepath.Join(root, "reel-4.mp4"), 0,
		takeOptions{enabled: true, depth: 2.0, clickEffects: "off"},
		"", "",
	)
	if err == nil || !strings.Contains(err.Error(), "capture size") {
		t.Fatalf("error = %v", err)
	}
}

func TestProjectFileIsWrittenNextToTake(t *testing.T) {
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	parsedTelemetry := filepath.Join(root, "take.telemetry.jsonl")
	writeTestFile(t, parsedTelemetry, testTelemetryFixture)
	take := filepath.Join(videos, "reel-5.mp4")
	writeTestFile(t, take, "video")
	legacy := filepath.Join(videos, "reel-5.project.json")
	writeTestFile(t, legacy, "old\n")
	s := New(platform.ForTest(root))

	takeProject, err := s.projectFromTelemetry(
		parsedTelemetry, take, take, 0,
		takeOptions{enabled: true, depth: 1.5, clickEffects: "off"},
		"", "",
	)
	if err != nil {
		t.Fatalf("projectFromTelemetry: %v", err)
	}
	written, ok := s.writeProject(take, takeProject)
	if !ok {
		t.Fatal("writeProject failed")
	}
	if want := filepath.Join(videos, ".reel", "reel-5.project.json"); written != want {
		t.Fatalf("written = %q, want %q", written, want)
	}
	if platform.IsRegularFile(legacy) {
		t.Fatal("old visible project was not cleaned up")
	}

	reloaded, err := project.LoadProject(written)
	if err != nil {
		t.Fatalf("project.LoadProject: %v", err)
	}
	if reloaded.Take != "../reel-5.mp4" {
		t.Fatalf("take = %q", reloaded.Take)
	}
	if reloaded.Camera.Style != "auto" || reloaded.Camera.Depth != 1.5 || !reloaded.Camera.NeedsZoom() {
		t.Fatalf("camera = %#v", reloaded.Camera)
	}
}

func TestWindowAndRegionTelemetryBuildProjects(t *testing.T) {
	root := t.TempDir()
	s := New(platform.ForTest(root))
	cases := []struct {
		kind   string
		target string
		width  uint32
		height uint32
	}{
		{kind: "window", target: "window:0x55", width: 1920, height: 1080},
		{kind: "region", target: "region:800x600+120+80", width: 800, height: 600},
	}
	for _, tt := range cases {
		t.Run(tt.kind, func(t *testing.T) {
			parsedTelemetry := filepath.Join(root, tt.kind+".telemetry.jsonl")
			body := `{"v":1,"type":"start","t":0.0,"capture":{"kind":"` + tt.kind +
				`","target":"` + tt.target + `","monitor":"DP-1","width":` +
				strconv.Itoa(int(tt.width)) + `,"height":` + strconv.Itoa(int(tt.height)) + `},"fps":60}` + "\n" +
				`{"v":1,"type":"button","t":1.0,"state":"down","x":` +
				strconv.Itoa(int(tt.width-5)) + `,"y":` + strconv.Itoa(int(tt.height-5)) + `}` + "\n"
			writeTestFile(t, parsedTelemetry, body)

			takeProject, err := s.projectFromTelemetry(
				parsedTelemetry, filepath.Join(root, "missing.mp4"),
				filepath.Join(root, "Videos", "reel-6.mp4"), 0,
				takeOptions{enabled: true, depth: 2.0, clickEffects: "off"},
				tt.target, tt.kind,
			)
			if err != nil {
				t.Fatalf("projectFromTelemetry: %v", err)
			}
			if takeProject.Capture.Kind != tt.kind || takeProject.Capture.Target != tt.target {
				t.Fatalf("capture = %#v", takeProject.Capture)
			}
			if takeProject.Source.Width != tt.width || takeProject.Source.Height != tt.height {
				t.Fatalf("source = %dx%d", takeProject.Source.Width, takeProject.Source.Height)
			}
			var peak *project.Keyframe
			for index := range takeProject.Camera.Keyframes {
				if takeProject.Camera.Keyframes[index].Zoom > 1.9 {
					peak = &takeProject.Camera.Keyframes[index]
					break
				}
			}
			if peak == nil {
				t.Fatal("no zoomed keyframe")
			}
			width := float64(tt.width)
			height := float64(tt.height)
			if peak.X < width/4 || peak.Y < height/4 || peak.X > width*3/4 || peak.Y > height*3/4 {
				t.Fatalf("viewport not inside the frame: (%v,%v)", peak.X, peak.Y)
			}
		})
	}
}

func TestDeniedQuarantineStopsSaveAndKeepsCapture(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can rename inside a read-only directory")
	}
	t.Setenv("REEL_NO_NOTIFY", "1")
	root := t.TempDir()
	videos := filepath.Join(root, "Videos")
	if err := os.MkdirAll(videos, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := platform.ForTest(root)
	file := filepath.Join(videos, "reel-legacy.mp4")
	writeTestFile(t, file, "raw")
	takeState := state.TakeState{
		Status:    state.StatusFinalizing,
		File:      file,
		TrimStart: 3.0,
	}
	if err := state.SaveState(paths, takeState); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(videos, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(videos, 0o755) })

	s := New(paths)
	capture := file
	output := ""
	quarantined := false
	capture, output, quarantined, err := s.quarantineBeforeSave(capture, output, 3.0, quarantined)
	if err == nil || !strings.Contains(err.Error(), "quarantined") {
		t.Fatalf("error = %v", err)
	}
	if quarantined {
		t.Fatal("denied quarantine reported success")
	}
	if !platform.IsRegularFile(file) {
		t.Fatal("capture was lost")
	}
	if !state.IsQuarantined(paths, file) {
		t.Fatal("capture is not recorded as withheld")
	}
	current, ok := state.LoadState(paths)
	if !ok {
		t.Fatal("state was not written")
	}
	if current.Status != state.StatusIdle {
		t.Fatalf("status = %q", current.Status)
	}
	if current.File != file {
		t.Fatalf("file = %q", current.File)
	}
	if !strings.Contains(current.Error, "withheld") {
		t.Fatalf("error = %q", current.Error)
	}
}

func TestTelemetryForDoesNotBorrowTheLiveTakeForReplay(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	writeTestFile(t, paths.SessionTelemetry, testTelemetryFixture)
	if err := state.SaveState(paths, state.TakeState{
		Status:    state.StatusRecording,
		Telemetry: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc := New(paths)

	snapshot := filepath.Join(t.TempDir(), "job.telemetry.jsonl")
	writeTestFile(t, snapshot, testTelemetryFixture)
	if got := svc.telemetryFor(FinalizeArgs{Telemetry: snapshot}); got != snapshot {
		t.Fatalf("explicit telemetry = %q, want %q", got, snapshot)
	}
	if got := svc.telemetryFor(FinalizeArgs{}); got != paths.SessionTelemetry {
		t.Fatalf("session telemetry = %q, want %q", got, paths.SessionTelemetry)
	}
	if got := svc.telemetryFor(FinalizeArgs{NoTelemetry: true, Telemetry: snapshot}); got != "" {
		t.Fatalf("replay telemetry = %q, want none", got)
	}
}
