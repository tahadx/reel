package project

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/motion"
	"github.com/tahadx/reel/internal/platform"
)

type (
	CaptureBounds = capture.CaptureBounds
	CaptureMode   = capture.CaptureMode
	Click         = motion.Click
	ScrollTick    = motion.ScrollTick
)

const CaptureMonitor = capture.CaptureMonitor

var FrameBounds = capture.FrameBounds

// ProjectVersion is the json contract version.
const ProjectVersion = 1

// Canvas paddings and shadows a project may carry.
var (
	CanvasPaddings = []string{"none", "small", "medium", "large"}
	CanvasShadows  = []string{"none", "small", "medium", "large"}
	ExportPresets  = []string{"custom", "vertical", "square", "portrait", "wide", "mp4", "mkv", "web", "gif"}
)

const (
	MaxCanvasRadius = 96
	MaxExportEdge   = 16384
)

// Camera timing.
const (
	ClusterGapSecs  = 2.5
	ClusterRadiusPx = 350.0
	EaseMinSecs     = 0.5
	// A block eases in over the manual-zoom spring instead of snapping. The
	// ramp starts before the click and lands on it, so the click still anchors
	// the block.
	ZoomInSecs          = 0.6
	SpringMoveSecs      = 1.2
	HoldAfterLastSecs   = 0.9
	restBetweenBlocks   = 0.2
	PanSecs             = 0.45
	PanDeadband         = 0.12
	SpringEaseHalfLife  = 0.11
	springEaseMaxFactor = 12.0
)

// Depths are the zoom depths the contract allows.
var Depths = []float64{1.5, 2.0, 2.5}

// Project is the json v1 contract.
type Project struct {
	Version   uint32         `json:"version"`
	Take      string         `json:"take"`
	CreatedAt string         `json:"createdAt"`
	TrimStart float64        `json:"trimStart"`
	Source    Source         `json:"source"`
	Capture   Capture        `json:"capture"`
	Telemetry string         `json:"telemetry"`
	Camera    Camera         `json:"camera"`
	Cursor    Cursor         `json:"cursor"`
	Ripples   Ripples        `json:"ripples"`
	Canvas    Canvas         `json:"canvas"`
	Webcam    Webcam         `json:"webcam"`
	Exports   []Export       `json:"exports"`
	Extra     map[string]any `json:"-"`
}

// DefaultProject is a project with the v1 defaults filled in.
func DefaultProject() Project {
	return Project{
		Version: ProjectVersion,
		Source:  DefaultSource(),
		Capture: DefaultCapture(),
		Camera:  DefaultCamera(),
		Cursor:  DefaultCursor(),
		Ripples: DefaultRipples(),
		Canvas:  DefaultCanvas(),
		Webcam:  DefaultWebcam(),
		Exports: []Export{},
	}
}

// UnmarshalJSON fills defaults before decoding, then keeps unknown fields.
func (p *Project) UnmarshalJSON(data []byte) error {
	*p = DefaultProject()
	type plain Project
	if err := json.Unmarshal(data, (*plain)(p)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(p))
	if err != nil {
		return err
	}
	p.Extra = extra
	return nil
}

// MarshalJSON merges the project's unknown fields back in.
func (p Project) MarshalJSON() ([]byte, error) {
	type plain Project
	return platform.MarshalExtra(plain(p), p.Extra)
}

// Source is the encoded input.
type Source struct {
	Width      uint32         `json:"width"`
	Height     uint32         `json:"height"`
	FPS        float64        `json:"fps"`
	Duration   float64        `json:"duration"`
	FrameCount uint64         `json:"frameCount"`
	Extra      map[string]any `json:"-"`
}

func DefaultSource() Source {
	return Source{FPS: 60}
}

func (s *Source) UnmarshalJSON(data []byte) error {
	*s = DefaultSource()
	type plain Source
	if err := json.Unmarshal(data, (*plain)(s)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(s))
	if err != nil {
		return err
	}
	s.Extra = extra
	return nil
}

func (s Source) MarshalJSON() ([]byte, error) {
	type plain Source
	return platform.MarshalExtra(plain(s), s.Extra)
}

// Capture describes what was recorded.
type Capture struct {
	Kind    string         `json:"kind"`
	Target  string         `json:"target"`
	Monitor string         `json:"monitor"`
	Extra   map[string]any `json:"-"`
}

