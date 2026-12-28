package recorder

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
)

// overrideString returns the flag value when the caller set it.
func overrideString(option *string, fallback string) string {
	if option == nil {
		return fallback
	}
	if value := strings.TrimSpace(*option); value != "" {
		return value
	}
	return fallback
}

// overrideSwitch returns the flag's on/off value when the caller set it.
func overrideSwitch(option *string, fallback bool) bool {
	if option == nil || strings.TrimSpace(*option) == "" {
		return fallback
	}
	return platform.IsOn(*option)
}

// qualityLevel keeps the words the panel uses and accepts the old numeric
// presets.
func qualityLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "very_low", "1000":
		return "very_low"
	case "low", "2000":
		return "low"
	case "medium", "4000":
		return "medium"
	case "high", "8000":
		return "high"
	case "ultra", "32000":
		return "ultra"
	default:
		return "very_high"
	}
}

// qualityPreset maps the two quieter levels onto the medium preset, which is
// paired with an explicit QP override below.
func qualityPreset(quality string) string {
	switch quality {
	case "very_low", "low", "medium":
		return "medium"
	case "high":
		return "high"
	case "ultra":
		return "ultra"
	default:
		return "very_high"
	}
}

func qualityQPOverride(quality, codec string) (int64, bool) {
	var qp int64
	if quality == "very_low" {
		qp = 45
	} else if quality == "low" {
		qp = 40
	} else {
		return 0, false
	}
	if codec == "av1" {
		qp *= 4
	}
	return qp, true
}

// polarisIDs are amdgpu's CHIP_POLARIS10/11/12 and CHIP_VEGAM device ids.
var polarisIDs = map[string]bool{
	"0x67c0": true, "0x67c1": true, "0x67c2": true, "0x67c4": true, "0x67c7": true,
	"0x67c8": true, "0x67c9": true, "0x67ca": true, "0x67cc": true, "0x67cf": true,
	"0x67d0": true, "0x67d4": true, "0x67df": true, "0x6fdf": true, "0x67e0": true,
	"0x67e1": true, "0x67e3": true, "0x67e7": true, "0x67e8": true, "0x67e9": true,
	"0x67eb": true, "0x67ef": true, "0x67ff": true, "0x6980": true, "0x6981": true,
	"0x6985": true, "0x6986": true, "0x6987": true, "0x698f": true, "0x6995": true,
	"0x6997": true, "0x699f": true, "0x694c": true, "0x694e": true, "0x694f": true,
}

func polarisPresent(root string) bool {
	devices, err := os.ReadDir(root)
	if err != nil {
		return false
	}
	for _, device := range devices {
		path := filepath.Join(root, device.Name())
		vendor, err := os.ReadFile(filepath.Join(path, "vendor"))
		if err != nil || strings.TrimSpace(string(vendor)) != "0x1002" {
			continue
		}
		id, err := os.ReadFile(filepath.Join(path, "device"))
		if err != nil {
			continue
		}
		if polarisIDs[strings.TrimSpace(string(id))] {
			return true
		}
	}
	return false
}

func needsCPUEncoder() bool {
	root := os.Getenv("REEL_PCI_DEVICES_PATH")
	if root == "" {
		root = "/sys/bus/pci/devices"
	}
	return polarisPresent(root)
}

// pushCameraForTake reports whether manual zoom should use the stable push
// camera. Auto zoom and click effects need the live frame's click positions,
// which are exact only under the attached follow camera.
func pushCameraForTake(follow, autoZoom bool, clickEffects string, settings config.Settings) bool {
	return follow && !autoZoom && clickEffects == "off" && !settings.FollowPointer
}

func boolPtr(value bool) *bool {
	return &value
}

