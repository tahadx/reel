package recorder

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/process"
)

// wfAudioResult is one --audio source for wf-recorder plus the requested
// sources that could not be recorded.
type wfAudioResult struct {
	device  *string
	missing []string
}

func wfResolveDesktop(device, defaultSink string) (string, bool) {
	if device == "default_output" {
		if defaultSink == "" {
			return "", false
		}
		return defaultSink + ".monitor", true
	}
	if device == "" || strings.HasPrefix(device, "app:") || strings.Contains(device, "|") {
		return "", false
	}
	if strings.HasSuffix(device, ".monitor") {
		return device, true
	}
	return device + ".monitor", true
}

func wfResolveMicrophone(device, defaultSource string) (string, bool) {
	if device == "default_input" {
		if defaultSource == "" || defaultSource == "@DEFAULT_SOURCE@" {
			return "", false
		}
		return defaultSource, true
	}
	if device == "" {
		return "", false
	}
	return device, true
}

func wfDefaultSink() string {
	out, err := platform.RunStdoutWithin(time.Second, "pactl", "get-default-sink")
	if err != nil {
		return ""
	}
	return out
}

func wfDefaultSource() string {
	out, err := platform.RunStdoutWithin(time.Second, "pactl", "get-default-source")
	if err != nil {
		return ""
	}
	return out
}

func wfLoadModule(args ...string) (string, bool) {
	out, err := platform.RunStdoutWithin(3*time.Second, "pactl", args...)
	if err != nil {
		return "", false
	}
	id := strings.TrimSpace(out)
	if id == "" {
		return "", false
	}
	for _, ch := range id {
		if ch < '0' || ch > '9' {
			return "", false
		}
	}
	return id, true
}

func wfSaveModules(paths platform.Paths, ids []string) {
	if len(ids) == 0 {
		return
	}
	_ = platform.WriteAtomic(paths.PAModules, strings.Join(ids, "\n"))
}

// wfCleanupAudio unloads the temporary null sink and its loopbacks in reverse.
func wfCleanupAudio(paths platform.Paths) {
	text, err := os.ReadFile(paths.PAModules)
	if err != nil {
		return
	}
	lines := strings.Split(string(text), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		id := strings.TrimSpace(lines[index])
		if id == "" {
			continue
		}
		_, _ = platform.RunStdoutWithin(2*time.Second, "pactl", "unload-module", id)
	}
	platform.RemoveQuiet(paths.PAModules)
}

// CleanupAudio unloads any temporary audio mix left by the CPU fallback.
func (s *Service) CleanupAudio() {
	wfCleanupAudio(s.paths)
}

// wfAudio resolves the take's audio into the single source wf-recorder takes.
func wfAudio(paths platform.Paths, desktop, microphone *string) wfAudioResult {
	if desktop == nil && microphone == nil {
		return wfAudioResult{}
	}
	wfCleanupAudio(paths)
	sink := wfDefaultSink()
	source := wfDefaultSource()
	desktopSource, hasDesktop := "", false
	if desktop != nil {
		desktopSource, hasDesktop = wfResolveDesktop(*desktop, sink)
	}
	microphoneSource, hasMicrophone := "", false
	if microphone != nil {
		microphoneSource, hasMicrophone = wfResolveMicrophone(*microphone, source)
	}

	var missing []string
	if desktop != nil && !hasDesktop {
		missing = append(missing, "desktop")
	}
	if microphone != nil && !hasMicrophone {
		missing = append(missing, "microphone")
	}

	switch {
	case hasDesktop && hasMicrophone:
		sinkID, ok := wfLoadModule(
			"load-module", "module-null-sink",
			"sink_name=reel_screenrec",
			"sink_properties=device.description=reel_screenrec",
		)
		if !ok {
			missing = append(missing, "microphone")
			return wfAudioResult{device: &desktopSource, missing: missing}
		}
		ids := []string{sinkID}
		desktopOK, microphoneOK := false, false
		if id, ok := wfLoadModule(
			"load-module", "module-loopback",
			"source="+desktopSource,
			"sink=reel_screenrec",
			"latency_msec=20",
		); ok {
			ids = append(ids, id)
			desktopOK = true
		}
		if id, ok := wfLoadModule(
			"load-module", "module-loopback",
			"source="+microphoneSource,
			"sink=reel_screenrec",
			"latency_msec=20",
		); ok {
			ids = append(ids, id)
			microphoneOK = true
		}
		if desktopOK || microphoneOK {
			wfSaveModules(paths, ids)
			if !desktopOK {
				missing = append(missing, "desktop")
			}
			if !microphoneOK {
				missing = append(missing, "microphone")
			}
			mix := "reel_screenrec.monitor"
			return wfAudioResult{device: &mix, missing: missing}
		}
		wfCleanupAudio(paths)
		missing = append(missing, "desktop", "microphone")
		return wfAudioResult{missing: missing}
	case hasDesktop:
		return wfAudioResult{device: &desktopSource, missing: missing}
	case hasMicrophone:
		return wfAudioResult{device: &microphoneSource, missing: missing}
	default:
		return wfAudioResult{missing: missing}
	}
}

