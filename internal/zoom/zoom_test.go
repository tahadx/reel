package zoom

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

func TestZoomInTarget(t *testing.T) {
	cases := []struct {
		current, step, cap float64
		want               float64
	}{
		{1.0, 0.25, 3.0, 1.25},
		{2.75, 0.25, 3.0, 3.0},
		{3.0, 0.25, 3.0, 3.0},
		{3.5, 0.25, 2.0, 3.5},
		{1.9, 0.25, 2.0, 2.0},
	}
	for _, test := range cases {
		if got := zoomInTarget(test.current, test.step, test.cap); math.Abs(got-test.want) > 1e-9 {
			t.Errorf("zoomInTarget(%v, %v, %v) = %v, want %v",
				test.current, test.step, test.cap, got, test.want)
		}
	}
}

func TestZoomToggleTarget(t *testing.T) {
	cases := []struct {
		current, factor, cap float64
		want                 float64
	}{
		{1.0, 0.0, 3.0, 3.0},
		{1.0, 0.0, 1.5, 1.5},
		{2.2, 0.0, 3.0, 1.0},
		{1.0, 1.8, 3.0, 1.8},
	}
	for _, test := range cases {
		if got := zoomToggleTarget(test.current, test.factor, test.cap); math.Abs(got-test.want) > 1e-9 {
			t.Errorf("zoomToggleTarget(%v, %v, %v) = %v, want %v",
				test.current, test.factor, test.cap, got, test.want)
		}
	}
}

func TestPanDeltaDirections(t *testing.T) {
	cases := []struct {
		direction       string
		wantX, wantY    float64
		wantDirectionOK bool
	}{
		{"left", -60, 0, true},
		{"right", 60, 0, true},
		{"up", 0, -60, true},
		{"down", 0, 60, true},
		{"sideways", 0, 0, false},
	}
	for _, test := range cases {
		x, y, ok := zoomPanDelta(test.direction, 60)
		if ok != test.wantDirectionOK || x != test.wantX || y != test.wantY {
			t.Errorf("zoomPanDelta(%q) = (%v, %v, %v), want (%v, %v, %v)",
				test.direction, x, y, ok, test.wantX, test.wantY, test.wantDirectionOK)
		}
	}
}

func TestPanTargetStaysInsideTheRecording(t *testing.T) {
	bounds := [4]float64{0, 0, 200, 200}
	cases := []struct {
		x, y, dx, dy float64
		hasBounds    bool
		wantX, wantY float64
	}{
		{100, 100, -50, 0, true, 50, 100},
		{10, 10, -50, -50, true, 0, 0},
		{10, 10, 500, 500, true, 199, 199},
		{10, 10, 5, 5, false, 15, 15},
	}
	for _, test := range cases {
		x, y := zoomPanTarget(test.x, test.y, test.dx, test.dy, bounds, test.hasBounds)
		if x != test.wantX || y != test.wantY {
			t.Errorf("zoomPanTarget(%v, %v, %v, %v, bounds=%v) = (%v, %v), want (%v, %v)",
				test.x, test.y, test.dx, test.dy, test.hasBounds, x, y, test.wantX, test.wantY)
		}
	}
}

func TestMarkerRestoresPriorOnlyForThePriorValue(t *testing.T) {
	cases := map[string]bool{
		"prior":   true,
		"prior\n": true,
		"1":       false,
		"":        false,
		"prior 1": false,
	}
	for marker, want := range cases {
		if got := markerRestoresPrior(marker); got != want {
			t.Errorf("markerRestoresPrior(%q) = %v, want %v", marker, got, want)
		}
	}
}

func TestCameraLuaAttachesOnlyAZoomedMonitor(t *testing.T) {
	zoomed := zoomCameraLua(2.0, true, false)
	if !strings.Contains(zoomed, "zoom_detached_camera = false") ||
		!strings.Contains(zoomed, "zoom_rigid = true") {
		t.Fatalf("zoomed monitor camera = %q", zoomed)
	}
	full := zoomCameraLua(1.0, true, false)
	if !strings.Contains(full, "zoom_detached_camera = true") ||
		!strings.Contains(full, "zoom_rigid = false") {
		t.Fatalf("full-frame camera = %q", full)
	}
	push := zoomCameraLua(2.0, true, true)
	if !strings.Contains(push, "zoom_detached_camera = true") ||
		!strings.Contains(push, "zoom_rigid = false") {
		t.Fatalf("push camera = %q", push)
	}
	window := zoomCameraLua(2.0, false, false)
	if !strings.Contains(window, "zoom_detached_camera = true") ||
		!strings.Contains(window, "zoom_rigid = false") {
		t.Fatalf("window camera = %q", window)
	}
}

