package media

import (
	"math"
	"path/filepath"
	"strings"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
)

// Canvas is the project canvas preset math operates on.
type Canvas = project.Canvas

// Preset is one of the filesystem share presets.
type Preset int

const (
	PresetVertical Preset = iota + 1
	PresetSquare
	PresetPortrait
	// PresetWide is the legacy 1080p MP4 preset, kept so old .wide.mp4
	// exports stay leaves.
	PresetWide
	PresetMp4
	PresetMkv
	// PresetWeb is the legacy share preset kept for older .web.mp4 files.
	PresetWeb
	PresetGif
)

// Presets are the user-facing presets. Wide and Web remain recognized for old
// files but are not offered for new exports.
var Presets = []Preset{
	PresetVertical,
	PresetSquare,
	PresetPortrait,
	PresetMp4,
	PresetMkv,
	PresetGif,
}

// ParsePreset reads a preset name.
func ParsePreset(value string) (Preset, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "vertical":
		return PresetVertical, true
	case "square":
		return PresetSquare, true
	case "portrait":
		return PresetPortrait, true
	case "mp4":
		return PresetMp4, true
	case "mkv":
		return PresetMkv, true
	case "gif":
		return PresetGif, true
	default:
		return 0, false
	}
}

// Key is the preset's file-name suffix.
func (p Preset) Key() string {
	switch p {
	case PresetVertical:
		return "vertical"
	case PresetSquare:
		return "square"
	case PresetPortrait:
		return "portrait"
	case PresetWide:
		return "wide"
	case PresetMp4:
		return "mp4"
	case PresetMkv:
		return "mkv"
	case PresetWeb:
		return "web"
	case PresetGif:
		return "gif"
	default:
		return ""
	}
}

// Aspect is the preset's aspect label.
func (p Preset) Aspect() string {
	switch p {
	case PresetVertical:
		return "9:16"
	case PresetSquare:
		return "1:1"
	case PresetPortrait:
		return "4:5"
	case PresetWide, PresetWeb:
		return "16:9"
	default:
		// Container changes and GIFs keep the take's aspect.
		return "source"
	}
}

// Dimensions is the output size a canvas preset asks for.
func (p Preset) Dimensions() (uint32, uint32) {
	switch p {
	case PresetVertical:
		return 1080, 1920
	case PresetSquare:
		return 1080, 1080
	case PresetPortrait:
		return 1080, 1350
	case PresetWide, PresetWeb:
		return 1920, 1080
	case PresetGif:
		return 720, 720
	default:
		return 0, 0
	}
}

// UsesCanvas reports whether the preset draws a themed canvas.
func (p Preset) UsesCanvas() bool {
	return p == PresetVertical || p == PresetSquare || p == PresetPortrait
}

// IsContainer reports whether the preset only changes the container.
func (p Preset) IsContainer() bool {
	return p == PresetMp4 || p == PresetMkv
}

// CRF is the x264 quality. Web is the lighter copy for embedding.
func (p Preset) CRF() string {
	if p == PresetWeb {
		return "23"
	}
	return "20"
}

// Extension is the output extension.
func (p Preset) Extension() string {
	if p == PresetGif {
		return "gif"
	}
	if p == PresetMkv {
		return "mkv"
	}
	return "mp4"
}

// VariantOf is the preset a finished export was written with, when the file
// name says so.
func VariantOf(take string) (Preset, bool) {
	ext := strings.ToLower(filepath.Ext(take))
	if ext == ".gif" {
		return PresetGif, true
	}
	if ext != ".mp4" && ext != ".mkv" {
		return 0, false
	}
	stem := strings.ToLower(strings.TrimSuffix(filepath.Base(take), ext))
	previous := strings.ToLower(filepath.Ext(stem))
	if ext == ".mkv" && (previous == ".mp4" || previous == ".gif") {
		return PresetMkv, true
	}
	if ext == ".mp4" && (previous == ".mkv" || previous == ".gif") {
		return PresetMp4, true
	}
	for _, preset := range []Preset{PresetVertical, PresetSquare, PresetPortrait, PresetWide, PresetWeb} {
		if strings.HasSuffix(stem, "."+preset.Key()) {
			return preset, true
		}
	}
	return 0, false
}

