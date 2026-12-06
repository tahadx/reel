// Package motion turns telemetry events into automatic zoom and pan
// decisions: click classification, spring smoothing, and activity detection.
package motion

import (
	"math"

	"github.com/tahadx/reel/internal/platform"
)

// Click and drag thresholds. A long press is usually a context menu, a text
// selection, or a drag.
const (
	ClickMaxHoldSecs    = 0.280
	ClickMaxTravelPx    = 15.0
	DragCancelPx        = 20.0
	ZoomInHalfLifeSecs  = 0.180
	ZoomOutHalfLifeSecs = 0.260
	SpringEpsilon       = 0.001
)

// Click is one click in telemetry time.
type Click struct {
	T    float64
	X    float64
	Y    float64
	Zoom float64
}

// Press is one press or release position in telemetry time.
type Press struct {
	T float64
	X float64
	Y float64
}

func NewPress(t, x, y float64) Press {
	return Press{T: t, X: x, Y: y}
}

// ScrollTick is one scroll-wheel or touchpad report in telemetry time.
type ScrollTick struct {
	T     float64
	X     float64
	Y     float64
	Delta float64
}

// QualifiesAsClick reports whether a short, still press/release pair is a
// click. A drag or a hold is not.
func QualifiesAsClick(press, release Press) bool {
	if !platform.Finite(press.T) || !platform.Finite(press.X) || !platform.Finite(press.Y) ||
		!platform.Finite(release.T) || !platform.Finite(release.X) || !platform.Finite(release.Y) {
		return false
	}
	held := release.T - press.T
	if held < 0 || held > ClickMaxHoldSecs+1e-9 {
		return false
	}
	dx := release.X - press.X
	dy := release.Y - press.Y
	return dx*dx+dy*dy <= ClickMaxTravelPx*ClickMaxTravelPx+1e-9
}

// UnpairedPressIsClick reports whether a press that never reported a release
// was still a click. Only a truncated telemetry log reaches this.
func UnpairedPressIsClick(press Press, samples []Sample) bool {
	if !platform.Finite(press.T) || !platform.Finite(press.X) || !platform.Finite(press.Y) {
		return false
	}
	for _, sample := range samples {
		if sample.T < press.T-1e-9 || sample.T > press.T+ClickMaxHoldSecs+1e-9 {
			continue
		}
		if !platform.Finite(sample.X) || !platform.Finite(sample.Y) {
			continue
		}
		dx := sample.X - press.X
		dy := sample.Y - press.Y
		if dx*dx+dy*dy > DragCancelPx*DragCancelPx+1e-9 {
			return false
		}
	}
	return true
}

// Spring is a critically damped second-order spring. Retargeting changes only
// the target; the current value and velocity are kept, so a click in the
// middle of a zoom-out cannot make the camera jump.
type Spring struct {
	value    float64
	velocity float64
	target   float64
	halfLife float64
}

// NewSpring builds a settled spring at value.
func NewSpring(value, halfLife float64) Spring {
	if !platform.Finite(value) {
		value = 0
	}
	return Spring{value: value, target: value, halfLife: validHalfLife(halfLife)}
}

// Value is the current spring position.
func (s Spring) Value() float64 { return s.value }

// Retarget moves the target without disturbing the state already in flight.
func (s *Spring) Retarget(target, halfLife float64) {
	if platform.Finite(target) {
		s.target = target
	}
	s.halfLife = validHalfLife(halfLife)
}

// Step advances the exact critically damped solution by dt seconds.
func (s *Spring) Step(dt float64) {
	if !platform.Finite(dt) || dt <= 0 {
		return
	}
	omega := math.Ln2 / s.halfLife
	decay := math.Exp(-omega * dt)
	a := s.value - s.target
	b := s.velocity + omega*a
	next := s.target + (a+b*dt)*decay
	nextVelocity := (b - omega*(a+b*dt)) * decay
	if platform.Finite(next) {
		s.value = next
	}
	if platform.Finite(nextVelocity) {
		s.velocity = nextVelocity
	}
}

// Settled reports whether the spring is within epsilon of its target.
func (s Spring) Settled(epsilon float64) bool {
	limit := math.Max(math.Abs(epsilon), 1e-9)
	return math.Abs(s.value-s.target) <= limit && math.Abs(s.velocity) <= limit
}

func validHalfLife(halfLife float64) float64 {
	if platform.Finite(halfLife) && halfLife > 0 {
		return halfLife
	}
	return ZoomInHalfLifeSecs
}

// ZoomHalfLife is slower on the way out so the context returns gently.
func ZoomHalfLife(current, target float64) float64 {
	if target > current {
		return ZoomInHalfLifeSecs
	}
	return ZoomOutHalfLifeSecs
}