// DefaultCapture is an empty capture block.
func DefaultCapture() Capture {
	return Capture{}
}

func (c *Capture) UnmarshalJSON(data []byte) error {
	*c = DefaultCapture()
	type plain Capture
	if err := json.Unmarshal(data, (*plain)(c)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(c))
	if err != nil {
		return err
	}
	c.Extra = extra
	return nil
}

func (c Capture) MarshalJSON() ([]byte, error) {
	type plain Capture
	return platform.MarshalExtra(plain(c), c.Extra)
}

// Camera is the save-pass camera.
type Camera struct {
	// Style is off or auto; older projects may say subtle, cinematic, or
	// close, which all read as auto.
	Style string  `json:"style"`
	Depth float64 `json:"depth"`
	// Easing is spring for new auto zoom, smoothstep for older projects.
	Easing    string         `json:"easing"`
	Keyframes []Keyframe     `json:"keyframes"`
	Extra     map[string]any `json:"-"`
}

// DefaultCamera is a camera that does nothing.
func DefaultCamera() Camera {
	return Camera{Style: "off", Depth: 2, Easing: "smoothstep", Keyframes: []Keyframe{}}
}

func (c *Camera) UnmarshalJSON(data []byte) error {
	*c = DefaultCamera()
	type plain Camera
	if err := json.Unmarshal(data, (*plain)(c)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(c))
	if err != nil {
		return err
	}
	c.Extra = extra
	return nil
}

func (c Camera) MarshalJSON() ([]byte, error) {
	type plain Camera
	return platform.MarshalExtra(plain(c), c.Extra)
}

// Keyframe is one camera position in saved-take time.
type Keyframe struct {
	T     float64        `json:"t"`
	Zoom  float64        `json:"zoom"`
	X     float64        `json:"x"`
	Y     float64        `json:"y"`
	Extra map[string]any `json:"-"`
}

// DefaultKeyframe is a full-frame keyframe at the origin.
func DefaultKeyframe() Keyframe {
	return Keyframe{Zoom: 1}
}

func NewKeyframe(t, zoom, x, y float64) Keyframe {
	return Keyframe{T: t, Zoom: zoom, X: x, Y: y}
}

func (k *Keyframe) UnmarshalJSON(data []byte) error {
	*k = DefaultKeyframe()
	type plain Keyframe
	if err := json.Unmarshal(data, (*plain)(k)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(k))
	if err != nil {
		return err
	}
	k.Extra = extra
	return nil
}

func (k Keyframe) MarshalJSON() ([]byte, error) {
	type plain Keyframe
	return platform.MarshalExtra(plain(k), k.Extra)
}

// ClampCenter keeps the viewport inside a width by height source.
func (k *Keyframe) ClampCenter(width, height float64) {
	if !platform.Finite(width) || !platform.Finite(height) || width <= 0 || height <= 0 {
		return
	}
	if !platform.Finite(k.Zoom) || k.Zoom < 1 {
		k.Zoom = 1
	}
	if !platform.Finite(k.X) {
		k.X = width / 2
	}
	if !platform.Finite(k.Y) {
		k.Y = height / 2
	}
	bounds := FrameBounds(width, height)
	k.X, k.Y = bounds.ClampCenter(k.X, k.Y, k.Zoom)
}

// Cursor is the pointer overlay.
type Cursor struct {
	Enabled  bool           `json:"enabled"`
	Size     string         `json:"size"`
	HideIdle bool           `json:"hideIdle"`
	Smooth   bool           `json:"smooth"`
	Extra    map[string]any `json:"-"`
}

func DefaultCursor() Cursor {
	return Cursor{Size: "medium", HideIdle: true, Smooth: true}
}

func (c *Cursor) UnmarshalJSON(data []byte) error {
	*c = DefaultCursor()
	type plain Cursor
	if err := json.Unmarshal(data, (*plain)(c)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(c))
	if err != nil {
		return err
	}
	c.Extra = extra
	return nil
}

func (c Cursor) MarshalJSON() ([]byte, error) {
	type plain Cursor
	return platform.MarshalExtra(plain(c), c.Extra)
}

// Ripples is the click effect burned into the take.
type Ripples struct {
	Enabled bool           `json:"enabled"`
	Style   string         `json:"style"`
	Color   string         `json:"color"`
	Clicks  []RippleClick  `json:"clicks"`
	Extra   map[string]any `json:"-"`
}

