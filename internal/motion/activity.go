package motion

import (
	"math"

	"github.com/tahadx/reel/internal/platform"
)

// Analysis grid over the sampled frame.
const (
	ActivityGridX = 16
	ActivityGridY = 9

	sampleWidth  = 160
	sampleHeight = 90

	maxWindowSecs   = 8.0
	clusterShare    = 0.35
	quietShare      = 0.25
	minCellChange   = 1.5
	maxClusterShare = 0.5
	minClusterCells = 2
	minMoveShare    = 0.05

	dragStartSecs = 0.75
	dragMinSecs   = 0.30
	dragMinShare  = 0.04
	dragStopSecs  = 0.30
	dragMaxSecs   = 6.0
	dragStepSecs  = 0.12
)

// Sample is one pointer position in telemetry time.
type Sample struct {
	T float64
	X float64
	Y float64
}

// Activity is the mean absolute change per pixel, cell by cell, over a
// sampled window.
type Activity struct {
	cells []float64
}

// ActivityFromFrames accumulates the change between consecutive grey frames.
// Frames must be sampleWidth*sampleHeight bytes.
func ActivityFromFrames(frames [][]byte) (Activity, bool) {
	pixels := sampleWidth * sampleHeight
	if len(frames) < 2 {
		return Activity{}, false
	}
	for _, frame := range frames {
		if len(frame) != pixels {
			return Activity{}, false
		}
	}

	total := make([]float64, ActivityGridX*ActivityGridY)
	counts := make([]uint64, ActivityGridX*ActivityGridY)
	for index := 1; index < len(frames); index++ {
		before, after := frames[index-1], frames[index]
		for gy := 0; gy < ActivityGridY; gy++ {
			y0 := gy * sampleHeight / ActivityGridY
			y1 := (gy + 1) * sampleHeight / ActivityGridY
			for gx := 0; gx < ActivityGridX; gx++ {
				x0 := gx * sampleWidth / ActivityGridX
				x1 := (gx + 1) * sampleWidth / ActivityGridX
				cell := gy*ActivityGridX + gx
				var sum uint64
				for y := y0; y < y1; y++ {
					row := y * sampleWidth
					for x := x0; x < x1; x++ {
						sum += uint64(absDiff(before[row+x], after[row+x]))
					}
				}
				total[cell] += float64(sum)
				counts[cell] += uint64((y1 - y0) * (x1 - x0))
			}
		}
	}

	cells := make([]float64, len(total))
	for index, sum := range total {
		if counts[index] == 0 {
			continue
		}
		cells[index] = sum / float64(counts[index])
	}
	return Activity{cells: cells}, true
}

func absDiff(a, b byte) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// Retarget is the camera centre to use instead of (cx, cy), or ok=false to
// keep the click. Only a quiet click area and one compact patch of change
// count.
func (a Activity) Retarget(cx, cy, width, height float64) (x, y float64, ok bool) {
	if !platform.Finite(cx) || !platform.Finite(cy) || width <= 0 || height <= 0 {
		return 0, 0, false
	}
	busiest := 0.0
	for _, score := range a.cells {
		busiest = math.Max(busiest, score)
	}
	if busiest < minCellChange {
		return 0, 0, false
	}

	clickX := min(max(math.Floor(cx/width*ActivityGridX), 0), ActivityGridX-1)
	clickY := min(max(math.Floor(cy/height*ActivityGridY), 0), ActivityGridY-1)
	nearClick := 0.0
	for gy := maxInt(0, int(clickY)-1); gy <= minInt(int(clickY)+1, ActivityGridY-1); gy++ {
		for gx := maxInt(0, int(clickX)-1); gx <= minInt(int(clickX)+1, ActivityGridX-1); gx++ {
			nearClick = math.Max(nearClick, a.cells[gy*ActivityGridX+gx])
		}
	}
	if nearClick >= quietShare*busiest {
		return 0, 0, false
	}

	var weight, sumX, sumY float64
	cells := 0
	for index, score := range a.cells {
		if score < clusterShare*busiest {
			continue
		}
		cells++
		weight += score
		gx := index % ActivityGridX
		gy := index / ActivityGridX
		sumX += score * (float64(gx) + 0.5) / ActivityGridX * width
		sumY += score * (float64(gy) + 0.5) / ActivityGridY * height
	}
	if cells < minClusterCells || weight <= 0 ||
		float64(cells) > maxClusterShare*(ActivityGridX*ActivityGridY) {
		return 0, 0, false
	}

	x, y = sumX/weight, sumY/weight
	moved := math.Hypot(x-cx, y-cy)
	if moved < minMoveShare*width {
		return 0, 0, false
	}
	return x, y, true
}

// DragTargets follows a pointer drag that starts just after the click.
// Returns saved-take time, x, y points, starting at the last still sample
// before the pointer moved.
func DragTargets(samples []Sample, enter, hold, width float64) []Sample {
	if width <= 0 || len(samples) < 2 {
		return nil
	}

	var points []Sample
	var start *Sample
	var previous *Sample
	lastMove := enter
	startLimit := math.Max(hold, enter+dragStartSecs)

	for index := range samples {
		sample := samples[index]
		if sample.T < enter-0.15 || sample.T > enter+dragMaxSecs {
			continue
		}
		if previous == nil {
			previous = &samples[index]
			continue
		}
		step := sampleDistance(*previous, sample)
		if start == nil {
			if sample.T <= startLimit && step >= 2.0 {
				start = previous
				points = append(points, *previous, sample)
				lastMove = sample.T
			}
			previous = &samples[index]
			continue
		}
		points = append(points, sample)
		if step >= 2.0 {
			lastMove = sample.T
		}
		previous = &samples[index]
		if sample.T-lastMove > dragStopSecs {
			break
		}
	}

	if start == nil || len(points) == 0 {
		return nil
	}
	end := points[len(points)-1]
	if lastMove-start.T < dragMinSecs || sampleDistance(*start, end) < dragMinShare*width {
		return nil
	}

	out := []Sample{*start}
	next := start.T + dragStepSecs
	for _, point := range points[1:] {
		if point.T >= next {
			out = append(out, point)
			next = point.T + dragStepSecs
		}
	}
	if out[len(out)-1].T != end.T {
		out = append(out, end)
	}
	SmoothPositions(out)
	return out
}

func sampleDistance(a, b Sample) float64 {
	return math.Hypot(a.X-b.X, a.Y-b.Y)
}

// SmoothPositions applies three-point smoothing, keeping the endpoints exact.
func SmoothPositions(points []Sample) {
	if len(points) < 3 {
		return
	}
	original := make([]Sample, len(points))
	copy(original, points)
	for index := 1; index < len(points)-1; index++ {
		before, here, after := original[index-1], original[index], original[index+1]
		points[index].X = (before.X + 2*here.X + after.X) / 4
		points[index].Y = (before.Y + 2*here.Y + after.Y) / 4
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
