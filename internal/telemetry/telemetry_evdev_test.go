package telemetry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testFlatSpace() CaptureSpace {
	space := testMonitorSpace()
	space.scale = 1
	space.sourceWidth = 2560
	space.sourceHeight = 1440
	return space
}

func newTestTelemetryWriter(t *testing.T) (*telemetryWriter, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.telemetry.jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return &telemetryWriter{file: file, t0: time.Now(), t0ns: 1}, path
}

func testInputEvent(kind, code uint16, value int32) inputEvent {
	return inputEvent{Type: kind, Code: code, Value: value}
}

func applyTestEvents(
	t *testing.T,
	writer *telemetryWriter,
	space CaptureSpace,
	tracker *pointerTracker,
	tap *tapState,
	caps pointerCaps,
	tapsEnabled bool,
	cursor func() (float64, float64, bool),
	zoom func() float64,
	input *pendingInput,
	events []inputEvent,
) {
	t.Helper()
	for _, event := range events {
		handleInputEvent(event, &space, tracker, tap, caps, tapsEnabled, writer, cursor, zoom, input)
	}
}

func mouseCaps() pointerCaps {
	return pointerCaps{relative: true}
}

func touchpadCaps() pointerCaps {
	return pointerCaps{absolute: true, touch: true}
}

func noCursor() (float64, float64, bool) {
	return 0, 0, false
}

func fixedCursor(x, y float64) func() (float64, float64, bool) {
	return func() (float64, float64, bool) { return x, y, true }
}

func oneZoom() float64 { return 1 }

func TestWheelReportBecomesNormalizedScrollLines(t *testing.T) {
	writer, path := newTestTelemetryWriter(t)
	space := testFlatSpace()
	tracker := knownTracker(100, 200)
	input := pendingInput{}
	tap := tapState{}

	applyTestEvents(t, writer, space, tracker, &tap, mouseCaps(), true, noCursor, oneZoom, &input, []inputEvent{
		testInputEvent(evRel, relWheelHi, 120),
		testInputEvent(evSyn, synReport, 0),
		testInputEvent(evRel, relWheelHi, -240),
		testInputEvent(evSyn, synReport, 0),
	})

	lines := readTelemetryLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %#v", len(lines), lines)
	}
	if lines[0]["type"] != "scroll" || lines[0]["delta"] != 1.0 || lines[0]["x"] != 100.0 {
		t.Errorf("first scroll = %#v", lines[0])
	}
	if lines[1]["delta"] != -2.0 {
		t.Errorf("second scroll = %#v", lines[1])
	}
}

func TestRelativeMovementAndClickBecomeLines(t *testing.T) {
	writer, path := newTestTelemetryWriter(t)
	space := testFlatSpace()
	tracker := knownTracker(100, 200)
	input := pendingInput{}
	tap := tapState{}

	applyTestEvents(t, writer, space, tracker, &tap, mouseCaps(), true, noCursor, oneZoom, &input, []inputEvent{
		testInputEvent(evRel, relX, 10),
		testInputEvent(evRel, relY, 5),
		testInputEvent(evSyn, synReport, 0),
		testInputEvent(evKey, btnLeft, 1),
	})

	lines := readTelemetryLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %#v", len(lines), lines)
	}
	if lines[0]["type"] != "move" || lines[0]["x"] != 110.0 || lines[0]["y"] != 205.0 {
		t.Errorf("move = %#v", lines[0])
	}
	if lines[1]["type"] != "button" || lines[1]["state"] != "down" ||
		lines[1]["x"] != 110.0 || lines[1]["y"] != 205.0 {
		t.Errorf("button = %#v", lines[1])
	}
}

func TestPressInsideReportsReleaseOutside(t *testing.T) {
	writer, path := newTestTelemetryWriter(t)
	space := testFlatSpace()
	space.width, space.height = 640, 360
	space.sourceWidth, space.sourceHeight = 640, 360
	tracker := knownTracker(600, 300)
	input := pendingInput{}
	tap := tapState{}

	applyTestEvents(t, writer, space, tracker, &tap, mouseCaps(), true, noCursor, oneZoom, &input, []inputEvent{
		testInputEvent(evKey, btnLeft, 1),
		testInputEvent(evRel, relX, 200),
		testInputEvent(evSyn, synReport, 0),
		testInputEvent(evKey, btnLeft, 0),
	})

	var states []string
	for _, line := range readTelemetryLines(t, path) {
		if line["type"] == "button" {
			state, _ := line["state"].(string)
			states = append(states, state)
		}
	}
	if len(states) != 2 || states[0] != "down" || states[1] != "up" {
		t.Errorf("button states = %v, want [down up]", states)
	}
}

func TestClickOutsideCaptureIsNotRecorded(t *testing.T) {
	writer, path := newTestTelemetryWriter(t)
	space := testFlatSpace()
	space.width, space.height = 640, 360
	space.sourceWidth, space.sourceHeight = 640, 360
	tracker := knownTracker(900, 500)
	input := pendingInput{}
	tap := tapState{}

	applyTestEvents(t, writer, space, tracker, &tap, mouseCaps(), true, noCursor, oneZoom, &input, []inputEvent{
		testInputEvent(evKey, btnLeft, 1),
		testInputEvent(evKey, btnLeft, 0),
	})

	if lines := readTelemetryLines(t, path); len(lines) != 0 {
		t.Errorf("outside click recorded: %#v", lines)
	}
}

