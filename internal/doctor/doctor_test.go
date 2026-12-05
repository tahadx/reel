package doctor

import (
	"reflect"
	"testing"

	"github.com/tahadx/reel/internal/recorder"
)

func TestDoctorToolList(t *testing.T) {
	want := []string{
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
	if !reflect.DeepEqual(doctorTools, want) {
		t.Fatalf("doctorTools = %#v, want %#v", doctorTools, want)
	}
}

func TestCaptureBackendLine(t *testing.T) {
	cases := []struct {
		gpu, wf bool
		want    string
	}{
		{true, true, "  capture gpu-screen-recorder (wf-recorder CPU fallback ready)"},
		{true, false, "  capture gpu-screen-recorder only"},
		{false, true, "  capture wf-recorder CPU fallback (gpu-screen-recorder is missing)"},
		{false, false, "  capture unavailable (install gpu-screen-recorder or wf-recorder)"},
	}
	for _, test := range cases {
		if got := captureBackendLine(test.gpu, test.wf); got != test.want {
			t.Errorf("captureBackendLine(%v, %v) = %q, want %q", test.gpu, test.wf, got, test.want)
		}
	}
}

func TestParseAudioDeviceList(t *testing.T) {
	raw := "default_output|Default Output\n" +
		"alsa_output.pci.monitor|Built-in audio monitor\n" +
		"alsa_input.pci|Built-in microphone\n" +
		"default_input|Default Microphone\n" +
		"bluez_input.headset|Headset\n" +
		"plain-device\n" +
		"\n" +
		"|missing id"
	devices := parseAudioDeviceList(raw)
	want := []recorder.AudioDevice{
		{ID: "default_output", Label: "Default Output", Kind: "output"},
		{ID: "alsa_output.pci.monitor", Label: "Built-in audio monitor", Kind: "output"},
		{ID: "alsa_input.pci", Label: "Built-in microphone", Kind: "input"},
		{ID: "default_input", Label: "Default Microphone", Kind: "input"},
		{ID: "bluez_input.headset", Label: "Headset", Kind: "input"},
		{ID: "plain-device", Label: "plain-device", Kind: "unknown"},
	}
	if !reflect.DeepEqual(devices, want) {
		t.Fatalf("parseAudioDeviceList = %#v, want %#v", devices, want)
	}
}
