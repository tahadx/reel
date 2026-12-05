package doctor

import (
	"strings"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/recorder"
)

// Service owns the diagnostics and output folder for one runtime layout.
type Service struct {
	paths platform.Paths
}

func New(paths platform.Paths) *Service {
	return &Service{paths: paths}
}

func (s *Service) outputDir() string {
	return config.LoadSettings(s.paths).RecordingsDir()
}

// doctorTools is the tool list `reel doctor` reports, in order.
var doctorTools = []string{
	"gpu-screen-recorder",
	"wf-recorder",
	"ffmpeg",
	"ffprobe",
	"hyprctl",
	"mpv",
	"slurp",
	"grim",
	"hyprpicker",
	"jq",
	"v4l2-ctl",
	"omarchy-capture-region",
	"omarchy-osd",
	"omarchy-notification-send",
}

func (s *Service) Output() platform.Result {
	return platform.Result{Text: s.outputDir()}
}

// Doctor reports the runtime paths, the tools Reel needs, and the capture
// backend it will use.
func (s *Service) Doctor() platform.Result {
	lines := []string{
		"reel state: " + s.paths.State,
		"reel output: " + s.outputDir(),
	}
	for _, tool := range doctorTools {
		if platform.ToolAvailable(tool) {
			lines = append(lines, "  ok      "+tool)
		} else {
			lines = append(lines, "  missing "+tool)
		}
	}

	gpu := platform.ToolAvailable("gpu-screen-recorder")
	wf := platform.ToolAvailable("wf-recorder")
	lines = append(lines, captureBackendLine(gpu, wf))

	if gpu {
		if version, err := platform.RunStdout("gpu-screen-recorder", "--version"); err == nil {
			if first, _, found := strings.Cut(version, "\n"); found || first != "" {
				lines = append(lines, "  version "+first)
			}
		}
		if monitors, err := platform.RunStdout("gpu-screen-recorder", "--list-monitors"); err == nil {
			for _, line := range strings.Split(monitors, "\n") {
				if strings.TrimSpace(line) != "" {
					lines = append(lines, "  monitor "+line)
				}
			}
		}
		if audio, err := platform.RunStdout("gpu-screen-recorder", "--list-audio-devices"); err == nil {
			shown := 0
			for _, line := range strings.Split(audio, "\n") {
				if shown >= 4 {
					break
				}
				if strings.HasPrefix(line, "default_") {
					lines = append(lines, "  audio   "+line)
					shown++
				}
			}
		}
	}
	return platform.Result{Text: strings.Join(lines, "\n")}
}

// captureBackendLine names the recorder Reel will use and the fallback state.
func captureBackendLine(gpu, wf bool) string {
	switch {
	case gpu && wf:
		return "  capture gpu-screen-recorder (wf-recorder CPU fallback ready)"
	case gpu:
		return "  capture gpu-screen-recorder only"
	case wf:
		return "  capture wf-recorder CPU fallback (gpu-screen-recorder is missing)"
	default:
		return "  capture unavailable (install gpu-screen-recorder or wf-recorder)"
	}
}

// AudioDevices lists the capture devices the active recorder can offer.
func (s *Service) AudioDevices(asJSON bool) platform.Result {
	devices := recorder.ListAudioDevices()
	// The GPU recorder's list is preferred because its ids are what a GPU take
	// records; the raw fallback covers a recorder that exposes the list before
	// it has parsed the rows.
	if len(devices) == 0 {
		if raw, err := recorder.AvailableAudioRaw(); err == nil {
			devices = parseAudioDeviceList(raw)
		}
	}
	if devices == nil {
		devices = []recorder.AudioDevice{}
	}

	if asJSON {
		return platform.Result{JSON: map[string]any{"devices": devices}}
	}
	if len(devices) == 0 {
		return platform.Result{Text: "No audio devices found."}
	}
	lines := make([]string, 0, len(devices))
	for _, device := range devices {
		lines = append(lines, device.Kind+"\t"+device.ID+"\t"+device.Label)
	}
	return platform.Result{Text: strings.Join(lines, "\n")}
}

// parseAudioDeviceList reads the recorder's `id|label` rows. The kind mirrors
// the ids the panel already parses.
func parseAudioDeviceList(raw string) []recorder.AudioDevice {
	devices := make([]recorder.AudioDevice, 0)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		id, label := line, line
		if left, right, found := strings.Cut(line, "|"); found {
			id = strings.TrimSpace(left)
			label = strings.TrimSpace(right)
		}
		if id == "" {
			continue
		}
		kind := "unknown"
		if id == "default_output" || strings.HasSuffix(id, ".monitor") || strings.Contains(id, "output") {
			kind = "output"
		} else if id == "default_input" ||
			strings.Contains(id, "input") ||
			strings.Contains(id, "source") ||
			strings.HasPrefix(id, "alsa_input") ||
			strings.HasPrefix(id, "bluez_input") {
			kind = "input"
		}
		devices = append(devices, recorder.AudioDevice{ID: id, Label: label, Kind: kind})
	}
	return devices
}
