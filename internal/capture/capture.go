package capture

import (
	"encoding/json"
	"fmt"

	"math"
	"strconv"
	"strings"

	"github.com/tahadx/reel/internal/platform"
)

// CaptureMode is the shape of a take. The save pass only sees capture-local
// pixels, but keeping the mode with the bounds lets a window or area take
// reject clicks that fall outside its rectangle.
type CaptureMode int

const (
	CaptureMonitor CaptureMode = iota
	CaptureWindow
	CaptureArea
)

// CaptureModeFromKind maps a project's capture kind to its mode.
func CaptureModeFromKind(kind string) CaptureMode {
	if kind == "window" {
		return CaptureWindow
	}
	if kind == "region" || kind == "area" {
		return CaptureArea
	}
	return CaptureMonitor
}

// CaptureBounds is the rectangle a click has to land in, in the same
// coordinate space as the encoded frame.
type CaptureBounds struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

func NewCaptureBounds(x, y, width, height float64) CaptureBounds {
	return CaptureBounds{X: x, Y: y, Width: width, Height: height}
}

// FrameBounds is the encoded frame's own rectangle.
func FrameBounds(width, height float64) CaptureBounds {
	return NewCaptureBounds(0, 0, width, height)
}

// Valid reports whether the rectangle is Finite and positive.
func (b CaptureBounds) Valid() bool {
	return platform.Finite(b.X) && platform.Finite(b.Y) && platform.Finite(b.Width) && platform.Finite(b.Height) &&
		b.Width > 0 && b.Height > 0
}

// Contains reports strict containment: the right and bottom edges belong to
// the next pixel, so a click exactly at width/height is outside the capture.
func (b CaptureBounds) Contains(x, y float64) bool {
	return b.Valid() && platform.Finite(x) && platform.Finite(y) &&
		x >= b.X && x < b.X+b.Width &&
		y >= b.Y && y < b.Y+b.Height
}

// ClampCenter clamps a viewport centre so the crop stays inside the capture
// at zoom. The limits are x+width/(2*zoom) and x+width-width/(2*zoom).
func (b CaptureBounds) ClampCenter(x, y, zoom float64) (float64, float64) {
	if !b.Valid() {
		return x, y
	}
	z := finiteZoom(zoom)
	fallbackX := b.X + b.Width/2
	fallbackY := b.Y + b.Height/2
	cx, cy := x, y
	if !platform.Finite(cx) {
		cx = fallbackX
	}
	if !platform.Finite(cy) {
		cy = fallbackY
	}

	halfW := b.Width / (2 * z)
	halfH := b.Height / (2 * z)
	minX, maxX := b.X+halfW, b.X+b.Width-halfW
	minY, maxY := b.Y+halfH, b.Y+b.Height-halfH
	if minX <= maxX {
		cx = min(max(cx, minX), maxX)
	} else {
		cx = fallbackX
	}
	if minY <= maxY {
		cy = min(max(cy, minY), maxY)
	} else {
		cy = fallbackY
	}
	return cx, cy
}

// Crop is the crop rectangle for a centre and zoom, clamped to the capture.
func (b CaptureBounds) Crop(centerX, centerY, zoom float64) (x, y, width, height float64) {
	z := finiteZoom(zoom)
	cx, cy := b.ClampCenter(centerX, centerY, z)
	width = b.Width / z
	height = b.Height / z
	x = min(max(cx-width/2, b.X), b.X+b.Width-width)
	y = min(max(cy-height/2, b.Y), b.Y+b.Height-height)
	return x, y, width, height
}

func finiteZoom(zoom float64) float64 {
	if platform.Finite(zoom) {
		return min(max(zoom, 1), 4)
	}
	return 1
}

// Monitor is one Hyprland output.
type Monitor struct {
	Name      string  `json:"name"`
	X         int64   `json:"x"`
	Y         int64   `json:"y"`
	Width     int64   `json:"width"`
	Height    int64   `json:"height"`
	Scale     float64 `json:"scale"`
	Transform int64   `json:"transform"`
	Focused   bool    `json:"focused"`
}

// UnmarshalJSON applies Hyprland's implicit scale of 1.
func (m *Monitor) UnmarshalJSON(data []byte) error {
	type plain Monitor
	*m = Monitor{Scale: 1}
	return json.Unmarshal(data, (*plain)(m))
}

// Client is one Hyprland window.
type Client struct {
	At     []int64 `json:"at"`
	Size   []int64 `json:"size"`
	Mapped bool    `json:"mapped"`
	Hidden bool    `json:"hidden"`
	Class  string  `json:"class"`
	Title  string  `json:"title"`
}

// UnmarshalJSON applies Hyprland's implicit "mapped" of true.
func (c *Client) UnmarshalJSON(data []byte) error {
	type plain Client
	*c = Client{Mapped: true}
	return json.Unmarshal(data, (*plain)(c))
}

// Choice is the target Reel will capture, plus the words the recording state
// uses to describe it honestly.
type Choice struct {
	// Target is monitor:NAME, region:WxH+X+Y, or portal.
	Target string
	// Label is a human summary such as "Firefox · Inbox".
	Label string
	// Warning is a limitation the user must see before recording.
	Warning string
	// Kind is monitor, window, region, or portal.
	Kind    string
	Monitor string
}