// resolveSettings loads reel.json once and resolves every take option from it.
// A flag beats the stored setting; the result is frozen for the take so the
// recording cannot silently change mid-flow.
func resolveSettings(paths platform.Paths, options StartArgs) *config.Settings {
	settings := config.LoadSettings(paths)
	settings.DesktopAudio = overrideSwitch(options.DesktopAudio, settings.DesktopAudio)
	settings.MicrophoneAudio = overrideSwitch(options.MicrophoneAudio, settings.MicrophoneAudio)
	settings.NoiseCancellation = overrideSwitch(options.NoiseCancellation, settings.NoiseCancellation)
	settings.DesktopDevice = overrideString(options.DesktopDevice, settings.DesktopDevice)
	settings.MicrophoneDevice = overrideString(options.MicrophoneDevice, settings.MicrophoneDevice)
	settings.Cursor = overrideSwitch(options.Cursor, settings.Cursor)
	settings.Webcam = platform.PickChoice(
		overrideString(options.Webcam, settings.Webcam),
		"off",
		[]string{"off", "small", "medium", "large"},
	)
	settings.WebcamDevice = overrideString(options.WebcamDevice, settings.WebcamDevice)
	settings.Countdown = platform.AtLeastInt(overrideString(options.Countdown, strconv.FormatInt(settings.Countdown, 10)), 0)
	if settings.Countdown > 60 {
		settings.Countdown = 60
	}
	settings.FPS = platform.AtLeastInt(platform.PickChoice(
		overrideString(options.FPS, strconv.FormatInt(settings.FPS, 10)),
		"60",
		[]string{"30", "60", "120"},
	), 30)
	settings.Quality = qualityLevel(overrideString(options.Quality, settings.Quality))
	settings.Codec = platform.PickChoice(
		overrideString(options.Codec, settings.Codec),
		"auto",
		[]string{"auto", "h264", "hevc", "av1"},
	)
	settings.Resolution = platform.PickChoice(
		overrideString(options.Resolution, settings.Resolution),
		"0x0",
		[]string{"0x0", "3840x2160", "2560x1440", "1920x1080", "1280x720"},
	)
	settings.Container = platform.PickChoice(
		overrideString(options.Container, settings.Container),
		"mp4",
		[]string{"mp4", "mkv"},
	)
	settings.OutputDir = platform.ResolveOutputDir(overrideString(options.OutputDir, settings.OutputDir))
	settings.FilenamePrefix = overrideString(options.FilenamePrefix, settings.FilenamePrefix)
	settings.ManualZoom = overrideSwitch(options.ManualZoom, settings.ManualZoom)

	// Manual zoom magnifies the compositor live, and Hyprland paints a software
	// cursor into those frames. A pointer-off take has no live zoom, so the
	// setting is ignored rather than baking the pointer into a take that asked
	// for none.
	if !settings.Cursor {
		settings.ManualZoom = false
	}

	zoomMax := settings.ManualZoomMax()
	if options.ZoomMax != nil {
		zoomMax = *options.ZoomMax
	}
	settings.ZoomMax = min(max(zoomMax, 1.1), 4)

	if options.AutoZoom != nil && strings.TrimSpace(*options.AutoZoom) != "" {
		settings.AutoZoom = platform.IsOn(*options.AutoZoom)
	} else {
		settings.AutoZoom = settings.AutoZoomOn()
	}
	settings.AutoZoomDepth = settings.AutoZoomDepthValue()
	if options.ClickEffects != nil && strings.TrimSpace(*options.ClickEffects) != "" {
		settings.ClickEffects = strings.ToLower(strings.TrimSpace(*options.ClickEffects))
	}
	settings.ClickEffects = config.NormalizeClickEffect(settings.ClickEffects)
	if !settings.Cursor {
		settings.ClickEffects = "off"
	}
	return &settings
}

// encBackend is one capture engine.
type encBackend int

const (
	backendGPU encBackend = iota
	backendWF
)

func (b encBackend) id() string {
	if b == backendWF {
		return "wf-recorder"
	}
	return "gpu-screen-recorder"
}

func (b encBackend) canPause() bool {
	return b == backendGPU
}

func (b encBackend) executable() string {
	if b == backendWF {
		return "wf-recorder"
	}
	return "gpu-screen-recorder"
}

