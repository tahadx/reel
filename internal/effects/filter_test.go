package effects

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/project"
)

func testCamera(frames []Keyframe) Camera {
	return Camera{
		Style:     "cinematic",
		Depth:     2,
		Easing:    "smoothstep",
		Keyframes: frames,
	}
}

func testMaxNesting(expr string) int {
	depth := 0
	maximum := 0
	for _, ch := range expr {
		switch ch {
		case '(':
			depth++
			if depth > maximum {
				maximum = depth
			}
		case ')':
			if depth > 0 {
				depth--
			}
		}
	}
	return maximum
}

func TestSmallPathUsesZoompanExpressions(t *testing.T) {
	camera := testCamera([]Keyframe{
		project.NewKeyframe(0, 1, 320, 180),
		project.NewKeyframe(1, 2, 400, 200),
		project.NewKeyframe(2, 1, 320, 180),
	})
	filter := BuildCameraFilter(camera, 640, 360, 60, 2, "/run/user/1/reel/render.sendcmd")
	if filter == nil {
		t.Fatal("expected a camera filter")
	}
	if !strings.HasPrefix(filter.Graph, "zoompan=") {
		t.Fatalf("graph = %q", filter.Graph)
	}
	for _, want := range []string{"s=640x360", "fps=60", "zoom"} {
		if !strings.Contains(filter.Graph, want) {
			t.Fatalf("graph %q missing %q", filter.Graph, want)
		}
	}
	if filter.Sendcmd != "" {
		t.Fatalf("small path should not write sendcmd: %q", filter.Sendcmd)
	}
}

func TestDensePathKeepsExpressionShallow(t *testing.T) {
	// 128 keyframes is the expression limit. The old nested if() chain tripped
	// ffmpeg's MAX_DEPTH (100) at about 48 keyframes and lost the take; the
	// balanced sum must stay far below it.
	frames := make([]Keyframe, 0, 128)
	for step := 0; step < 128; step++ {
		zoom := 1.0
		if step%2 == 1 {
			zoom = 2
		}
		frames = append(frames, project.NewKeyframe(float64(step)*0.25, zoom, 320, 180))
	}
	filter := BuildCameraFilter(testCamera(frames), 640, 360, 60, 32, "/tmp/never")
	if filter == nil {
		t.Fatal("expected a camera filter")
	}
	if filter.Sendcmd != "" {
		t.Fatal("128 keyframes should stay on zoompan")
	}
	if strings.Contains(filter.Graph, "if(") {
		t.Fatal("graph still uses a nested if() chain")
	}
	if nesting := testMaxNesting(filter.Graph); nesting > 24 {
		t.Fatalf("expression nesting %d is too deep", nesting)
	}
}

func TestKeyframesOnSameFrameDoNotDivideByZero(t *testing.T) {
	frames := []Keyframe{
		project.NewKeyframe(1, 1, 320, 180),
		project.NewKeyframe(1.001, 2, 320, 180),
	}
	if got := piecewise(frames, 60, "smoothstep", func(frame Keyframe) float64 { return frame.Zoom }); got != "2" {
		t.Fatalf("piecewise = %q, want 2", got)
	}
}

func TestSpringCameraUsesSpringExpression(t *testing.T) {
	camera := testCamera([]Keyframe{
		project.NewKeyframe(0, 1, 320, 180),
		project.NewKeyframe(1, 2, 320, 180),
	})
	camera.Easing = "spring"
	filter := BuildCameraFilter(camera, 640, 360, 60, 1, "/run/user/1/reel/render.sendcmd")
	if filter == nil {
		t.Fatal("expected a camera filter")
	}
	if !strings.HasPrefix(filter.Graph, "zoompan=") {
		t.Fatalf("graph = %q", filter.Graph)
	}
	if !strings.Contains(filter.Graph, "exp(-") {
		t.Fatalf("spring expression missing exp(-): %q", filter.Graph)
	}
	if strings.Contains(filter.Graph, "(3-2*") {
		t.Fatal("spring camera rendered with smoothstep")
	}
}

func TestNoZoomMeansNoCameraFilter(t *testing.T) {
	still := testCamera([]Keyframe{
		project.NewKeyframe(0, 1, 320, 180),
		project.NewKeyframe(2, 1, 320, 180),
	})
	if filter := BuildCameraFilter(still, 640, 360, 60, 2, "/tmp/never"); filter != nil {
		t.Fatalf("still camera produced %#v", filter)
	}
	var off Camera
	if off.NeedsZoom() {
		t.Fatal("zero camera needs zoom")
	}
}