// MonitorPixels is the output's size after rotation.
func MonitorPixels(monitor Monitor) (int64, int64) {
	if monitor.Transform%2 != 0 {
		return monitor.Height, monitor.Width
	}
	return monitor.Width, monitor.Height
}

// MonitorSize is the logical size after scale.
func MonitorSize(monitor Monitor) (int64, int64) {
	scale := monitor.Scale
	if scale <= 0 {
		scale = 1
	}
	width, height := MonitorPixels(monitor)
	return int64(math.Floor(float64(width) / scale)), int64(math.Floor(float64(height) / scale))
}

// ParseSize parses WxH without an offset.
func ParseSize(raw string) (width, height uint64, ok bool) {
	left, right, found := strings.Cut(raw, "x")
	if !found {
		return 0, 0, false
	}
	width, err := strconv.ParseUint(left, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	height, err = strconv.ParseUint(right, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return width, height, true
}

// ParseGeometry parses WxH+X+Y, where either offset may be negative.
func ParseGeometry(raw string) (width, height uint64, x, y int64, ok bool) {
	left, rest, found := strings.Cut(raw, "x")
	if !found {
		return 0, 0, 0, 0, false
	}
	width, err := strconv.ParseUint(left, 10, 64)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	plus := strings.IndexByte(rest, '+')
	if plus < 0 {
		return 0, 0, 0, 0, false
	}
	height, err = strconv.ParseUint(rest[:plus], 10, 64)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	tail := rest[plus+1:]
	second := strings.IndexByte(tail, '+')
	if second < 0 {
		return 0, 0, 0, 0, false
	}
	x, err = strconv.ParseInt(tail[:second], 10, 64)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	y, err = strconv.ParseInt(tail[second+1:], 10, 64)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	return width, height, x, y, true
}

// TargetGeometry is (x, y, width, height) in compositor coordinates.
func TargetGeometry(target string) (x, y, width, height int64, ok bool) {
	if body, found := strings.CutPrefix(target, "region:"); found {
		w, h, ox, oy, ok := ParseGeometry(body)
		if !ok {
			return 0, 0, 0, 0, false
		}
		return ox, oy, int64(w), int64(h), true
	}
	if name, found := strings.CutPrefix(target, "monitor:"); found {
		for _, monitor := range Monitors() {
			if monitor.Name != name {
				continue
			}
			w, h := MonitorSize(monitor)
			return monitor.X, monitor.Y, w, h, true
		}
	}
	return 0, 0, 0, 0, false
}

// NormalizeTarget accepts the shapes the Omarchy picker prints and the forms
// the CLI accepts, and returns a canonical target.
func NormalizeTarget(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if name, found := strings.CutPrefix(raw, "monitor:"); found {
		if name == "" {
			return "", false
		}
		return "monitor:" + name, true
	}
	if raw == "portal" {
		return "portal", true
	}
	if body, found := strings.CutPrefix(raw, "region:"); found {
		return normalizeRegion(body)
	}
	// "x,y WxH" — the Omarchy picker's shape.
	if pos, size, found := strings.Cut(raw, " "); found {
		xText, yText, ok := strings.Cut(pos, ",")
		if !ok {
			return "", false
		}
		width, height, ok := ParseSize(strings.TrimSpace(size))
		if !ok {
			return "", false
		}
		x, errX := strconv.ParseInt(strings.TrimSpace(xText), 10, 64)
		y, errY := strconv.ParseInt(strings.TrimSpace(yText), 10, 64)
		if errX != nil || errY != nil || width < 16 || height < 16 {
			return "", false
		}
		return fmt.Sprintf("region:%dx%d+%d+%d", width, height, x, y), true
	}
	return normalizeRegion(raw)
}

func normalizeRegion(raw string) (string, bool) {
	width, height, x, y, ok := ParseGeometry(raw)
	if !ok || width < 16 || height < 16 {
		return "", false
	}
	return fmt.Sprintf("region:%dx%d+%d+%d", width, height, x, y), true
}

// ConnectorEntryMatches reports whether a /sys/class/drm entry is the named
// connector. cardN-CONNECTOR entries are the connectors; cardN and the render
// nodes are not.
func ConnectorEntryMatches(entry, name string) bool {
	rest, found := strings.CutPrefix(entry, "card")
	if !found {
		return false
	}
	_, connector, found := strings.Cut(rest, "-")
	return found && connector == name
}

// RecordedPoint maps a pointer position into the frame the attached manual
// zoom camera actually recorded. The rigid camera pins the point under the
// pointer to the middle of the crop, then shifts the scene box back inside the
// output when the magnified frame would expose an edge.
func RecordedPoint(x, y, zoom, width, height float64, attached bool) (float64, float64) {
	if !attached || !platform.Finite(x) || !platform.Finite(y) || !platform.Finite(zoom) || !platform.Finite(width) || !platform.Finite(height) ||
		zoom <= 1.001 || width <= 0 || height <= 0 {
		return x, y
	}
	z := math.Max(zoom, 1)
	axis := func(p, dim float64) float64 {
		offset := min(max(dim/2-z*p, dim*(1-z)), 0)
		return min(max(offset+z*p, 0), dim)
	}
	return axis(x, width), axis(y, height)
}
