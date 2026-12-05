package project

import (
	"math"
	"testing"
)

func TestBuildCameraForCapture(t *testing.T) {
	clicks := []Click{{T: 1, X: 960, Y: 540, Zoom: 1}}
	camera := BuildCameraForCapture(
		clicks, true, 2, FrameBounds(1920, 1080), CaptureMonitor, 0, nil, nil,
	)
	if camera.Style != "auto" || camera.Depth != 2 || camera.Easing != "spring" {
		t.Fatalf("camera = %+v", camera)
	}
	if len(camera.Keyframes) == 0 {
		t.Fatal("no keyframes")
	}
	if !camera.NeedsZoom() {
		t.Fatal("camera should zoom")
	}
	first := camera.Keyframes[0]
	last := camera.Keyframes[len(camera.Keyframes)-1]
	if first.Zoom != 1 || last.Zoom != 1 {
		t.Fatalf("camera must start and end at 1x: %v -> %v", first.Zoom, last.Zoom)
	}
	zoomed := false
	previous := -1.0
	for _, frame := range camera.Keyframes {
		if frame.T < previous-1e-9 {
			t.Fatalf("keyframes run backwards: %v then %v", previous, frame.T)
		}
		previous = frame.T
		if frame.Zoom > 1+1e-9 {
			zoomed = true
		}
		if frame.X < 0 || frame.X > 1920 || frame.Y < 0 || frame.Y > 1080 {
			t.Fatalf("centre outside the frame: %+v", frame)
		}
	}
	if !zoomed {
		t.Fatal("no keyframe magnifies")
	}
}

func TestCameraEasesInBeforeTheClick(t *testing.T) {
	camera := BuildCameraForCapture(
		[]Click{{T: 5, X: 960, Y: 540}}, true, 2, FrameBounds(1920, 1080), CaptureMonitor, 0, nil, nil,
	)
	if len(camera.Keyframes) < 2 {
		t.Fatalf("keyframes = %d; want at least 2", len(camera.Keyframes))
	}
	start := camera.Keyframes[0]
	if math.Abs(start.T-(5-ZoomInSecs)) > 1e-9 {
		t.Fatalf("zoom starts at %v; want %v", start.T, 5-ZoomInSecs)
	}
	if start.Zoom != 1 {
		t.Fatalf("zoom starts at %v; want 1x", start.Zoom)
	}
	zoomed := camera.Keyframes[1]
	if math.Abs(zoomed.T-5) > 1e-9 || zoomed.Zoom != 2 {
		t.Fatalf("zoom lands at %+v; want 2x at 5s", zoomed)
	}
	// The move must be a ramp, not a snap: halfway through the span the
	// camera is still between 1x and the block depth.
	zoom, _, _ := camera.ViewportAt(5-ZoomInSecs/2, 1920, 1080)
	if zoom <= 1.05 || zoom >= 1.95 {
		t.Fatalf("zoom halfway through the ramp = %v; want a smooth value", zoom)
	}
}

func TestBuildCameraDisabledOrOutside(t *testing.T) {
	disabled := BuildCameraForCapture(
		[]Click{{T: 1, X: 960, Y: 540}}, false, 2, FrameBounds(1920, 1080), CaptureMonitor, 0, nil, nil,
	)
	if disabled.Style != "off" || len(disabled.Keyframes) != 0 {
		t.Fatalf("disabled camera = %+v", disabled)
	}
	outside := BuildCameraForCapture(
		[]Click{{T: 1, X: 5000, Y: 5000}}, true, 2, FrameBounds(1920, 1080), CaptureMonitor, 0, nil, nil,
	)
	if len(outside.Keyframes) != 0 {
		t.Fatalf("a click outside the capture must not zoom: %+v", outside.Keyframes)
	}
}

func TestClusterClicks(t *testing.T) {
	clusters := ClusterClicks([]Click{
		{T: 0, X: 100, Y: 100},
		{T: 0.5, X: 110, Y: 110},
		{T: 10, X: 900, Y: 900},
	})
	if len(clusters) != 2 {
		t.Fatalf("clusters = %d; want 2", len(clusters))
	}
	if len(clusters[0]) != 2 || len(clusters[1]) != 1 {
		t.Fatalf("cluster sizes = %d,%d", len(clusters[0]), len(clusters[1]))
	}
}

func TestSpringEase(t *testing.T) {
	if got := SpringEase(0, 1); got != 0 {
		t.Fatalf("SpringEase(0) = %v", got)
	}
	if got := SpringEase(1, 1); got != 1 {
		t.Fatalf("SpringEase(1) = %v", got)
	}
	previous := -1.0
	for step := 0; step <= 20; step++ {
		got := SpringEase(float64(step)/20, 1.2)
		if got < previous-1e-9 || got < 0 || got > 1 {
			t.Fatalf("SpringEase(%d/20) = %v", step, got)
		}
		previous = got
	}
	if _, _, _, ok := SpringShape(0); ok {
		t.Fatal("a zero span has no spring shape")
	}
}

func TestCameraViewportAt(t *testing.T) {
	camera := Camera{
		Style:  "auto",
		Depth:  2,
		Easing: "smoothstep",
		Keyframes: []Keyframe{
			NewKeyframe(0, 1, 500, 250),
			NewKeyframe(1, 2, 500, 250),
		},
	}
	zoom, x, y := camera.ViewportAt(0, 1000, 500)
	if zoom != 1 || x != 500 || y != 250 {
		t.Fatalf("at 0: %v,%v,%v", zoom, x, y)
	}
	zoom, _, _ = camera.ViewportAt(1, 1000, 500)
	if math.Abs(zoom-2) > 1e-9 {
		t.Fatalf("at 1: zoom %v", zoom)
	}
	zoom, _, _ = camera.ViewportAt(0.5, 1000, 500)
	if zoom <= 1 || zoom >= 2 {
		t.Fatalf("midpoint zoom %v", zoom)
	}
}

func TestSmoothstep(t *testing.T) {
	if Smoothstep(0) != 0 || Smoothstep(1) != 1 || Smoothstep(0.5) != 0.5 {
		t.Fatal("smoothstep endpoints")
	}
	if Smoothstep(-1) != 0 || Smoothstep(2) != 1 {
		t.Fatal("smoothstep clamps")
	}
}
