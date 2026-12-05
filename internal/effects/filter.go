package effects

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// Above this length the per-keyframe expressions are replaced by a generated
// sendcmd script, as the render contract requires.
const expressionLimit = 64 * 1024

// A keyframe path this dense is cheaper to drive with sendcmd than with an
// expression evaluated per output frame. Correctness no longer depends on
// this limit; piecewise keeps the expression tree shallow.
const expressionKeyframeLimit = 128

// CameraFilterResult is the ffmpeg camera graph and, when the graph reads a
// generated sendcmd script, that script's contents.
type CameraFilterResult struct {
	Graph   string
	Sendcmd string
}

// BuildCameraFilter builds the camera graph for a project camera. Small
// keyframe paths use zoompan expressions over the output frame number; a path
// whose expressions exceed expressionLimit switches to a generated sendcmd
// script driving crop, then scales back to the source size.
func BuildCameraFilter(camera Camera, width, height uint32, fps, duration float64, sendcmdPath string) *CameraFilterResult {
	if !camera.NeedsZoom() {
		return nil
	}
	z := piecewise(camera.Keyframes, fps, camera.Easing, func(frame Keyframe) float64 { return frame.Zoom })
	centerX := piecewise(camera.Keyframes, fps, camera.Easing, func(frame Keyframe) float64 { return frame.X })
	centerY := piecewise(camera.Keyframes, fps, camera.Easing, func(frame Keyframe) float64 { return frame.Y })
	// zoom in the x/y expressions is the zoompan filter's current z, so the
	// top-left follows the eased zoom without repeating the z expression.
	x := fmt.Sprintf("max(0,min((%s)-iw/(2*zoom),iw-iw/zoom))", centerX)
	y := fmt.Sprintf("max(0,min((%s)-ih/(2*zoom),ih-ih/zoom))", centerY)

	if len(camera.Keyframes) <= expressionKeyframeLimit &&
		len(z) <= expressionLimit && len(x) <= expressionLimit && len(y) <= expressionLimit {
		fpsText := expressionNumber(fps)
		return &CameraFilterResult{
			Graph: fmt.Sprintf("zoompan=z='%s':x='%s':y='%s':d=1:s=%dx%d:fps=%s", z, x, y, width, height, fpsText),
		}
	}

	script := sendcmdScript(camera, width, height, fps, duration)
	return &CameraFilterResult{
		Graph: fmt.Sprintf(
			"sendcmd=f='%s',crop=w=%d:h=%d:x=0:y=0,scale=%d:%d",
			escapeFilterValue(sendcmdPath),
			width, height, width, height,
		),
		Sendcmd: script,
	}
}

// piecewise is an eased interpolation for one camera field over output frame
// numbers.
//
// The value is a flat sum of per-segment curves, summed as a balanced tree.
// The old chain of nested if() calls produced an expression tree as deep as
// the keyframe count, and ffmpeg 9 rejects anything deeper than MAX_DEPTH
// (100). That made the save pass fail on takes with around 48 zoom keyframes.
// A balanced sum has logarithmic depth, so long paths stay on the faster
// zoompan path; expressionLimit still hands very large paths to sendcmd.
func piecewise(frames []Keyframe, fps float64, easing string, value func(Keyframe) float64) string {
	points := make([][2]float64, 0, len(frames))
	for _, frame := range frames {
		mark := math.Max(math.Round(frame.T*fps), 0)
		sample := value(frame)
		if len(points) > 0 && math.Abs(points[len(points)-1][0]-mark) < 0.5 {
			// Keyframes that land on the same output frame are an instant
			// jump; keep the later value so the segment has no zero span.
			points[len(points)-1][1] = sample
		} else {
			points = append(points, [2]float64{mark, sample})
		}
	}
	if len(points) == 0 {
		return "1"
	}
	first := points[0][1]
	spring := easing == "spring"
	var terms []string
	for index := 0; index+1 < len(points); index++ {
		start, from := points[index][0], points[index][1]
		end, to := points[index+1][0], points[index+1][1]
		span := end - start
		if span <= 0 || math.Abs(to-from) < 1e-9 {
			continue
		}
		u := fmt.Sprintf("max(0,min(1,(on-%s)/%s))", expressionNumber(start), expressionNumber(span))
		progress := fmt.Sprintf("%s*%s*(3-2*%s)", u, u, u)
		if spring {
			if factor, norm, correction, ok := project.SpringShape(span / fps); ok {
				factorText := expressionNumber(factor)
				normText := expressionNumber(norm)
				correctionText := expressionNumber(correction)
				progress = fmt.Sprintf(
					"((1-(1+%s*%s)*exp(-%s*%s))/%s+%s*%s*%s*(1-%s))",
					factorText, u, factorText, u, normText, correctionText, u, u, u,
				)
			}
		}
		terms = append(terms, fmt.Sprintf("(%s-%s)*%s", expressionNumber(to), expressionNumber(from), progress))
	}
	if len(terms) == 0 {
		return expressionNumber(first)
	}
	level := terms
	for len(level) > 1 {
		next := make([]string, 0, (len(level)+1)/2)
		for index := 0; index < len(level); index += 2 {
			if index+1 < len(level) {
				next = append(next, fmt.Sprintf("(%s+%s)", level[index], level[index+1]))
			} else {
				next = append(next, level[index])
			}
		}
		level = next
	}
	return fmt.Sprintf("(%s+%s)", expressionNumber(first), level[0])
}

