package zoom

import (
	"path/filepath"
	"testing"

	"github.com/tahadx/reel/internal/motion"
	"github.com/tahadx/reel/internal/platform"
)

func TestDragIsFollowedBetweenClicks(t *testing.T) {
	samples := []motion.Sample{{T: 1.0, X: 720, Y: 720}}
	for step := 1; step <= 20; step++ {
		t := 1.0 + float64(step)*0.1
		samples = append(samples, motion.Sample{
			T: t,
			X: 720 + float64(step)*20,
			Y: 720 + float64(step)*10,
		})
	}

	points := motion.DragTargets(samples, 1.0, 1.9, 2880)
	if len(points) < 5 {
		t.Fatalf("points = %#v", points)
	}
	for index := 1; index < len(points); index++ {
		if points[index-1].T > points[index].T {
			t.Fatalf("points out of order: %#v", points)
		}
	}
	last := points[len(points)-1]
	if last.X <= 1000 || last.Y <= 900 {
		t.Fatalf("last point = (%v,%v)", last.X, last.Y)
	}
}

func TestSingleJumpIsNotADrag(t *testing.T) {
	samples := []motion.Sample{
		{T: 1.0, X: 720, Y: 720},
		{T: 1.05, X: 2000, Y: 1200},
		{T: 1.6, X: 2000, Y: 1200},
	}
	if points := motion.DragTargets(samples, 1.0, 1.9, 2880); len(points) != 0 {
		t.Fatalf("a single jump became a drag: %#v", points)
	}
}

func TestMoveAfterDragWindowIsNotADrag(t *testing.T) {
	var samples []motion.Sample
	for step := 0; step <= 10; step++ {
		samples = append(samples, motion.Sample{T: 1.0 + float64(step)*0.1, X: 720, Y: 720})
	}
	for step := 1; step <= 10; step++ {
		samples = append(samples, motion.Sample{T: 2.0 + float64(step)*0.1, X: 720 + float64(step)*30, Y: 720})
	}
	if points := motion.DragTargets(samples, 1.0, 1.9, 2880); len(points) != 0 {
		t.Fatalf("a late move became a drag: %#v", points)
	}
}

func TestRefinerTargetsFallsBackToClickWithoutVideo(t *testing.T) {
	root := t.TempDir()
	refiner := NewRefiner(platform.ForTest(root), filepath.Join(root, "missing.mp4"), 0)
	points := refiner.Targets(1.0, 1.9, 720, 720, 2880, 1620)
	if len(points) != 1 {
		t.Fatalf("points = %#v", points)
	}
	if points[0].T != 1.0 || points[0].X != 720 || points[0].Y != 720 {
		t.Fatalf("click target = %#v", points[0])
	}
}

func TestRefinerFollowsASampledDrag(t *testing.T) {
	root := t.TempDir()
	var samples []motion.Sample
	for step := 1; step <= 20; step++ {
		t := 1.0 + float64(step)*0.1
		samples = append(samples, motion.Sample{
			T: t,
			X: 720 + float64(step)*20,
			Y: 720 + float64(step)*10,
		})
	}
	// The raw telemetry is in capture time; a one second trim shifts it back.
	refiner := NewRefiner(platform.ForTest(root), filepath.Join(root, "missing.mp4"), 1.0).WithSamples(samples)
	points := refiner.Targets(0.0, 0.9, 720, 720, 2880, 1620)
	if len(points) < 2 {
		t.Fatalf("no drag points: %#v", points)
	}
	last := points[len(points)-1]
	if last.X <= 1000 || last.Y <= 900 {
		t.Fatalf("last point = (%v,%v)", last.X, last.Y)
	}
}