func TestTouchpadTapBecomesALeftClickAtTheCursor(t *testing.T) {
	writer, path := newTestTelemetryWriter(t)
	space := testFlatSpace()
	tracker := knownTracker(0, 0)
	input := pendingInput{}
	tap := tapState{}

	applyTestEvents(t, writer, space, tracker, &tap, touchpadCaps(), true, fixedCursor(640, 480), oneZoom, &input, []inputEvent{
		testInputEvent(evAbs, absX, 1200),
		testInputEvent(evAbs, absY, 800),
		testInputEvent(evKey, btnTouch, 1),
		testInputEvent(evSyn, synReport, 0),
		testInputEvent(evAbs, absX, 1201),
		testInputEvent(evKey, btnTouch, 0),
	})

	lines := readTelemetryLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("a tap is a press and a release, got %d: %#v", len(lines), lines)
	}
	if lines[0]["type"] != "button" || lines[0]["button"] != "left" ||
		lines[0]["state"] != "down" || lines[0]["x"] != 640.0 || lines[0]["y"] != 480.0 {
		t.Errorf("tap down = %#v", lines[0])
	}
	if lines[1]["state"] != "up" {
		t.Errorf("tap up = %#v", lines[1])
	}
}

func TestDragOrSecondFingerIsNotATap(t *testing.T) {
	cases := map[string][]inputEvent{
		"drag": {
			testInputEvent(evAbs, absX, 1200),
			testInputEvent(evAbs, absX, 1800),
		},
		"two fingers": {
			testInputEvent(evKey, btnToolTwo, 1),
		},
	}
	for name, middle := range cases {
		writer, path := newTestTelemetryWriter(t)
		space := testFlatSpace()
		tracker := knownTracker(0, 0)
		input := pendingInput{}
		tap := tapState{}
		events := []inputEvent{testInputEvent(evKey, btnTouch, 1)}
		events = append(events, middle...)
		events = append(events, testInputEvent(evKey, btnTouch, 0))

		applyTestEvents(t, writer, space, tracker, &tap, touchpadCaps(), true, fixedCursor(640, 480), oneZoom, &input, events)
		if lines := readTelemetryLines(t, path); len(lines) != 0 {
			t.Errorf("%s became a click: %#v", name, lines)
		}
	}
}

func TestPhysicalClickDoesNotAlsoEmitATap(t *testing.T) {
	writer, path := newTestTelemetryWriter(t)
	space := testFlatSpace()
	tracker := knownTracker(0, 0)
	input := pendingInput{}
	tap := tapState{}

	applyTestEvents(t, writer, space, tracker, &tap, touchpadCaps(), true, fixedCursor(640, 480), oneZoom, &input, []inputEvent{
		testInputEvent(evKey, btnTouch, 1),
		testInputEvent(evKey, btnLeft, 1),
		testInputEvent(evKey, btnLeft, 0),
		testInputEvent(evKey, btnTouch, 0),
	})

	lines := readTelemetryLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("press and release expected, got %d: %#v", len(lines), lines)
	}
	if lines[0]["state"] != "down" || lines[1]["state"] != "up" {
		t.Errorf("states = %#v %#v", lines[0], lines[1])
	}
}

func TestTapsStaySilentWhenTapToClickIsOff(t *testing.T) {
	writer, path := newTestTelemetryWriter(t)
	space := testFlatSpace()
	tracker := knownTracker(0, 0)
	input := pendingInput{}
	tap := tapState{}

	applyTestEvents(t, writer, space, tracker, &tap, touchpadCaps(), false, fixedCursor(640, 480), oneZoom, &input, []inputEvent{
		testInputEvent(evKey, btnTouch, 1),
		testInputEvent(evKey, btnTouch, 0),
	})
	if lines := readTelemetryLines(t, path); len(lines) != 0 {
		t.Errorf("tap recorded while tap-to-click is off: %#v", lines)
	}
}

func TestSysfsCapabilityWordsKeepKernelOrder(t *testing.T) {
	root := t.TempDir()
	keyPath := filepath.Join(root, "key")
	relPath := filepath.Join(root, "rel")
	absPath := filepath.Join(root, "abs")

	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(keyPath, "ff0000 0 0 0 0\n")
	write(relPath, "1943\n")
	write(absPath, "0\n")

	keys, ok := readCapabilityBits(keyPath)
	if !ok {
		t.Fatal("cannot read key bits")
	}
	if !bitmapHas(keys, btnLeft) || bitmapHas(keys, btnTouch) {
		t.Errorf("mouse key bits = %v", keys)
	}
	relative, ok := readCapabilityBits(relPath)
	if !ok {
		t.Fatal("cannot read rel bits")
	}
	if !bitmapHas(relative, relX) || !bitmapHas(relative, relY) || !bitmapHas(relative, relWheel) {
		t.Errorf("rel bits = %v", relative)
	}
	absolute, ok := readCapabilityBits(absPath)
	if !ok {
		t.Fatal("cannot read abs bits")
	}
	if bitmapHas(absolute, absX) {
		t.Errorf("abs bits = %v", absolute)
	}

	write(keyPath, "e520 10000 0 0 0 0\n")
	write(absPath, "2e0800000000003\n")
	keys, _ = readCapabilityBits(keyPath)
	if !bitmapHas(keys, btnLeft) || !bitmapHas(keys, btnTouch) {
		t.Errorf("touchpad key bits = %v", keys)
	}
	absolute, _ = readCapabilityBits(absPath)
	if !bitmapHas(absolute, absX) || !bitmapHas(absolute, absY) ||
		!bitmapHas(absolute, absMTPosX) || !bitmapHas(absolute, absMTPosY) {
		t.Errorf("touchpad abs bits = %v", absolute)
	}

	write(keyPath, "0\n")
	keys, _ = readCapabilityBits(keyPath)
	if bitmapHas(keys, btnLeft) {
		t.Errorf("empty key bits = %v", keys)
	}
}