// DefaultRipples is the disabled click effect.
func DefaultRipples() Ripples {
	return Ripples{Style: "ripple", Clicks: []RippleClick{}}
}

func (r *Ripples) UnmarshalJSON(data []byte) error {
	*r = DefaultRipples()
	type plain Ripples
	if err := json.Unmarshal(data, (*plain)(r)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(r))
	if err != nil {
		return err
	}
	r.Extra = extra
	return nil
}

func (r Ripples) MarshalJSON() ([]byte, error) {
	type plain Ripples
	return platform.MarshalExtra(plain(r), r.Extra)
}

// NeedsRender reports whether the render pass has to run for the effects
// alone.
func (r Ripples) NeedsRender() bool {
	return r.Enabled && r.Style != "off" && len(r.Clicks) > 0
}

// Normalize drops malformed clicks, orders them, and keeps every position
// inside the source frame.
func (r *Ripples) Normalize(width, height float64) {
	r.Style = ValidEffectStyle(r.Style)
	if color, ok := platform.ValidColor(r.Color); ok {
		r.Color = color
	} else {
		r.Color = ""
	}
	bounds := FrameBounds(width, height)
	clicks := make([]RippleClick, 0, len(r.Clicks))
	for _, click := range r.Clicks {
		if !platform.Finite(click.T) || !platform.Finite(click.X) || !platform.Finite(click.Y) {
			continue
		}
		if !bounds.Contains(click.X, click.Y) {
			continue
		}
		click.T = math.Max(click.T, 0)
		clicks = append(clicks, click)
	}
	sort.SliceStable(clicks, func(i, j int) bool { return clicks[i].T < clicks[j].T })
	r.Clicks = clicks
}

// RippleClick is one click position in saved-take time.
type RippleClick struct {
	T     float64        `json:"t"`
	X     float64        `json:"x"`
	Y     float64        `json:"y"`
	Extra map[string]any `json:"-"`
}

func NewRippleClick(t, x, y float64) RippleClick {
	return RippleClick{T: t, X: x, Y: y}
}

func (c *RippleClick) UnmarshalJSON(data []byte) error {
	*c = RippleClick{}
	type plain RippleClick
	if err := json.Unmarshal(data, (*plain)(c)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(c))
	if err != nil {
		return err
	}
	c.Extra = extra
	return nil
}

func (c RippleClick) MarshalJSON() ([]byte, error) {
	type plain RippleClick
	return platform.MarshalExtra(plain(c), c.Extra)
}

// Canvas is the export canvas.
type Canvas struct {
	Enabled    bool           `json:"enabled"`
	Background string         `json:"background"`
	Padding    string         `json:"padding"`
	Radius     uint32         `json:"radius"`
	Shadow     string         `json:"shadow"`
	Image      string         `json:"image"`
	Extra      map[string]any `json:"-"`
}

// DefaultCanvas is the disabled export canvas.
func DefaultCanvas() Canvas {
	return Canvas{Background: "theme", Padding: "medium", Radius: 24, Shadow: "medium"}
}

func (c *Canvas) UnmarshalJSON(data []byte) error {
	*c = DefaultCanvas()
	type plain Canvas
	if err := json.Unmarshal(data, (*plain)(c)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(c))
	if err != nil {
		return err
	}
	c.Extra = extra
	return nil
}

func (c Canvas) MarshalJSON() ([]byte, error) {
	type plain Canvas
	return platform.MarshalExtra(plain(c), c.Extra)
}

// Normalize keeps the canvas inside the values the renderer understands.
func (c *Canvas) Normalize() {
	background := strings.ToLower(strings.TrimSpace(c.Background))
	if background == "theme" {
		c.Background = "theme"
	} else if color, ok := platform.ValidColor(background); ok {
		c.Background = color
	} else {
		c.Background = "theme"
	}
	c.Padding = normalizePadding(c.Padding)
	if c.Radius > MaxCanvasRadius {
		c.Radius = MaxCanvasRadius
	}
	shadow := strings.ToLower(strings.TrimSpace(c.Shadow))
	if contains(CanvasShadows, shadow) {
		c.Shadow = shadow
	} else {
		c.Shadow = "medium"
	}
	c.Image = cleanPathText(c.Image)
}