// sendcmdScript is the per-frame crop commands for the large-path fallback.
// sendcmd runs before crop, so the command at 0.0 applies to the first frame.
func sendcmdScript(camera Camera, width, height uint32, fps, duration float64) string {
	if !platform.Finite(fps) || fps <= 0 {
		fps = 60
	}
	last := 0.0
	if len(camera.Keyframes) > 0 {
		last = camera.Keyframes[len(camera.Keyframes)-1].T
	}
	if !platform.Finite(duration) || duration <= 0 {
		duration = last + 1
	}
	frames := uint64(math.Max(math.Ceil(duration*fps), 1))

	sourceW := float64(width)
	sourceH := float64(height)
	var script strings.Builder
	type viewport struct {
		w, h uint32
		x, y int64
	}
	var previous *viewport
	for frame := uint64(0); frame <= frames; frame++ {
		t := float64(frame) / fps
		zoom, cx, cy := camera.ViewportAt(t, sourceW, sourceH)
		viewW := evenDimension(sourceW/zoom, width)
		viewH := evenDimension(sourceH/zoom, height)
		maxX := int64(platform.SaturatingSub(width, viewW))
		maxY := int64(platform.SaturatingSub(height, viewH))
		x := clampInt64(roundToInt64(cx-float64(viewW)/2), 0, maxX)
		y := clampInt64(roundToInt64(cy-float64(viewH)/2), 0, maxY)
		current := viewport{w: viewW, h: viewH, x: x, y: y}
		if previous != nil && *previous == current {
			continue
		}
		previous = &current
		stamp := fmt.Sprintf("%.6f", t)
		fmt.Fprintf(&script,
			"%s crop w %d;\n%s crop h %d;\n%s crop x %d;\n%s crop y %d;\n",
			stamp, viewW, stamp, viewH, stamp, x, stamp, y,
		)
	}
	return script.String()
}

// evenDimension keeps a crop even for yuv420p and never larger than the source.
func evenDimension(value float64, limit uint32) uint32 {
	maximum := limit &^ 1
	if maximum < 2 {
		maximum = 2
	}
	dimension := roundToInt64(value)
	if dimension < 2 {
		dimension = 2
	}
	if dimension > int64(maximum) {
		dimension = int64(maximum)
	}
	d := uint32(dimension)
	if d%2 == 1 {
		d--
	}
	if d < 2 {
		d = 2
	}
	return d
}

// expressionNumber renders an expression number compactly: six decimals, no
// trailing zeros, no negative zero, and "0" for a non-platform.Finite value.
func expressionNumber(value float64) string {
	if !platform.Finite(value) {
		return "0"
	}
	if math.Abs(value) < 5e-7 {
		value = 0
	}
	text := strconv.FormatFloat(value, 'f', 6, 64)
	for strings.Contains(text, ".") && strings.HasSuffix(text, "0") {
		text = strings.TrimSuffix(text, "0")
	}
	text = strings.TrimSuffix(text, ".")
	if text == "-0" {
		text = "0"
	}
	return text
}

func roundToInt64(value float64) int64 {
	if math.IsNaN(value) {
		return 0
	}
	if value >= math.MaxInt64 {
		return math.MaxInt64
	}
	if value <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(math.Round(value))
}

func clampInt64(value, low, high int64) int64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
