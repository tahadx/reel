package telemetry

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tahadx/reel/internal/platform"
	"golang.org/x/sys/unix"
)

// tapState is the in-progress contact on a touch device, used to turn a tap
// into a click. Taps never reach evdev; libinput turns them into a button
// press above the device node.
type tapState struct {
	downAt   time.Time
	hasDown  bool
	xSet     bool
	xMin     float64
	xMax     float64
	ySet     bool
	yMin     float64
	yMax     float64
	multi    bool
	physical bool
}

func (t *tapState) begin() {
	t.downAt = time.Now()
	t.hasDown = true
	t.xSet, t.ySet = false, false
	t.multi, t.physical = false, false
}

func tapTrack(set *bool, low, high *float64, value float64) {
	if !*set {
		*low, *high, *set = value, value, true
		return
	}
	*low = math.Min(*low, value)
	*high = math.Max(*high, value)
}

func (t *tapState) trackX(value float64) { tapTrack(&t.xSet, &t.xMin, &t.xMax, value) }
func (t *tapState) trackY(value float64) { tapTrack(&t.ySet, &t.yMin, &t.yMax, value) }

func (t *tapState) travelled() float64 {
	span := func(set bool, low, high float64) float64 {
		if !set {
			return 0
		}
		return math.Abs(high - low)
	}
	return math.Hypot(span(t.xSet, t.xMin, t.xMax), span(t.ySet, t.yMin, t.yMax))
}

func (t *tapState) isTap() bool {
	return t.hasDown &&
		time.Since(t.downAt).Seconds() <= tapMaxSecs &&
		!t.multi &&
		!t.physical &&
		t.travelled() <= tapSlop
}

// pointerTracker integrates relative movement between compositor resyncs.
type pointerTracker struct {
	x float64
	y float64
}

func knownTracker(x, y float64) *pointerTracker {
	return &pointerTracker{x: x, y: y}
}

func (p *pointerTracker) apply(dx, dy float64) {
	p.x += dx
	p.y += dy
}

func (p *pointerTracker) resync(x, y float64) {
	p.x, p.y = x, y
}

func (p *pointerTracker) position() (float64, float64) {
	return p.x, p.y
}

// pendingInput is the events gathered between two SYN_REPORTs.
type pendingInput struct {
	dx      float64
	dy      float64
	wheel   float64
	wheelHi float64
	// A press that started inside the capture must still report its release,
	// even when the pointer was dragged out of frame.
	pressed [3]bool
}

func (p *pendingInput) flushMove(tracker *pointerTracker, space *CaptureSpace, writer *telemetryWriter) {
	if p.dx == 0 && p.dy == 0 {
		return
	}
	tracker.apply(p.dx, p.dy)
	x, y := tracker.position()
	x, y = space.toCapture(x, y)
	writer.write(moveValue(writer.t(), x, y))
	p.dx, p.dy = 0, 0
}

func (p *pendingInput) flushScroll(tracker *pointerTracker, space *CaptureSpace, writer *telemetryWriter) {
	if p.wheel == 0 && p.wheelHi == 0 {
		return
	}
	delta := p.wheel
	if p.wheelHi != 0 {
		delta = p.wheelHi / 120
	}
	p.wheel, p.wheelHi = 0, 0
	// The 10 Hz compositor resync keeps the tracked position current.
	x, y := tracker.position()
	x, y = space.toCapture(x, y)
	if !space.bounds().Contains(x, y) {
		// A wheel event on another monitor is not part of this take.
		return
	}
	writer.write(scrollValue(writer.t(), x, y, delta))
}