func normalizePadding(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if contains(CanvasPaddings, value) {
		return value
	}
	percent, _ := strings.CutSuffix(value, "%")
	number, err := platform.ParseFloat(percent)
	if err != nil || !platform.Finite(number) {
		return "medium"
	}
	return platform.FormatFloat(platform.Clamp(number, 0, 20))
}

func cleanPathText(value string) string {
	value = strings.TrimSpace(value)
	if strings.ContainsAny(value, "\x00\n\r") {
		return ""
	}
	return value
}

// Webcam is the webcam corner.
type Webcam struct {
	Enabled bool           `json:"enabled"`
	File    string         `json:"file"`
	Size    string         `json:"size"`
	Corner  string         `json:"corner"`
	Shape   string         `json:"shape"`
	Mirror  bool           `json:"mirror"`
	Extra   map[string]any `json:"-"`
}

// DefaultWebcam is the disabled webcam corner.
func DefaultWebcam() Webcam {
	return Webcam{Size: "medium", Corner: "bottom_right", Shape: "circle"}
}

func (w *Webcam) UnmarshalJSON(data []byte) error {
	*w = DefaultWebcam()
	type plain Webcam
	if err := json.Unmarshal(data, (*plain)(w)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(w))
	if err != nil {
		return err
	}
	w.Extra = extra
	return nil
}

func (w Webcam) MarshalJSON() ([]byte, error) {
	type plain Webcam
	return platform.MarshalExtra(plain(w), w.Extra)
}

// Export is a finished share variant.
type Export struct {
	Preset    string         `json:"preset"`
	Aspect    string         `json:"aspect"`
	Width     uint32         `json:"width"`
	Height    uint32         `json:"height"`
	Path      string         `json:"path"`
	CreatedAt string         `json:"createdAt"`
	Extra     map[string]any `json:"-"`
}

func DefaultExport() Export {
	return Export{Preset: "custom", Aspect: "16:9", Width: 1920, Height: 1080}
}

func (e *Export) UnmarshalJSON(data []byte) error {
	*e = DefaultExport()
	type plain Export
	if err := json.Unmarshal(data, (*plain)(e)); err != nil {
		return err
	}
	extra, err := platform.ExtraFields(data, (*plain)(e))
	if err != nil {
		return err
	}
	e.Extra = extra
	return nil
}

func (e Export) MarshalJSON() ([]byte, error) {
	type plain Export
	return platform.MarshalExtra(plain(e), e.Extra)
}

// Normalize keeps the fields the panel and the trash/rename paths use.
func (e *Export) Normalize() {
	preset := strings.ToLower(strings.TrimSpace(e.Preset))
	if contains(ExportPresets, preset) {
		e.Preset = preset
	} else {
		e.Preset = "custom"
	}
	e.Aspect = strings.TrimSpace(e.Aspect)
	if e.Aspect == "" {
		e.Aspect = "16:9"
	}
	e.Width = evenEdge(e.Width)
	e.Height = evenEdge(e.Height)
	e.Path = cleanPathText(e.Path)
	e.CreatedAt = strings.TrimSpace(e.CreatedAt)
}

func evenEdge(value uint32) uint32 {
	value = clampUint(value, 2, MaxExportEdge)
	return value + value%2
}
func (p *Project) Normalize() {
	if !platform.Finite(p.TrimStart) || p.TrimStart < 0 {
		p.TrimStart = 0
	}
	p.Camera.Normalize(float64(p.Source.Width), float64(p.Source.Height))
	p.Ripples.Normalize(float64(p.Source.Width), float64(p.Source.Height))
	p.Canvas.Normalize()
	for index := range p.Exports {
		p.Exports[index].Normalize()
	}
}

// ForTake is a project with the v1 defaults filled in for a new take.
func ForTake(take string, width, height uint32, fps, duration float64) Project {
	project := DefaultProject()
	project.Take = take
	project.CreatedAt = ISO8601Now()
	project.Source = Source{
		Width:      width,
		Height:     height,
		FPS:        fps,
		Duration:   duration,
		FrameCount: uint64(math.Max(math.Round(duration*fps), 0)),
	}
	return project
}

// ISO8601Now is the UTC timestamp the project contract uses.
func ISO8601Now() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func clampUint(value, low, high uint32) uint32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
