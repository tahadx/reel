package zoom

import (
	"fmt"
	"math"
	"os/exec"
	"strconv"

	"github.com/tahadx/reel/internal/motion"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// Analysis sampling. The grid itself lives in activity.go; these are the
// sample size the grid is measured from.
const (
	refinerSampleWidth  = 160
	refinerSampleHeight = 90
	refinerSampleFPS    = 8.0
	// The longest span sampled for one block. Typing keeps going and a caret
	// blinks, so a long block does not need every frame.
	refinerMaxWindowSecs = 8.0
)

// Refiner samples a take around a block and answers where the camera should
// point.
type Refiner struct {
	video   string
	log     string
	offset  float64
	samples []motion.Sample
}

// NewRefiner builds a refiner for a take. trimStart converts saved-take time
// back to raw capture time.
func NewRefiner(paths platform.Paths, video string, trimStart float64) *Refiner {
	return &Refiner{
		video:  video,
		log:    paths.Log,
		offset: math.Max(trimStart, 0),
	}
}

// WithSamples adds pointer samples in raw telemetry time, used to follow a
// drag.
func (r *Refiner) WithSamples(samples []motion.Sample) *Refiner {
	r.samples = samples
	return r
}

// Targets is the camera track for a block that eases in at enter and holds
// until hold, given the click centroid. The first point replaces the click
// when the click area was quiet; a pointer drag after the click is followed
// continuously.
func (r *Refiner) Targets(enter, hold, cx, cy, width, height float64) []project.Target {
	var points []project.Target
	start := math.Max(enter+r.offset, 0)
	span := platform.Clamp(hold+r.offset-start, 0, refinerMaxWindowSecs)
	if frames, ok := r.sample(start, span); ok {
		if activity, ok := motion.ActivityFromFrames(frames); ok {
			if x, y, moved := activity.Retarget(cx, cy, width, height); moved {
				points = append(points, project.Target{T: enter, X: x, Y: y})
				platform.LogTo(r.log, fmt.Sprintf(
					"finalize: zoom target moved from (%.0f,%.0f) to (%.0f,%.0f) at %.2fs; the click area was quiet",
					cx, cy, x, y, enter,
				))
			}
		}
	}
	if len(points) == 0 {
		points = append(points, project.Target{T: enter, X: cx, Y: cy})
	}

	if len(r.samples) > 0 {
		saved := make([]motion.Sample, len(r.samples))
		for index, sample := range r.samples {
			saved[index] = motion.Sample{T: sample.T - r.offset, X: sample.X, Y: sample.Y}
		}
		drag := motion.DragTargets(saved, enter, hold, width)
		if len(drag) > 0 {
			count := len(drag)
			for _, point := range drag {
				if point.T > enter+0.01 {
					points = append(points, project.Target{T: point.T, X: point.X, Y: point.Y})
				}
			}
			platform.LogTo(r.log, fmt.Sprintf(
				"finalize: zoom follows a drag of %d points at %.2fs", count, enter,
			))
		}
	}
	return points
}

// sample decodes a window of the take into small grey frames.
func (r *Refiner) sample(start, duration float64) ([][]byte, bool) {
	if duration < 0.1 || !platform.IsRegularFile(r.video) {
		return nil, false
	}
	filter := fmt.Sprintf(
		"fps=%s,scale=%d:%d:flags=area,format=gray",
		strconv.FormatFloat(refinerSampleFPS, 'g', -1, 64),
		refinerSampleWidth, refinerSampleHeight,
	)
	cmd := exec.Command("ffmpeg",
		"-v", "error", "-nostdin",
		"-ss", fmt.Sprintf("%.3f", start),
		"-i", r.video,
		"-t", fmt.Sprintf("%.3f", duration),
		"-vf", filter,
		"-f", "rawvideo", "-",
	)
	cmd.Stdin = nil
	output, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	size := refinerSampleWidth * refinerSampleHeight
	frames := make([][]byte, 0, len(output)/size)
	for offset := 0; offset+size <= len(output); offset += size {
		frame := make([]byte, size)
		copy(frame, output[offset:offset+size])
		frames = append(frames, frame)
	}
	if len(frames) < 2 {
		return nil, false
	}
	return frames, true
}