func TestSingleKeyframeHoldsConstantZoom(t *testing.T) {
	camera := testCamera([]Keyframe{project.NewKeyframe(1, 2, 480, 180)})
	filter := BuildCameraFilter(camera, 640, 360, 30, 3, "/tmp/never")
	if filter == nil {
		t.Fatal("expected a camera filter")
	}
	if !strings.HasPrefix(filter.Graph, "zoompan=") {
		t.Fatalf("graph = %q", filter.Graph)
	}
	if !strings.Contains(filter.Graph, "z='2'") {
		t.Fatalf("graph missing constant zoom: %q", filter.Graph)
	}
}

func TestStyleOffDisablesZoomedKeyframes(t *testing.T) {
	camera := testCamera([]Keyframe{
		project.NewKeyframe(0, 1, 320, 180),
		project.NewKeyframe(1, 2, 320, 180),
	})
	camera.Style = "off"
	if filter := BuildCameraFilter(camera, 640, 360, 60, 2, "/tmp/never"); filter != nil {
		t.Fatalf("off camera produced %#v", filter)
	}
}

func TestLargePathSwitchesToSendcmd(t *testing.T) {
	frames := make([]Keyframe, 0, 1500)
	zoom := 1.0
	for step := 0; step < 1500; step++ {
		frames = append(frames, project.NewKeyframe(float64(step)*0.1, zoom, 300+float64(step), 180))
		if zoom > 1.5 {
			zoom = 1
		} else {
			zoom = 2
		}
	}
	filter := BuildCameraFilter(testCamera(frames), 640, 360, 60, 60, "/run/user/1/reel/render.sendcmd")
	if filter == nil {
		t.Fatal("expected a camera filter")
	}
	if !strings.HasPrefix(filter.Graph, "sendcmd=f='") {
		t.Fatalf("graph = %q", filter.Graph)
	}
	if !strings.Contains(filter.Graph, "scale=640:360") {
		t.Fatalf("graph missing scale: %q", filter.Graph)
	}
	if !strings.Contains(filter.Sendcmd, "crop w") {
		t.Fatalf("script missing crop: %q", filter.Sendcmd)
	}
	if !strings.Contains(filter.Sendcmd, "0.000000 crop w") {
		t.Fatalf("script missing first frame: %q", filter.Sendcmd)
	}
}

func TestSendcmdFallbackNeverCropsOutsideSource(t *testing.T) {
	camera := testCamera([]Keyframe{
		project.NewKeyframe(0, 1, 0, 0),
		project.NewKeyframe(1, 2, 0, 0),
		project.NewKeyframe(2, 1, 640, 360),
	})
	script := sendcmdScript(camera, 640, 360, 10, 2)
	sawZoom := false
	for _, line := range strings.Split(strings.TrimSpace(script), "\n") {
		parts := strings.Fields(line)
		if len(parts) != 4 {
			t.Fatalf("unexpected line %q", line)
		}
		if _, err := strconv.ParseFloat(parts[0], 64); err != nil {
			t.Fatalf("bad timestamp in %q", line)
		}
		if parts[1] != "crop" {
			t.Fatalf("unexpected command in %q", line)
		}
		value, err := strconv.ParseInt(strings.TrimSuffix(parts[3], ";"), 10, 64)
		if err != nil {
			t.Fatalf("bad value in %q", line)
		}
		switch parts[2] {
		case "w":
			if value < 2 || value > 640 || value%2 != 0 {
				t.Fatalf("bad width %d", value)
			}
			if value < 640 {
				sawZoom = true
			}
		case "h":
			if value < 2 || value > 360 || value%2 != 0 {
				t.Fatalf("bad height %d", value)
			}
		case "x", "y":
			if value < 0 {
				t.Fatalf("negative %s: %d", parts[2], value)
			}
		default:
			t.Fatalf("unexpected command %q", parts[2])
		}
	}
	if !sawZoom {
		t.Fatal("script never zoomed")
	}
}

func TestExpressionNumbersAreCompact(t *testing.T) {
	tests := []struct {
		value float64
		want  string
	}{
		{60, "60"},
		{1.5, "1.5"},
		{math.Copysign(0, -1), "0"},
		{math.NaN(), "0"},
		{0.000001, "0.000001"},
	}
	for _, tt := range tests {
		if got := expressionNumber(tt.value); got != tt.want {
			t.Fatalf("expressionNumber(%v) = %q, want %q", tt.value, got, tt.want)
		}
	}
}
