package zoom

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/motion"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

// Service owns the live and recording zoom for one runtime layout.
type Service struct {
	paths platform.Paths
}

func New(paths platform.Paths) *Service {
	return &Service{paths: paths}
}

func (s *Service) settings() config.Settings {
	return config.LoadSettings(s.paths)
}

func (s *Service) logf(format string, args ...any) {
	platform.Log(s.paths, fmt.Sprintf(format, args...))
}

// ZoomPanArgs carries the flags for `reel zoom-pan`.
type ZoomPanArgs struct {
	Direction string
	Step      float64
	Fast      bool
	Hold      bool
	Stop      bool
}

// liveCompositorZoom reads the live compositor zoom factor from Hyprland.
func liveCompositorZoom() float64 {
	out, err := platform.RunStdoutWithin(400*time.Millisecond, "hyprctl", "getoption", "cursor:zoom_factor")
	if err != nil {
		return 1.0
	}
	for _, line := range strings.Split(out, "\n") {
		rest, found := strings.CutPrefix(line, "float:")
		if !found {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
		if err == nil && platform.Finite(value) && value >= 1.0 {
			return value
		}
	}
	return 1.0
}

// zoomCameraLua is the live zoom camera. A monitor take uses Hyprland's attached
// rigid camera so the point under the pointer is pinned to the middle of the
// crop; `push` opts into the detached camera, and a window or area capture
// keeps the camera detached so the pointer keeps its real position.
func zoomCameraLua(zoom float64, follow, push bool) string {
	z := platform.Clamp(zoom, 1.0, 4.0)
	zoomed := z > 1.01
	attached := follow && !push && zoomed
	return fmt.Sprintf(
		"hl.config({ cursor = { zoom_factor = %.3f, zoom_detached_camera = %t, zoom_rigid = %t } })",
		z, !attached, attached,
	)
}

// zoomSetCompositor applies a factor and mirrors it for telemetry.
func zoomSetCompositor(paths platform.Paths, zoom float64, follow, push bool) bool {
	applied := platform.RunOK("hyprctl", "eval", zoomCameraLua(zoom, follow, push)) == nil
	if applied {
		zoomWriteMirror(paths, zoom)
	}
	return applied
}

// zoomCursorPosition is the pointer position in compositor coordinates.
func zoomCursorPosition() (float64, float64, bool) {
	out, err := platform.RunStdoutWithin(400*time.Millisecond, "hyprctl", "cursorpos")
	if err != nil {
		return 0, 0, false
	}
	left, right, found := strings.Cut(strings.TrimSpace(out), ",")
	if !found {
		return 0, 0, false
	}
	x, errX := strconv.ParseFloat(strings.TrimSpace(left), 64)
	y, errY := strconv.ParseFloat(strings.TrimSpace(right), 64)
	if errX != nil || errY != nil {
		return 0, 0, false
	}
	return x, y, true
}

// zoomPanTarget is where a pan step lands, kept inside the recorded target so the
// view cannot walk off the capture.
func zoomPanTarget(x, y, dx, dy float64, bounds [4]float64, hasBounds bool) (float64, float64) {
	nextX := x + dx
	nextY := y + dy
	if hasBounds {
		bx, by, bw, bh := bounds[0], bounds[1], bounds[2], bounds[3]
		if bw > 0 && bh > 0 {
			nextX = platform.Clamp(nextX, bx, bx+bw-1)
			nextY = platform.Clamp(nextY, by, by+bh-1)
		}
	}
	return nextX, nextY
}

// zoomPanView moves the pointer while the camera is attached, so the view pans by
// the same amount at every depth. The zoom factor is never touched.
func zoomPanView(dx, dy float64, bounds [4]float64, hasBounds bool) bool {
	x, y, ok := zoomCursorPosition()
	if !ok {
		return false
	}
	nextX, nextY := zoomPanTarget(x, y, dx, dy, bounds, hasBounds)
	return platform.RunOK("hyprctl", "eval", zoomPanLua(nextX, nextY)) == nil
}

func zoomPanLua(x, y float64) string {
	return fmt.Sprintf(
		"hl.config({ cursor = { zoom_detached_camera = false, zoom_rigid = true } })\nhl.dispatch(hl.dsp.cursor.move({ x = %.1f, y = %.1f }))",
		x, y,
	)
}

// animateCompositorZoom smoothly moves the compositor factor to target. It is
// the fallback used when the per-take controller is not installed.
func animateCompositorZoom(paths platform.Paths, target float64, immediate, follow, push bool) float64 {
	target = platform.Clamp(target, 1.0, 4.0)
	current := liveCompositorZoom()

	if math.Abs(current-target) < 0.01 || immediate {
		zoomSetCompositor(paths, target, follow, push)
		return target
	}

	// Critically damped spring, not a fixed step count. The loop is bounded so
	// a compositor that stops answering cannot hold the command forever.
	halfLife := motion.ZoomHalfLife(current, target)
	spring := motion.NewSpring(current, halfLife)
	spring.Retarget(target, halfLife)
	step := 14 * time.Millisecond
	elapsed := time.Duration(0)
	for !spring.Settled(motion.SpringEpsilon) && elapsed < 1200*time.Millisecond {
		spring.Step(step.Seconds())
		zoomSetCompositor(paths, spring.Value(), follow, push)
		time.Sleep(step)
		elapsed += step
	}
	zoomSetCompositor(paths, target, follow, push)
	return target
}

// zoomResetCompositor returns the compositor to 1x and restores default cursor
// options.
func (s *Service) zoomResetCompositor() bool {
	if glideCompositorZoom(s.paths, 1.0, true) {
		return true
	}
	if math.Abs(liveCompositorZoom()-1.0) > 0.01 {
		animateCompositorZoom(s.paths, 1.0, false, false, false)
	} else {
		zoomSetCompositor(s.paths, 1.0, false, false)
	}
	return true
}

// isManualZoomActive reports whether the live controls belong to a recording.
func (s *Service) isManualZoomActive() bool {
	state, ok := state.LoadState(s.paths)
	if !ok {
		return false
	}
	return state.ManualZoomActive()
}

// configuredZoomMax resolves the depth the active take started with, falling
// back to the config for a missing state file.
func (s *Service) configuredZoomMax() float64 {
	if state, ok := state.LoadState(s.paths); ok && state.Settings != nil && state.Settings.ZoomMax > 0 {
		return state.Settings.ManualZoomMax()
	}
	return s.settings().ManualZoomMax()
}

// followPointer reports whether the live camera follows the pointer during
// this take. Only monitor captures do.
func (s *Service) followPointer() bool {
	state, ok := state.LoadState(s.paths)
	if !ok {
		return false
	}
	return state.TargetKind == "monitor"
}

// pushCamera reports whether a monitor take uses the detached push camera.
func (s *Service) pushCamera() bool {
	return s.followPointer() && !s.settings().FollowPointer
}

// zoomInTarget is one step up, capped at the configured depth. A zoom already
// above a lowered cap is left where it is: this only limits increases.
func zoomInTarget(current, step, capValue float64) float64 {
	capValue = platform.Clamp(capValue, 1.1, 4.0)
	if current >= capValue {
		return current
	}
	return math.Min(current+step, capValue)
}

// ZoomIn zooms in on the pointer during recording.
func (s *Service) ZoomIn(step float64) (platform.Result, error) {
	if !s.isManualZoomActive() {
		return platform.Result{}, nil
	}
	current := liveCompositorZoom()
	if !(step > 0.01) {
		step = 0.25
	}
	target := zoomInTarget(current, step, s.configuredZoomMax())
	if stepCompositorZoom(s.paths, step) {
		return platform.Result{Text: fmt.Sprintf("Reel zoom: %.2fx", target)}, nil
	}
	newZoom := animateCompositorZoom(s.paths, target, step <= 0.16, s.followPointer(), s.pushCamera())
	return platform.Result{Text: fmt.Sprintf("Reel zoom: %.2fx", newZoom)}, nil
}

// ZoomOut zooms out during recording.
func (s *Service) ZoomOut(step float64) (platform.Result, error) {
	if !s.isManualZoomActive() {
		return platform.Result{}, nil
	}
	current := liveCompositorZoom()
	if !(step > 0.01) {
		step = 0.25
	}
	target := math.Max(current-step, 1.0)
	if stepCompositorZoom(s.paths, -step) {
		return platform.Result{Text: fmt.Sprintf("Reel zoom: %.2fx", target)}, nil
	}
	newZoom := animateCompositorZoom(s.paths, target, step <= 0.16, s.followPointer(), s.pushCamera())
	return platform.Result{Text: fmt.Sprintf("Reel zoom: %.2fx", newZoom)}, nil
}

// ZoomReset returns to the full frame during recording.
func (s *Service) ZoomReset() (platform.Result, error) {
	if !s.isManualZoomActive() {
		return platform.Result{}, nil
	}
	s.zoomResetCompositor()
	return platform.Result{Text: "Reel zoom: 1.00x"}, nil
}

// zoomToggleTarget is the target of a toggle. An explicit factor wins; without
// one, "zoom in" means the configured depth rather than a hard-coded 2x.
func zoomToggleTarget(current, factor, capValue float64) float64 {
	if !(factor > 1.05) {
		factor = capValue
	}
	if current > 1.05 {
		return 1.0
	}
	return platform.Clamp(factor, 1.1, 4.0)
}

// ZoomToggle switches between 1x and the configured magnification.
func (s *Service) ZoomToggle(factor float64) (platform.Result, error) {
	if !s.isManualZoomActive() {
		return platform.Result{}, nil
	}
	current := liveCompositorZoom()
	target := zoomToggleTarget(current, factor, s.configuredZoomMax())
	var explicit *float64
	if factor > 1.05 {
		explicit = &factor
	}
	if toggleCompositorZoom(s.paths, explicit) {
		return platform.Result{Text: fmt.Sprintf("Reel zoom: %.2fx", target)}, nil
	}
	newZoom := animateCompositorZoom(s.paths, target, false, s.followPointer(), s.pushCamera())
	return platform.Result{Text: fmt.Sprintf("Reel zoom: %.2fx", newZoom)}, nil
}

// ZoomStatus reports the current compositor zoom.
func (s *Service) ZoomStatus(asJSON bool) platform.Result {
	current := liveCompositorZoom()
	if asJSON {
		return platform.Result{JSON: map[string]any{
			"zoom":   platform.JSONFloat(current),
			"active": current > 1.01,
		}}
	}
	return platform.Result{Text: fmt.Sprintf("Reel zoom: %.2fx", current)}
}

// zoomPanDelta maps a direction to a pointer step.
func zoomPanDelta(direction string, distance float64) (float64, float64, bool) {
	switch direction {
	case "left":
		return -distance, 0, true
	case "right":
		return distance, 0, true
	case "up":
		return 0, -distance, true
	case "down":
		return 0, distance, true
	default:
		return 0, 0, false
	}
}

// zoomPanBounds is the recorded target, so a pan cannot walk the view past the
// capture.
func (s *Service) zoomPanBounds() ([4]float64, bool) {
	state, ok := state.LoadState(s.paths)
	if !ok || state.Target == "" {
		return [4]float64{}, false
	}
	x, y, width, height, ok := zoomTargetGeometry(state.Target)
	if !ok {
		return [4]float64{}, false
	}
	return [4]float64{float64(x), float64(y), float64(width), float64(height)}, true
}

// ZoomPan pans the zoomed view by one step, or keeps panning until the key is
// released when Hold is set. The zoom factor is never touched.
func (s *Service) ZoomPan(args ZoomPanArgs) (platform.Result, error) {
	stopMarker := filepath.Join(s.paths.Runtime, "zoom-pan.stop")
	holder := filepath.Join(s.paths.Runtime, "zoom-pan.pid")

	if args.Stop {
		_ = platform.WriteAtomic(stopMarker, "")
		if pid, ok := platform.ReadPID(holder); ok {
			deadline := time.Now().Add(400 * time.Millisecond)
			for time.Now().Before(deadline) && platform.Alive(pid) {
				time.Sleep(10 * time.Millisecond)
			}
		}
		platform.RemoveQuiet(stopMarker)
		platform.RemoveQuiet(holder)
		return platform.Result{}, nil
	}

	if !s.isManualZoomActive() {
		return platform.Result{}, nil
	}
	// A window or area capture keeps the camera detached, so moving the pointer
	// would move the cursor without panning the view. Panning is monitor-only.
	if !s.followPointer() {
		return platform.Result{}, nil
	}
	// The stable push camera has no attached pan. The arrow keys work in the
	// default follow camera, where moving the pointer pans the view.
	settings := s.settings()
	if !settings.FollowPointer {
		return platform.Result{}, nil
	}
	if liveCompositorZoom() <= 1.01 {
		return platform.Result{}, nil
	}
	configured := float64(settings.PanStep)
	if configured <= 0 {
		configured = 60
	}
	base := configured
	if args.Step > 1.0 {
		base = args.Step
	}
	distance := base
	if args.Fast {
		distance = base * 3
	}
	dx, dy, ok := zoomPanDelta(args.Direction, distance)
	if !ok {
		return platform.Result{}, errors.New("zoom-pan expects left, right, up, or down.")
	}
	bounds, hasBounds := s.zoomPanBounds()

	if !args.Hold {
		if zoomPanView(dx, dy, bounds, hasBounds) {
			return platform.Result{Text: "Reel zoom: pan " + args.Direction}, nil
		}
		return platform.Result{}, nil
	}

	// Hold: one process pans at ~30 Hz until the key comes up. A tap still gets
	// a full step because the first move happens immediately.
	_ = platform.WritePID(holder, os.Getpid())
	platform.RemoveQuiet(stopMarker)
	holdX, holdY, _ := zoomPanDelta(args.Direction, math.Max(distance/3, 6))
	first := true
	var ticks uint32
	for {
		if platform.PathExists(stopMarker) || state.LoadStateOrIdle(s.paths).Status != state.StatusRecording {
			break
		}
		// A reset to 1x during the hold leaves nothing to pan. Probe a few
		// times a second rather than spawning hyprctl on every 33 ms tick.
		if ticks%10 == 0 && liveCompositorZoom() <= 1.01 {
			break
		}
		ticks++
		stepX, stepY := holdX, holdY
		if first {
			stepX, stepY = dx, dy
		}
		if !zoomPanView(stepX, stepY, bounds, hasBounds) {
			break
		}
		first = false
		time.Sleep(33 * time.Millisecond)
	}
	platform.RemoveQuiet(holder)
	platform.RemoveQuiet(stopMarker)
	return platform.Result{}, nil
}

// zoomTargetGeometry resolves a saved target to compositor coordinates.
func zoomTargetGeometry(target string) (x, y, width, height int64, ok bool) {
	if body, found := strings.CutPrefix(target, "region:"); found {
		w, h, rx, ry, parsed := capture.ParseGeometry(body)
		if !parsed {
			return 0, 0, 0, 0, false
		}
		return rx, ry, int64(w), int64(h), true
	}
	if name, found := strings.CutPrefix(target, "monitor:"); found {
		for _, monitor := range capture.Monitors() {
			if monitor.Name != name {
				continue
			}
			w, h := capture.MonitorSize(monitor)
			return monitor.X, monitor.Y, w, h, true
		}
	}
	return 0, 0, 0, 0, false
}