func TestPanLuaKeepsTheCameraRigid(t *testing.T) {
	lua := zoomPanLua(120.5, 80.0)
	for _, want := range []string{
		"zoom_rigid = true",
		"zoom_detached_camera = false",
		"hl.dsp.cursor.move({ x = 120.5, y = 80.0 })",
	} {
		if !strings.Contains(lua, want) {
			t.Fatalf("pan lua missing %q: %s", want, lua)
		}
	}
	if strings.Contains(lua, "*") {
		t.Fatalf("pan lua should not use a gain: %s", lua)
	}
}

func TestRecordingZoomLuaBindsWheelOnlyForTheTake(t *testing.T) {
	paths := platform.ForTest(filepath.Join("/tmp", "reel-zoom-test"))
	lua := recordingZoomLua(paths, 2.0, true, false)
	for _, want := range []string{
		"_G.reel_zoom_mirror(z)",
		"zoom-factor",
		"hl.bind('CTRL + mouse_up'",
		"hl.bind('CTRL + mouse_down'",
		"scroll_event_delay = 0",
		"hl.timer(_G.reel_zoom_tick",
		"_G.reel_zoom_apply(1.0)",
		"local follow = true",
		"local push = false",
		"local wheel_half_life = 0.11",
		"local key_half_life = 0.15",
		"_G.reel_zoom_velocity",
		"_G.reel_zoom_key_step",
		"zoom_rigid = attached",
	} {
		if !strings.Contains(lua, want) {
			t.Fatalf("recording zoom lua missing %q", want)
		}
	}
	push := recordingZoomLua(paths, 2.0, true, true)
	if !strings.Contains(push, "local push = true") {
		t.Fatalf("push flag not baked in: %s", push)
	}
}

func TestClearZoomLuaRemovesTheController(t *testing.T) {
	for _, want := range []string{
		"bind:remove()",
		"scroll_event_delay = _G.reel_zoom_delay",
		"_G.reel_zoom_handler = nil",
		"_G.reel_zoom_key_step = nil",
		"_G.reel_zoom_velocity = nil",
		"_G.reel_zoom_half_life = nil",
		"_G.reel_zoom_timer = nil",
	} {
		if !strings.Contains(clearZoomLua, want) {
			t.Fatalf("clear lua missing %q", want)
		}
	}
}

func TestZoomMirrorRoundTripsAndRejectsJunk(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if got := zoomReadMirror(paths.ZoomFactor); got != 1.0 {
		t.Fatalf("missing mirror = %v, want 1", got)
	}
	zoomWriteMirror(paths, 2.5)
	if got := zoomReadMirror(paths.ZoomFactor); got != 2.5 {
		t.Fatalf("mirror = %v, want 2.5", got)
	}
	if err := os.WriteFile(paths.ZoomFactor, []byte("not a zoom"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := zoomReadMirror(paths.ZoomFactor); got != 1.0 {
		t.Fatalf("junk mirror = %v, want 1", got)
	}
}

func TestControllerHelpersDoNotTouchTheCompositorWithoutATake(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if recordingZoomInstalled(paths) {
		t.Fatal("controller installed without a marker")
	}
	if stepCompositorZoom(paths, 0.25) {
		t.Fatal("step succeeded without a take")
	}
	if toggleCompositorZoom(paths, nil) {
		t.Fatal("toggle succeeded without a take")
	}
	if glideCompositorZoom(paths, 1.0, false) {
		t.Fatal("glide succeeded without a take")
	}
	if err := os.WriteFile(filepath.Join(paths.Runtime, zoomMarker), []byte(zoomMarkerOurs), 0o644); err != nil {
		t.Fatal(err)
	}
	if !recordingZoomInstalled(paths) {
		t.Fatal("controller marker not seen")
	}
	if glideCompositorZoom(paths, math.NaN(), false) {
		t.Fatal("a NaN target should be refused before the compositor is touched")
	}
}

func TestManualZoomActiveOnlyWhileRecording(t *testing.T) {
	on := config.Settings{ManualZoom: true}
	off := config.Settings{ManualZoom: false}
	cases := []struct {
		name   string
		state  state.TakeState
		active bool
	}{
		{"idle", state.TakeState{Status: state.StatusIdle, Settings: &on}, false},
		{"paused", state.TakeState{Status: state.StatusPaused, Settings: &on}, false},
		{"recording off", state.TakeState{Status: state.StatusRecording, Settings: &off}, false},
		{"recording on", state.TakeState{Status: state.StatusRecording, Settings: &on}, true},
		{"missing settings", state.TakeState{Status: state.StatusRecording}, false},
	}
	for _, test := range cases {
		if got := test.state.ManualZoomActive(); got != test.active {
			t.Errorf("%s: active = %v, want %v", test.name, got, test.active)
		}
	}
}
