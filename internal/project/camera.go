package project

import (
	"math"
	"sort"

	"github.com/tahadx/reel/internal/platform"
)

type Target struct {
	T float64
	X float64
	Y float64
}

// TargetRefiner may move a block's centre over time. It receives the block's
// saved-take window and the click centroid, and returns a camera track
// starting at enter, or nil to keep the click.
type TargetRefiner func(enter, hold, cx, cy float64) []Target

// BuildCameraForCapture turns clicks into the save-pass camera. Bounds are the
// encoded frame in capture-local pixels; mode names the monitor, window, or
// area take.
func BuildCameraForCapture(clicks []Click, enabled bool, depth float64, bounds CaptureBounds, mode CaptureMode, trimStart float64, _ []ScrollTick, refine TargetRefiner) Camera {
	style := "off"
	if enabled {
		style = "auto"
	}
	camera := Camera{
		Style:     style,
		Depth:     ValidDepth(depth),
		Easing:    "spring",
		Keyframes: []Keyframe{},
	}
	if !enabled {
		return camera
	}

	if mode == CaptureMonitor {
		bounds = FrameBounds(bounds.Width, bounds.Height)
	} else if !bounds.Valid() {
		bounds = FrameBounds(bounds.Width, bounds.Height)
	}
	width, height := bounds.Width, bounds.Height
	if width <= 0 || height <= 0 {
		return camera
	}

	clicks = ClicksInCapture(clicks, bounds, trimStart)
	if len(clicks) == 0 {
		return camera
	}

	type block struct {
		enter   float64
		hold    float64
		targets []Target
	}

	clusters := ClusterClicks(clicks)
	blocks := make([]block, 0, len(clusters))
	for _, cluster := range clusters {
		first := cluster[0]
		last := cluster[len(cluster)-1]
		count := float64(len(cluster))
		enter := math.Max(first.T, 0)
		hold := math.Max(last.T+HoldAfterLastSecs, enter)
		var clickX, clickY float64
		for _, click := range cluster {
			clickX += click.X
			clickY += click.Y
		}
		clickX /= count
		clickY /= count

		var targets []Target
		if refine != nil {
			targets = refine(enter, hold, clickX, clickY)
		}
		targets = retainTargets(targets)
		sort.SliceStable(targets, func(i, j int) bool { return targets[i].T < targets[j].T })
		for index := range targets {
			targets[index].T = math.Max(targets[index].T, enter)
		}
		if len(targets) == 0 {
			targets = []Target{{T: enter, X: clickX, Y: clickY}}
		} else {
			targets[0].T = enter
		}
		lastTarget := enter
		if len(targets) > 0 {
			lastTarget = targets[len(targets)-1].T
		}
		if lastTarget > hold+0.01 {
			hold = lastTarget + HoldAfterLastSecs/2
		}
		blocks = append(blocks, block{enter: enter, hold: hold, targets: targets})
	}

	// Keep the historical grouping rule: blocks whose old half-second windows
	// would overlap stay zoomed and pan.
	type span struct{ first, last int }
	var groups []span
	for index := 0; index < len(blocks); {
		first := index
		last := index
		for last+1 < len(blocks) && blocks[last+1].enter-blocks[last].hold <= 2*EaseMinSecs {
			last++
		}
		groups = append(groups, span{first: first, last: last})
		index = last + 1
	}

	eases := make([][2]float64, len(groups))
	for group, groupSpan := range groups {
		// Ease in before the click so the spring lands on it instead of
		// snapping, then give the exit the full spring so the camera relaxes
		// after the block.
		entry := math.Min(blocks[groupSpan.first].enter, ZoomInSecs)
		var exit float64
		if group+1 == len(groups) {
			exit = SpringMoveSecs
		} else {
			gap := blocks[groups[group+1].first].enter - blocks[groupSpan.last].hold
			exit = transitionSecs(gap)
		}
		eases[group] = [2]float64{entry, exit}
	}

	centreX := bounds.X + width/2
	centreY := bounds.Y + height/2
	deadband := math.Min(width, height) / camera.Depth * PanDeadband
	var frames []Keyframe
	for group, groupSpan := range groups {
		entry, exit := eases[group][0], eases[group][1]
		firstBlock := blocks[groupSpan.first]
		start := math.Max(firstBlock.enter-entry, 0)
		pushFrame(&frames, NewKeyframe(start, 1, centreX, centreY))
		at := math.Max(firstBlock.enter, start+0.001)
		firstTarget := firstBlock.targets[0]
		currentX, currentY := bounds.ClampCenter(firstTarget.X, firstTarget.Y, camera.Depth)
		pushFrame(&frames, NewKeyframe(at, camera.Depth, currentX, currentY))
		lastT := at
		pushTargets(&frames, firstBlock.targets, &currentX, &currentY, &lastT, bounds, camera.Depth, deadband)

		for _, next := range blocks[groupSpan.first+1 : groupSpan.last+1] {
			nextEnter := math.Max(next.enter, lastT+0.001)
			nextTarget := next.targets[0]
			nextX, nextY := bounds.ClampCenter(nextTarget.X, nextTarget.Y, camera.Depth)
			dx := nextX - currentX
			dy := nextY - currentY
			if math.Hypot(dx, dy) > deadband {
				panStart := nextEnter - PanSecs
				if panStart > lastT+0.001 {
					pushFrame(&frames, NewKeyframe(panStart, camera.Depth, currentX, currentY))
				}
				pushFrame(&frames, NewKeyframe(nextEnter, camera.Depth, nextX, nextY))
				currentX, currentY = nextX, nextY
				lastT = nextEnter
			}
			pushTargets(&frames, next.targets, &currentX, &currentY, &lastT, bounds, camera.Depth, deadband)
		}

		finalBlock := blocks[groupSpan.last]
		hold := math.Max(finalBlock.hold, lastT+0.001)
		pushFrame(&frames, NewKeyframe(hold, camera.Depth, currentX, currentY))
		pushFrame(&frames, NewKeyframe(hold+exit, 1, centreX, centreY))
	}

	camera.Keyframes = frames
	camera.normalizeIn(bounds)
	return camera
}