// recorderBackends lists the recorders in the order they are tried.
func recorderBackends() []encBackend {
	var backends []encBackend
	if platform.ToolAvailable("gpu-screen-recorder") {
		backends = append(backends, backendGPU)
	}
	if platform.ToolAvailable("wf-recorder") {
		backends = append(backends, backendWF)
	}
	return backends
}

func hasRecordingBackend(backends []encBackend, wanted encBackend) bool {
	for _, backend := range backends {
		if backend == wanted {
			return true
		}
	}
	return false
}

func (s *Service) requireTools() ([]encBackend, error) {
	backends := recorderBackends()
	if len(backends) == 0 {
		message := "No screen recorder is installed. Install gpu-screen-recorder with Omarchy's package installer, or wf-recorder for CPU capture."
		s.notify("critical", message)
		return nil, errors.New(message)
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if !platform.ToolAvailable(tool) {
			return nil, fmt.Errorf("%s is missing.", tool)
		}
	}
	return backends, nil
}

func prepareOutputDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create the recordings folder %s: %w", dir, err)
	}
	probe := filepath.Join(dir, fmt.Sprintf(".reel-write-%d", os.Getpid()))
	file, err := os.OpenFile(probe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("The recordings folder is not writable: %s (%v)", dir, err)
	}
	_ = file.Close()
	platform.RemoveQuiet(probe)
	return nil
}

// uniqueRecording picks a free take name. A raw capture and a hidden capture
// name reserve the same stem so a stale artifact cannot be overwritten.
func uniqueRecording(dir, container, prefix string) string {
	prefix = recSanitizePrefix(prefix)
	base := prefix + platform.FileStamp()
	candidate := filepath.Join(dir, base+"."+container)
	suffix := 2
	for {
		exists := func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		}
		if !exists(candidate) && !exists(platform.UntrimmedPath(candidate)) && !exists(platform.CapturePath(candidate)) {
			return candidate
		}
		candidate = filepath.Join(dir, fmt.Sprintf("%s-%d.%s", base, suffix, container))
		suffix++
	}
}

// recSanitizePrefix makes the user's prefix safe as one path component.
func recSanitizePrefix(raw string) string {
	var builder strings.Builder
	count := 0
	for _, ch := range strings.TrimSpace(raw) {
		if count >= 80 {
			break
		}
		if ch == '/' || ch == '\\' || ch == ':' || ch == '*' || ch == '?' ||
			ch == '"' || ch == '<' || ch == '>' || ch == '|' || ch == '\x00' {
			ch = '-'
		} else if unicode.IsControl(ch) {
			ch = '-'
		}
		builder.WriteRune(ch)
		count++
	}
	cleaned := strings.Trim(builder.String(), ".- ")
	if cleaned == "" {
		return "reel-"
	}
	if strings.HasSuffix(cleaned, "-") || strings.HasSuffix(cleaned, "_") || strings.HasSuffix(cleaned, " ") {
		return cleaned
	}
	return cleaned + "-"
}

// gpuCaptureArgs builds one gpu-screen-recorder argument list.
func gpuCaptureArgs(settings *config.Settings, target, captureFile, socket string, writeFirstFrame, cpuEncoder bool) ([]string, error) {
	cursor := "no"
	if settings.Cursor {
		cursor = "yes"
	}
	capture := []string{
		"-w", "",
		"-f", strconv.FormatInt(settings.FPS, 10),
		"-fm", "cfr",
		"-k", settings.Codec,
		"-q", qualityPreset(settings.Quality),
		"-bm", "qp",
		"-cursor", cursor,
		"-fallback-cpu-encoding", "yes",
	}
	if writeFirstFrame {
		capture = append(capture, "-write-first-frame-ts", "yes")
	}
	if cpuEncoder {
		capture = append(capture, "-encoder", "cpu")
	}
	capture = append(capture, "-ipc", socket, "-o", captureFile)

	switch {
	case strings.HasPrefix(target, "monitor:"):
		capture[1] = strings.TrimPrefix(target, "monitor:")
	case strings.HasPrefix(target, "region:"):
		// Geometry goes straight into -w: gpu-screen-recorder 6.1.4 segfaults
		// on the -w region + -region pair.
		capture[1] = strings.TrimPrefix(target, "region:")
	case target == "portal":
		capture[1] = "portal"
	default:
		return nil, fmt.Errorf("The picker returned an unsupported target: %s", target)
	}
	if settings.Resolution != "0x0" {
		capture = append(capture, "-s", settings.Resolution)
	}

	var devices string
	if settings.DesktopAudio {
		devices += settings.EffectiveDesktopDevice()
	}
	if qp, ok := qualityQPOverride(settings.Quality, settings.Codec); ok {
		capture = append(capture, "-ffmpeg-video-opts", fmt.Sprintf("qp=%d", qp))
	}
	if settings.MicrophoneAudio {
		if devices != "" {
			devices += "|"
		}
		devices += settings.EffectiveMicrophoneDevice()
	}
	if devices != "" {
		capture = append(capture, "-a", devices, "-ac", "aac")
	}
	return capture, nil
}