// ContainerOf is the container a file actually carries.
func ContainerOf(take string) (string, bool) {
	switch strings.ToLower(filepath.Ext(take)) {
	case ".mp4":
		return "mp4", true
	case ".mkv":
		return "mkv", true
	case ".gif":
		return "gif", true
	default:
		return "", false
	}
}

// CanvasPlan is where the take sits inside the canvas.
type CanvasPlan struct {
	CanvasWidth  uint32
	CanvasHeight uint32
	FitWidth     uint32
	FitHeight    uint32
	X            uint32
	Y            uint32
	Radius       uint32
}

// Plan fits the source inside the canvas with the preset's aspect, then
// centres it. Every dimension handed to ffmpeg is even so the yuv420p output
// is legal.
func Plan(sourceWidth, sourceHeight uint32, preset Preset, canvas Canvas) CanvasPlan {
	canvasWidth, canvasHeight := preset.Dimensions()
	padding := paddingPx(canvas, canvasWidth, canvasHeight)
	availableWidth := platform.SaturatingSub(canvasWidth, padding*2)
	if availableWidth < 2 {
		availableWidth = 2
	}
	availableHeight := platform.SaturatingSub(canvasHeight, padding*2)
	if availableHeight < 2 {
		availableHeight = 2
	}
	scale := math.Min(
		float64(availableWidth)/float64(maxUint32(sourceWidth, 1)),
		float64(availableHeight)/float64(maxUint32(sourceHeight, 1)),
	)
	fitWidth := minUint32(even(uint32(math.Max(math.Round(float64(sourceWidth)*scale), 2))), availableWidth)
	fitHeight := minUint32(even(uint32(math.Max(math.Round(float64(sourceHeight)*scale), 2))), availableHeight)
	return CanvasPlan{
		CanvasWidth:  canvasWidth,
		CanvasHeight: canvasHeight,
		FitWidth:     fitWidth,
		FitHeight:    fitHeight,
		X:            (canvasWidth - fitWidth) / 2,
		Y:            (canvasHeight - fitHeight) / 2,
		Radius:       minUint32(minUint32(canvas.Radius, minUint32(canvasWidth, canvasHeight)/2), minUint32(fitWidth, fitHeight)/2),
	}
}

// PlainSize is the size of a plain scale: cap at the preset, never upscale.
func PlainSize(sourceWidth, sourceHeight uint32, preset Preset) (uint32, uint32) {
	if preset.IsContainer() {
		return even(maxUint32(sourceWidth, 2)), even(maxUint32(sourceHeight, 2))
	}
	targetWidth, targetHeight := preset.Dimensions()
	var scale float64
	if preset == PresetGif {
		scale = math.Min(720/float64(maxUint32(sourceWidth, sourceHeight)), 1)
	} else {
		scale = math.Min(
			float64(targetWidth)/float64(maxUint32(sourceWidth, 1)),
			float64(targetHeight)/float64(maxUint32(sourceHeight, 1)),
		)
		scale = math.Min(scale, 1)
	}
	return even(uint32(math.Max(math.Round(float64(sourceWidth)*scale), 2))),
		even(uint32(math.Max(math.Round(float64(sourceHeight)*scale), 2)))
}

func paddingPx(canvas Canvas, width, height uint32) uint32 {
	short := float64(minUint32(width, height))
	var ratio float64
	switch strings.ToLower(strings.TrimSpace(canvas.Padding)) {
	case "none":
		ratio = 0
	case "small":
		ratio = 0.03
	case "large":
		ratio = 0.10
	case "medium":
		ratio = 0.06
	default:
		percent := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(canvas.Padding)), "%")
		value, err := platform.ParseFloat(percent)
		if err != nil || !platform.Finite(value) {
			ratio = 0.06
		} else {
			ratio = platform.Clamp(value, 0, 20) / 100
		}
	}
	return uint32(math.Round(short * ratio))
}

func even(value uint32) uint32 {
	if value < 2 {
		value = 2
	}
	return value + value%2
}

func maxUint32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func minUint32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}