func retainTargets(targets []Target) []Target {
	out := targets[:0]
	for _, target := range targets {
		if platform.Finite(target.T) && platform.Finite(target.X) && platform.Finite(target.Y) {
			out = append(out, target)
		}
	}
	return out
}

// transitionSecs is the time for one side of the move between two separate
// blocks.
func transitionSecs(gap float64) float64 {
	return platform.Clamp((gap-restBetweenBlocks)/2, EaseMinSecs, SpringMoveSecs)
}

// pushTargets appends the later points of one block, panning between them.
func pushTargets(frames *[]Keyframe, targets []Target, currentX, currentY, lastT *float64, bounds CaptureBounds, depth, deadband float64) {
	for _, target := range targets[1:] {
		at := math.Max(target.T, *lastT+0.001)
		nextX, nextY := bounds.ClampCenter(target.X, target.Y, depth)
		moved := math.Hypot(nextX-*currentX, nextY-*currentY)
		if at-*lastT > PanSecs+0.02 {
			if moved <= deadband {
				continue
			}
			panStart := at - PanSecs
			if panStart > *lastT+0.001 {
				pushFrame(frames, NewKeyframe(panStart, depth, *currentX, *currentY))
			}
			pushFrame(frames, NewKeyframe(at, depth, nextX, nextY))
		} else {
			if moved <= 1.0 {
				continue
			}
			pushFrame(frames, NewKeyframe(at, depth, nextX, nextY))
		}
		*currentX, *currentY = nextX, nextY
		*lastT = at
	}
}

func pushFrame(frames *[]Keyframe, frame Keyframe) {
	if len(*frames) > 0 {
		last := (*frames)[len(*frames)-1]
		if math.Abs(last.T-frame.T) < 1e-9 {
			return
		}
	}
	*frames = append(*frames, frame)
}

// ClusterClicks greedily groups clicks that are close in time and space.
func ClusterClicks(clicks []Click) [][]Click {
	sorted := make([]Click, 0, len(clicks))
	for _, click := range clicks {
		if platform.Finite(click.T) && platform.Finite(click.X) && platform.Finite(click.Y) {
			sorted = append(sorted, click)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].T < sorted[j].T })

	var clusters [][]Click
	var centroidX, centroidY float64
	for _, click := range sorted {
		joins := false
		if len(clusters) > 0 {
			cluster := clusters[len(clusters)-1]
			last := cluster[len(cluster)-1]
			closeInTime := click.T-last.T <= ClusterGapSecs+1e-9
			closeInSpace := math.Hypot(click.X-centroidX, click.Y-centroidY) <= ClusterRadiusPx+1e-9
			joins = closeInTime && closeInSpace
		}
		if joins {
			cluster := clusters[len(clusters)-1]
			cluster = append(cluster, click)
			clusters[len(clusters)-1] = cluster
			count := float64(len(cluster))
			centroidX += (click.X - centroidX) / count
			centroidY += (click.Y - centroidY) / count
			continue
		}
		clusters = append(clusters, []Click{click})
		centroidX, centroidY = click.X, click.Y
	}
	return clusters
}

// NeedsZoom reports whether at least one keyframe magnifies the frame.
func (c Camera) NeedsZoom() bool {
	if c.Style == "off" {
		return false
	}
	for _, frame := range c.Keyframes {
		if frame.Zoom > 1+1e-9 {
			return true
		}
	}
	return false
}

// Normalize sorts keyframes, enforces zoom >= 1, and clamps every centre.
func (c *Camera) Normalize(width, height float64) {
	c.normalizeIn(FrameBounds(width, height))
}