// runListener reads pointer events until stopped.
func runListener(devices []*inputDevice, space CaptureSpace, zoomFile string, writer *telemetryWriter, stop <-chan struct{}) {
	defer func() {
		for _, device := range devices {
			_ = device.file.Close()
		}
	}()
	zoomNow := func() float64 { return readTelemetryZoom(zoomFile) }

	// The initial position is not a movement; record one sync so consumers can
	// distinguish a fresh start from a corrected drift.
	var tracker *pointerTracker
	initialSync := false
	if x, y, ok := cursorPosition(); ok {
		tracker = knownTracker(x, y)
		initialSync = true
	} else {
		x, y := space.centreLogical()
		tracker = knownTracker(x, y)
	}
	if initialSync {
		x, y := tracker.position()
		x, y = space.toCapture(x, y)
		writer.write(syncValue(writer.t(), x, y, "hyprctl", zoomNow()))
	}

	nextSync := time.Now()
	input := pendingInput{}
	// Taps are synthesized above evdev by the compositor, so only look for
	// them when the compositor turns taps into clicks.
	tapsEnabled := tapToClick()

	for len(devices) > 0 {
		select {
		case <-stop:
			return
		default:
		}
		fds := make([]unix.PollFd, len(devices))
		for index, device := range devices {
			fds[index] = unix.PollFd{Fd: int32(device.file.Fd()), Events: unix.POLLIN}
		}
		_, err := unix.Poll(fds, pollTimeoutMS)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}

		var dead []int
		for index, fd := range fds {
			if fd.Revents&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
				dead = append(dead, index)
				continue
			}
			if fd.Revents&unix.POLLIN == 0 {
				continue
			}
			events, count, err := readInputEvents(devices[index])
			if err == nil {
				caps := devices[index].caps
				tap := &devices[index].tap
				for eventIndex := 0; eventIndex < count; eventIndex++ {
					handleInputEvent(
						events[eventIndex], &space, tracker, tap, caps, tapsEnabled,
						writer, cursorPosition, zoomNow, &input,
					)
				}
			} else if !errors.Is(err, syscall.EAGAIN) &&
				!errors.Is(err, syscall.EWOULDBLOCK) &&
				!errors.Is(err, syscall.EINTR) {
				dead = append(dead, index)
			}
		}
		sort.Ints(dead)
		for index := len(dead) - 1; index >= 0; index-- {
			deviceIndex := dead[index]
			_ = devices[deviceIndex].file.Close()
			devices = append(devices[:deviceIndex], devices[deviceIndex+1:]...)
		}

		// Resync at about 10 Hz. The compositor position is authoritative;
		// integrating relative events between resyncs keeps motion smooth.
		if !time.Now().Before(nextSync) {
			if x, y, ok := cursorPosition(); ok {
				tracker.resync(x, y)
				x, y = space.toCapture(x, y)
				writer.write(syncValue(writer.t(), x, y, "hyprctl", zoomNow()))
			}
			nextSync = time.Now().Add(syncInterval)
		}
	}
}

func readInputEvents(device *inputDevice) ([]inputEvent, int, error) {
	buffer := make([]byte, inputEventSize*inputEventBatch)
	read, err := device.file.Read(buffer)
	if err != nil {
		return nil, 0, err
	}
	count := read / inputEventSize
	if count > inputEventBatch {
		count = inputEventBatch
	}
	events := make([]inputEvent, count)
	for index := 0; index < count; index++ {
		events[index] = decodeInputEvent(buffer[index*inputEventSize:])
	}
	return events, count, nil
}