// wfAudioDevices lists the sources wf-recorder can record, in the same
// id|label shape as gpu-screen-recorder.
func wfAudioDevices() []AudioDevice {
	devices := []AudioDevice{
		{ID: "default_output", Label: "Default output", Kind: "output"},
		{ID: "default_input", Label: "Default input", Kind: "input"},
	}
	out, err := platform.RunStdoutWithin(2*time.Second, "pactl", "list", "short", "sources")
	if err != nil {
		return devices
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimSpace(fields[1])
		if name == "" || name == "reel_screenrec.monitor" {
			continue
		}
		kind := "input"
		if strings.HasSuffix(name, ".monitor") {
			kind = "output"
		}
		devices = append(devices, AudioDevice{ID: name, Label: name, Kind: kind})
	}
	return devices
}

// AvailableAudioRaw is the GPU recorder's device list, when it answers.
func AvailableAudioRaw() (string, error) {
	return platform.RunStdoutWithin(3*time.Second, "gpu-screen-recorder", "--list-audio-devices")
}

// audioDevicesRaw prefers the GPU recorder's ids, then the CPU fallback's
// PulseAudio sources.
func audioDevicesRaw() (string, bool) {
	if raw, err := AvailableAudioRaw(); err == nil {
		return raw, true
	}
	if !platform.ToolAvailable("wf-recorder") {
		return "", false
	}
	devices := wfAudioDevices()
	if len(devices) == 0 {
		return "", false
	}
	lines := make([]string, 0, len(devices))
	for _, device := range devices {
		lines = append(lines, device.ID+"|"+device.Label)
	}
	return strings.Join(lines, "\n"), true
}

// ListAudioDevices is every audio id the active recorder can offer.
func ListAudioDevices() []AudioDevice {
	raw, ok := audioDevicesRaw()
	if !ok {
		return nil
	}
	return parseAudioDevices(raw)
}

func parseAudioDevices(raw string) []AudioDevice {
	var devices []AudioDevice
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		id, label := line, line
		if left, right, found := strings.Cut(line, "|"); found {
			id, label = strings.TrimSpace(left), strings.TrimSpace(right)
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
		devices = append(devices, AudioDevice{ID: id, Label: label, Kind: kind})
	}
	return devices
}

func wfDeviceExists(devices, id string) bool {
	if id == "" {
		return false
	}
	for _, line := range strings.Split(devices, "\n") {
		line = strings.TrimSpace(line)
		if line == id {
			return true
		}
		if rest, found := strings.CutPrefix(line, id); found && strings.HasPrefix(rest, "|") {
			return true
		}
	}
	return false
}

func (s *Service) validateAudio(settings *config.Settings) error {
	if !settings.DesktopAudio && !settings.MicrophoneAudio {
		return nil
	}
	devices, ok := audioDevicesRaw()
	if !ok {
		return nil
	}
	if settings.DesktopAudio {
		id := settings.EffectiveDesktopDevice()
		if !wfDeviceExists(devices, id) {
			if settings.DesktopDevice == "" {
				return errors.New("No system audio output is available. Choose another audio source or turn desktop audio off.")
			}
			return fmt.Errorf("The selected desktop audio device is not available: %s. Choose another device or turn desktop audio off.", id)
		}
	}
	if settings.MicrophoneAudio {
		id := settings.EffectiveMicrophoneDevice()
		if !wfDeviceExists(devices, id) {
			if settings.MicrophoneDevice == "" {
				return errors.New("No microphone is available. Choose another audio source or turn the microphone off.")
			}
			return fmt.Errorf("The selected microphone device is not available: %s. Choose another device or turn the microphone off.", id)
		}
	}
	return nil
}

// audioWarmup keeps a desktop-audio monitor stream open while the target is
// being chosen, so a suspended sink cannot stall the encoder's first frame.
type audioWarmup struct {
	waiter  *process.Waiter
	started time.Time
}

func startAudioWarmup(settings *config.Settings) *audioWarmup {
	if !settings.DesktopAudio {
		return nil
	}
	target, ok := desktopMonitor(settings)
	if !ok {
		return nil
	}
	var cmd *exec.Cmd
	if platform.ToolAvailable("parec") {
		cmd = exec.Command("parec",
			"--device="+target,
			"--raw",
			"--format=s16le",
			"--rate=48000",
			"--channels=2",
		)
	} else if platform.ToolAvailable("pw-cat") {
		cmd = exec.Command("pw-cat", "--record", "--target", target, "/dev/null")
	} else {
		return nil
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	waiter, err := process.Start(cmd)
	if err != nil {
		return nil
	}
	platform.Debugf("start: warming desktop audio on " + target)
	return &audioWarmup{waiter: waiter, started: time.Now()}
}

// ready waits long enough for a suspended sink to resume.
func (w *audioWarmup) ready() {
	if w == nil {
		return
	}
	const minimum = 350 * time.Millisecond
	if elapsed := time.Since(w.started); elapsed < minimum {
		time.Sleep(minimum - elapsed)
	}
}

func (w *audioWarmup) stop() {
	if w == nil || w.waiter == nil {
		return
	}
	waiter := w.waiter
	w.waiter = nil
	platform.Signal(waiter.PID(), platform.SIGKILL)
	_ = waiter.Wait()
}

// desktopMonitor is the PipeWire source matching the chosen desktop device.
func desktopMonitor(settings *config.Settings) (string, bool) {
	device := settings.EffectiveDesktopDevice()
	if device == "default_output" {
		sink, err := platform.RunStdoutWithin(time.Second, "pactl", "get-default-sink")
		if err != nil || sink == "" {
			return "", false
		}
		return sink + ".monitor", true
	}
	if strings.HasPrefix(device, "app:") || strings.Contains(device, "|") {
		return "", false
	}
	if strings.HasSuffix(device, ".monitor") {
		return device, true
	}
	return device + ".monitor", true
}