// wfCapture describes one wf-recorder take.
type wfCapture struct {
	target  string
	fps     int64
	codec   string
	quality string
	file    string
	audio   *string
}

func wfCaptureArgs(spec wfCapture) ([]string, error) {
	var args []string
	if name, ok := strings.CutPrefix(spec.target, "monitor:"); ok {
		args = append(args, "-o", name)
	} else if body, ok := strings.CutPrefix(spec.target, "region:"); ok {
		width, height, x, y, ok := capture.ParseGeometry(body)
		if !ok {
			return nil, errors.New("That capture area could not be read.")
		}
		args = append(args, "-g", fmt.Sprintf("%d,%d %dx%d", x, y, width, height))
	} else {
		return nil, errors.New("wf-recorder cannot capture this target. Choose a monitor or an area.")
	}

	// -D captures every frame: wf-recorder reads a stop signal only when a
	// frame arrives, so a still screen would otherwise keep recording.
	args = append(args, "-D", "-r", strconv.FormatInt(spec.fps, 10), "-R", "48000", "-C", "aac", "-y")

	codec := "libx264"
	if spec.codec == "hevc" {
		codec = "libx265"
	} else if spec.codec == "av1" {
		codec = "libsvtav1"
	}
	args = append(args, "-c", codec)
	if codec != "libsvtav1" {
		args = append(args, "-p", "preset=veryfast")
	}
	args = append(args, "-p", fmt.Sprintf("crf=%d", wfCRF(spec.quality)))

	if spec.audio != nil {
		args = append(args, "--audio="+*spec.audio)
	}
	args = append(args, "-f", spec.file)
	return args, nil
}

func wfCRF(quality string) int {
	switch quality {
	case "very_low":
		return 34
	case "low":
		return 30
	case "medium":
		return 26
	case "high":
		return 22
	case "ultra":
		return 16
	default:
		return 19
	}
}

// recorderEnv returns an environment for gpu-screen-recorder that works on
// NVIDIA Wayland. When DISPLAY points at Xwayland, gpu-screen-recorder tries
// X11 EGL first, which fails at DRI3 on NVIDIA-only systems, and the recorder
// never starts. Setting DISPLAY to the empty string makes it skip X11 and use
// the Wayland/KMS capture path. Removing DISPLAY entirely does not work:
// gpu-screen-recorder treats an absent DISPLAY the same as DISPLAY=:0.
func recorderEnv() []string {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil
	}
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "DISPLAY=") {
			env = append(env, "DISPLAY=")
			continue
		}
		env = append(env, e)
	}
	return env
}

// recorderProbe runs gpu-screen-recorder with one flag and returns its output,
// using the same DISPLAY-cleared environment as a real capture.
func recorderProbe(flag string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gpu-screen-recorder", flag)
	if env := recorderEnv(); env != nil {
		cmd.Env = env
	}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

// firstFrameMarkerSupported reports whether the installed recorder can say
// when the first frame lands.
func firstFrameMarkerSupported() bool {
	help, err := platform.RunStdoutWithinAny(2*time.Second, "gpu-screen-recorder", "--help")
	return err == nil && strings.Contains(help, "write-first-frame-ts")
}