func handleInputEvent(
	event inputEvent,
	space *CaptureSpace,
	tracker *pointerTracker,
	tap *tapState,
	caps pointerCaps,
	tapsEnabled bool,
	writer *telemetryWriter,
	cursor func() (float64, float64, bool),
	zoom func() float64,
	input *pendingInput,
) {
	switch event.Type {
	case evRel:
		switch event.Code {
		case relX:
			input.dx += float64(event.Value)
		case relY:
			input.dy += float64(event.Value)
		case relWheel:
			input.wheel += float64(event.Value)
		case relWheelHi:
			input.wheelHi += float64(event.Value)
		}
	case evAbs:
		if event.Code == absX || event.Code == absMTPosX {
			tap.trackX(float64(event.Value))
		} else if event.Code == absY || event.Code == absMTPosY {
			tap.trackY(float64(event.Value))
		}
	case evKey:
		// A tap only exists as a contact: libinput turns it into a button
		// press above evdev, so watch BTN_TOUCH and synthesize the click.
		if event.Code == btnTouch {
			if event.Value == 1 {
				tap.begin()
			} else if event.Value == 0 {
				if tap.hasDown {
					click := tapsEnabled && caps.touch && tap.isTap()
					tap.hasDown = false
					if click {
						emitTap(writer, space, tracker, cursor, zoom)
					}
				}
			}
			return
		}
		if event.Code == btnToolTwo || event.Code == btnToolThree ||
			event.Code == btnToolFour || event.Code == btnToolFive {
			if event.Value >= 1 {
				tap.multi = true
			}
			return
		}
		button, ok := buttonName(event.Code)
		if !ok {
			return
		}
		slot := 2
		if button == "left" {
			slot = 0
		} else if button == "right" {
			slot = 1
		}
		var state string
		if event.Value == 0 {
			state = "up"
		} else if event.Value == 1 {
			state = "down"
		} else {
			return
		}
		if state == "down" {
			tap.physical = true
		}
		input.flushMove(tracker, space, writer)
		x, y := pointerPosition(tracker, space, caps.absolute && !caps.relative, cursor)
		if state == "down" {
			// A press outside a window/area take, or on another monitor, must
			// never become a zoom target inside the recorded frame.
			if !space.bounds().Contains(x, y) {
				return
			}
			input.pressed[slot] = true
		} else if !input.pressed[slot] {
			// An orphan release (the press was outside the capture).
			return
		} else {
			input.pressed[slot] = false
		}
		var factor *float64
		if state == "down" {
			value := zoom()
			factor = &value
		}
		writer.write(buttonValue(writer.t(), button, state, x, y, factor))
	case evSyn:
		if event.Code == synReport {
			input.flushMove(tracker, space, writer)
			input.flushScroll(tracker, space, writer)
		}
	}
}

// pointerPosition is where the pointer is right now, in capture pixels.
func pointerPosition(tracker *pointerTracker, space *CaptureSpace, absolute bool, cursor func() (float64, float64, bool)) (float64, float64) {
	if absolute {
		if x, y, ok := cursor(); ok {
			return space.toCapture(x, y)
		}
	}
	x, y := tracker.position()
	return space.toCapture(x, y)
}

// emitTap emits one left click for a tap. The contact had no evdev button
// event, so the compositor is asked for the cursor position.
func emitTap(
	writer *telemetryWriter,
	space *CaptureSpace,
	tracker *pointerTracker,
	cursor func() (float64, float64, bool),
	zoom func() float64,
) {
	clickT := writer.t()
	// The zoom at the contact, before the settle wait can see a later step.
	factor := zoom()
	// The compositor sees the same kernel event after this process; give it a
	// moment to move the cursor onto the tap.
	time.Sleep(tapSettle)
	x, y := pointerPosition(tracker, space, true, cursor)
	writer.write(buttonValue(clickT, "left", "down", x, y, &factor))
	writer.write(buttonValue(clickT, "left", "up", x, y, nil))
}

// tapToClick reports whether the compositor turns touchpad taps into clicks.
func tapToClick() bool {
	out, err := platform.RunStdoutWithin(300*time.Millisecond, "hyprctl", "getoption", "input:touchpad:tap-to-click")
	return err == nil && strings.Contains(out, "bool: true")
}

func buttonName(code uint16) (string, bool) {
	switch code {
	case btnLeft:
		return "left", true
	case btnRight:
		return "right", true
	case btnMiddle:
		return "middle", true
	default:
		return "", false
	}
}

func cursorPosition() (float64, float64, bool) {
	text, err := platform.RunStdoutWithin(300*time.Millisecond, "hyprctl", "cursorpos")
	if err != nil {
		return 0, 0, false
	}
	xText, yText, found := strings.Cut(strings.TrimSpace(text), ",")
	if !found {
		return 0, 0, false
	}
	x, errX := strconv.ParseFloat(strings.TrimSpace(xText), 64)
	y, errY := strconv.ParseFloat(strings.TrimSpace(yText), 64)
	if errX != nil || errY != nil || !platform.Finite(x) || !platform.Finite(y) {
		return 0, 0, false
	}
	return x, y, true
}
