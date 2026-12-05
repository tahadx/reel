package telemetry

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/tahadx/reel/internal/motion"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// ZoomSample is one compositor zoom sample in telemetry time.
type ZoomSample struct {
	T     float64
	Value float64
}

// Telemetry is the part of a telemetry file the save pass needs.
type Telemetry struct {
	Presses    []motion.Click
	Clicks     []motion.Click
	Samples    []motion.Sample
	Zooms      []ZoomSample
	VideoStart float64
	Scrolls    []motion.ScrollTick
	Capture    project.Capture
	Width      uint32
	Height     uint32
	FPS        float64
	StopT      float64
}

// ParseTelemetry reads a telemetry file. Malformed lines are skipped rather
// than failing the save: a truncated log still has usable clicks.
func ParseTelemetry(text []byte) *Telemetry {
	telemetry := &Telemetry{Capture: project.DefaultCapture()}
	var pending [2]*motion.Press
	var pendingZoom [2]float64 = [2]float64{1, 1}

	for _, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			continue
		}
		recordZoom, hasRecordZoom := platform.NumberAt(record, "zoom")
		if !hasRecordZoom || !platform.Finite(recordZoom) || recordZoom < 1 {
			hasRecordZoom = false
		}
		if stamp, ok := platform.NumberAt(record, "t"); ok && hasRecordZoom && platform.Finite(stamp) {
			telemetry.Zooms = append(telemetry.Zooms, ZoomSample{T: stamp, Value: recordZoom})
		}

		switch platform.StringAt(record, "type") {
		case "start":
			telemetry.Width = platform.NestedNumber(record, "capture", "width")
			telemetry.Height = platform.NestedNumber(record, "capture", "height")
			telemetry.FPS, _ = platform.NumberAt(record, "fps")
			if capture, ok := platform.ObjectAt(record, "capture"); ok {
				telemetry.Capture = project.Capture{
					Kind:    platform.StringAt(capture, "kind"),
					Target:  platform.StringAt(capture, "target"),
					Monitor: platform.StringAt(capture, "monitor"),
				}
			}
		case "button":
			t, okT := platform.NumberAt(record, "t")
			x, okX := platform.NumberAt(record, "x")
			y, okY := platform.NumberAt(record, "y")
			if !okT || !okX || !okY {
				continue
			}
			zoom := 1.0
			if hasRecordZoom {
				zoom = recordZoom
			}
			state := platform.StringAt(record, "state")
			if state == "down" && platform.Finite(t) && platform.Finite(x) && platform.Finite(y) {
				telemetry.Presses = append(telemetry.Presses, motion.Click{T: t, X: x, Y: y, Zoom: zoom})
			}
			button := platform.StringAt(record, "button")
			if button == "" {
				button = "left"
			}
			index, ok := clickButtonIndex(button)
			if !ok {
				continue
			}
			point := motion.NewPress(t, x, y)
			if state == "down" {
				pending[index] = &point
				pendingZoom[index] = zoom
			} else if state == "up" {
				press := pending[index]
				if press == nil {
					continue
				}
				pending[index] = nil
				if motion.QualifiesAsClick(*press, point) {
					telemetry.Clicks = append(telemetry.Clicks, motion.Click{
						T: press.T, X: press.X, Y: press.Y, Zoom: pendingZoom[index],
					})
				}
			}
		case "move", "sync":
			t, okT := platform.NumberAt(record, "t")
			x, okX := platform.NumberAt(record, "x")
			y, okY := platform.NumberAt(record, "y")
			if !okT || !okX || !okY {
				continue
			}
			if platform.Finite(t) && platform.Finite(x) && platform.Finite(y) {
				telemetry.Samples = append(telemetry.Samples, motion.Sample{T: t, X: x, Y: y})
			}
		case "scroll":
			t, okT := platform.NumberAt(record, "t")
			x, okX := platform.NumberAt(record, "x")
			y, okY := platform.NumberAt(record, "y")
			if !okT || !okX || !okY {
				continue
			}
			delta, _ := platform.NumberAt(record, "delta")
			if platform.Finite(t) && platform.Finite(x) && platform.Finite(y) && platform.Finite(delta) {
				telemetry.Scrolls = append(telemetry.Scrolls, motion.ScrollTick{T: t, X: x, Y: y, Delta: delta})
			}
		case "stop":
			telemetry.StopT, _ = platform.NumberAt(record, "t")
		case "video":
			if offset, ok := platform.NumberAt(record, "offset"); ok && platform.Finite(offset) && offset >= 0 {
				telemetry.VideoStart = offset
			}
		}
	}

	if telemetry.VideoStart > 0 {
		offset := telemetry.VideoStart
		for index := range telemetry.Presses {
			telemetry.Presses[index].T -= offset
		}
		for index := range telemetry.Clicks {
			telemetry.Clicks[index].T -= offset
		}
		for index := range telemetry.Samples {
			telemetry.Samples[index].T -= offset
		}
		for index := range telemetry.Zooms {
			telemetry.Zooms[index].T -= offset
		}
		for index := range telemetry.Scrolls {
			telemetry.Scrolls[index].T -= offset
		}
		for index := range pending {
			if pending[index] != nil {
				pending[index].T -= offset
			}
		}
		telemetry.StopT -= offset
	}

	telemetry.Presses = retainClicks(telemetry.Presses, 0)
	telemetry.Clicks = retainClicks(telemetry.Clicks, 0)
	telemetry.Scrolls = retainScrolls(telemetry.Scrolls, 0)
	sort.SliceStable(telemetry.Samples, func(i, j int) bool {
		return telemetry.Samples[i].T < telemetry.Samples[j].T
	})
	sort.SliceStable(telemetry.Zooms, func(i, j int) bool {
		return telemetry.Zooms[i].T < telemetry.Zooms[j].T
	})
	sort.SliceStable(telemetry.Scrolls, func(i, j int) bool {
		return telemetry.Scrolls[i].T < telemetry.Scrolls[j].T
	})

	for index, press := range pending {
		if press == nil {
			continue
		}
		if !motion.UnpairedPressIsClick(*press, telemetry.Samples) {
			continue
		}
		if press.T < 0 {
			continue
		}
		telemetry.Clicks = append(telemetry.Clicks, motion.Click{
			T: press.T, X: press.X, Y: press.Y, Zoom: pendingZoom[index],
		})
	}
	sort.SliceStable(telemetry.Clicks, func(i, j int) bool {
		return telemetry.Clicks[i].T < telemetry.Clicks[j].T
	})
	sort.SliceStable(telemetry.Presses, func(i, j int) bool {
		return telemetry.Presses[i].T < telemetry.Presses[j].T
	})
	return telemetry
}

// ZoomAt is the compositor zoom live at telemetry time t. The timeline is
// sparse, so the last sample at or before t wins.
func (t Telemetry) ZoomAt(at float64) float64 {
	if !platform.Finite(at) {
		return 1
	}
	for index := len(t.Zooms) - 1; index >= 0; index-- {
		if t.Zooms[index].T <= at+1e-9 {
			return t.Zooms[index].Value
		}
	}
	return 1
}

func clickButtonIndex(button string) (int, bool) {
	if button == "left" {
		return 0, true
	}
	if button == "right" {
		return 1, true
	}
	return 0, false
}

func retainClicks(clicks []motion.Click, minimum float64) []motion.Click {
	out := clicks[:0]
	for _, click := range clicks {
		if click.T >= minimum {
			out = append(out, click)
		}
	}
	return out
}

func retainScrolls(scrolls []motion.ScrollTick, minimum float64) []motion.ScrollTick {
	out := scrolls[:0]
	for _, scroll := range scrolls {
		if scroll.T >= minimum {
			out = append(out, scroll)
		}
	}
	return out
}