func (c *Camera) normalizeIn(bounds CaptureBounds) {
	c.Style = ValidCameraStyle(c.Style)
	c.Depth = ValidDepth(c.Depth)
	c.Easing = ValidEasing(c.Easing)

	frames := make([]Keyframe, 0, len(c.Keyframes))
	for _, frame := range c.Keyframes {
		if platform.Finite(frame.T) && platform.Finite(frame.Zoom) {
			frames = append(frames, frame)
		}
	}
	sort.SliceStable(frames, func(i, j int) bool { return frames[i].T < frames[j].T })

	folded := make([]Keyframe, 0, len(frames))
	for _, frame := range frames {
		frame.T = math.Max(frame.T, 0)
		frame.Zoom = math.Max(frame.Zoom, 1)
		if bounds.Valid() {
			frame.X, frame.Y = bounds.ClampCenter(frame.X, frame.Y, frame.Zoom)
		}
		if len(folded) > 0 {
			last := &folded[len(folded)-1]
			if math.Abs(last.T-frame.T) < 1e-9 {
				*last = frame
				continue
			}
		}
		folded = append(folded, frame)
	}
	c.Keyframes = folded
}

// ViewportAt is the eased viewport at saved-take time t.
func (c Camera) ViewportAt(t, width, height float64) (zoom, x, y float64) {
	if len(c.Keyframes) == 0 {
		return 1, width / 2, height / 2
	}
	if t <= c.Keyframes[0].T {
		frame := c.Keyframes[0]
		frame.ClampCenter(width, height)
		return frame.Zoom, frame.X, frame.Y
	}
	for index := 1; index < len(c.Keyframes); index++ {
		a, b := c.Keyframes[index-1], c.Keyframes[index]
		if t <= b.T {
			span := b.T - a.T
			raw := 1.0
			if span > 0 {
				raw = (t - a.T) / span
			}
			u := Smoothstep(raw)
			if c.Easing == "spring" {
				u = SpringEase(raw, span)
			}
			frame := NewKeyframe(
				t,
				a.Zoom+(b.Zoom-a.Zoom)*u,
				a.X+(b.X-a.X)*u,
				a.Y+(b.Y-a.Y)*u,
			)
			frame.ClampCenter(width, height)
			return frame.Zoom, frame.X, frame.Y
		}
	}
	frame := c.Keyframes[len(c.Keyframes)-1]
	frame.ClampCenter(width, height)
	return frame.Zoom, frame.X, frame.Y
}

// Smoothstep is the historical camera curve.
func Smoothstep(u float64) float64 {
	u = platform.Clamp(u, 0, 1)
	return u * u * (3 - 2*u)
}

// SpringShape is the shape of one spring-eased segment.
func SpringShape(span float64) (factor, norm, correction float64, ok bool) {
	if !platform.Finite(span) || span <= 0 {
		return 0, 0, 0, false
	}
	factor = math.Min(span*math.Ln2/SpringEaseHalfLife, springEaseMaxFactor)
	if factor < 0.05 {
		return 0, 0, 0, false
	}
	tail := math.Exp(-factor)
	norm = 1 - (1+factor)*tail
	if !platform.Finite(norm) || norm < 1e-9 {
		return 0, 0, 0, false
	}
	correction = factor * factor * tail / norm
	return factor, norm, correction, true
}

// SpringEase is progress through a spring-eased segment.
func SpringEase(u, span float64) float64 {
	u = platform.Clamp(u, 0, 1)
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	factor, norm, correction, ok := SpringShape(span)
	if !ok {
		return Smoothstep(u)
	}
	x := factor * u
	base := (1 - (1+x)*math.Exp(-x)) / norm
	return platform.Clamp(base+correction*u*u*(1-u), 0, 1)
}

// ValidEasing keeps the easing a project actually supports.
func ValidEasing(easing string) string {
	if easing == "spring" {
		return "spring"
	}
	return "smoothstep"
}

// ValidCameraStyle maps a camera style to auto or off.
func ValidCameraStyle(style string) string {
	if style == "auto" || style == "subtle" || style == "cinematic" || style == "close" {
		return "auto"
	}
	return "off"
}

// ValidDepth keeps a zoom depth inside the contract.
func ValidDepth(depth float64) float64 {
	for _, allowed := range Depths {
		if math.Abs(allowed-depth) < 1e-9 {
			return allowed
		}
	}
	return 2
}

// ClicksInCapture is the click set the save pass works from: only clicks
// inside the capture, in saved-take time, in order.
func ClicksInCapture(clicks []Click, bounds CaptureBounds, trimStart float64) []Click {
	trim := math.Max(trimStart, 0)
	out := make([]Click, 0, len(clicks))
	for _, click := range clicks {
		if !platform.Finite(click.T) || !bounds.Contains(click.X, click.Y) {
			continue
		}
		out = append(out, Click{T: math.Max(click.T-trim, 0), X: click.X, Y: click.Y, Zoom: click.Zoom})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}
