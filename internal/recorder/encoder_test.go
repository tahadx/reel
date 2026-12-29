package recorder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

func containsArgPair(args []string, first, second string) bool {
	for index := 0; index+1 < len(args); index++ {
		if args[index] == first && args[index+1] == second {
			return true
		}
	}
	return false
}

func containsArg(args []string, wanted string) bool {
	for _, arg := range args {
		if arg == wanted {
			return true
		}
	}
	return false
}

func TestQualityLevelPresetsAndOverrides(t *testing.T) {
	levels := map[string]string{
		"very_high": "very_high",
		"8000":      "high",
		"nonsense":  "very_high",
		"  LOW  ":   "low",
		"32000":     "ultra",
	}
	for input, want := range levels {
		if got := qualityLevel(input); got != want {
			t.Errorf("qualityLevel(%q) = %q, want %q", input, got, want)
		}
	}

	if got := qualityPreset("very_low"); got != "medium" {
		t.Errorf("qualityPreset(very_low) = %q, want medium", got)
	}
	if got := qualityPreset("high"); got != "high" {
		t.Errorf("qualityPreset(high) = %q, want high", got)
	}
	cases := []struct {
		quality string
		codec   string
		want    int64
		ok      bool
	}{
		{"low", "h264", 40, true},
		{"low", "av1", 160, true},
		{"medium", "h264", 0, false},
		{"very_low", "hevc", 45, true},
	}
	for _, test := range cases {
		got, ok := qualityQPOverride(test.quality, test.codec)
		if got != test.want || ok != test.ok {
			t.Errorf("qualityQPOverride(%q, %q) = (%d, %t), want (%d, %t)",
				test.quality, test.codec, got, ok, test.want, test.ok)
		}
	}
}

func TestSanitizePrefixIsOneSafeComponent(t *testing.T) {
	cases := map[string]string{
		"":           "reel-",
		"Demo":       "Demo-",
		"Bad/name":   "Bad-name-",
		"Already-":   "Already-",
		"...":        "reel-",
		"a:b*c?\"<>": "a-b-c-",
		"trail_":     "trail_",
	}
	for input, want := range cases {
		if got := recSanitizePrefix(input); got != want {
			t.Errorf("recSanitizePrefix(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestGpuCaptureArgs(t *testing.T) {
	base := &config.Settings{
		FPS:        60,
		Quality:    "high",
		Codec:      "auto",
		Resolution: "0x0",
		Cursor:     true,
	}

	monitor, err := gpuCaptureArgs(base, "monitor:DP-1", "/tmp/take.capture.mp4", "/tmp/reel.sock", true, false)
	if err != nil {
		t.Fatalf("monitor args: %v", err)
	}
	if monitor[0] != "-w" || monitor[1] != "DP-1" {
		t.Errorf("monitor target = %v %v", monitor[0], monitor[1])
	}
	if !containsArgPair(monitor, "-f", "60") {
		t.Error("missing frame rate")
	}
	if !containsArgPair(monitor, "-cursor", "yes") {
		t.Error("missing cursor on")
	}
	if !containsArgPair(monitor, "-write-first-frame-ts", "yes") {
		t.Error("missing first-frame marker")
	}
	if !containsArg(monitor, "/tmp/reel.sock") {
		t.Error("missing ipc socket")
	}
	if containsArg(monitor, "-a") {
		t.Error("unexpected audio")
	}

	region, err := gpuCaptureArgs(base, "region:1280x720+10+20", "/tmp/take.capture.mp4", "/tmp/reel.sock", false, false)
	if err != nil {
		t.Fatalf("region args: %v", err)
	}
	if region[1] != "1280x720+10+20" {
		t.Errorf("region target = %q", region[1])
	}
	if containsArgPair(region, "-write-first-frame-ts", "yes") {
		t.Error("region unexpectedly asked for a marker")
	}

	audio := &config.Settings{
		FPS: 30, Quality: "low", Codec: "av1", Cursor: false,
		DesktopAudio: true, MicrophoneAudio: true,
		DesktopDevice: "sink.monitor", MicrophoneDevice: "mic",
		Resolution: "1920x1080",
	}
	withAudio, err := gpuCaptureArgs(audio, "portal", "/tmp/take.capture.mp4", "/tmp/reel.sock", false, true)
	if err != nil {
		t.Fatalf("audio args: %v", err)
	}
	if withAudio[1] != "portal" {
		t.Errorf("portal target = %q", withAudio[1])
	}
	if !containsArgPair(withAudio, "-a", "sink.monitor|mic") {
		t.Errorf("audio devices missing: %v", withAudio)
	}
	if !containsArgPair(withAudio, "-ac", "aac") {
		t.Error("missing audio codec")
	}
	if !containsArgPair(withAudio, "-ffmpeg-video-opts", "qp=160") {
		t.Error("missing AV1 QP override")
	}
	if !containsArgPair(withAudio, "-s", "1920x1080") {
		t.Error("missing resolution cap")
	}
	if !containsArgPair(withAudio, "-encoder", "cpu") {
		t.Error("missing CPU encoder flag")
	}
	if !containsArgPair(withAudio, "-cursor", "no") {
		t.Error("missing cursor off")
	}

	if _, err := gpuCaptureArgs(base, "window:1", "/tmp/x", "/tmp/s", false, false); err == nil {
		t.Error("unsupported target did not fail")
	}
}

func TestWfCaptureArgs(t *testing.T) {
	monitor, err := wfCaptureArgs(wfCapture{
		target: "monitor:DP-1", fps: 60, codec: "h264", quality: "high",
		file: "/tmp/take.capture.mp4",
	})
	if err != nil {
		t.Fatalf("monitor args: %v", err)
	}
	if monitor[0] != "-o" || monitor[1] != "DP-1" {
		t.Errorf("monitor target = %v %v", monitor[0], monitor[1])
	}
	if !containsArgPair(monitor, "-r", "60") {
		t.Error("missing frame rate")
	}
	if !containsArg(monitor, "libx264") || !containsArg(monitor, "preset=veryfast") {
		t.Errorf("missing h264 preset: %v", monitor)
	}
	if !containsArg(monitor, "crf=22") {
		t.Errorf("missing CRF: %v", monitor)
	}
	if containsArg(monitor, "libx265") {
		t.Error("monitor unexpectedly used HEVC")
	}

	audio := "alsa_output.sink.monitor"
	region, err := wfCaptureArgs(wfCapture{
		target: "region:1280x720+-100+-40", fps: 30, codec: "av1", quality: "very_high",
		file: "/tmp/take.capture.mkv", audio: &audio,
	})
	if err != nil {
		t.Fatalf("region args: %v", err)
	}
	if region[0] != "-g" || region[1] != "-100,-40 1280x720" {
		t.Errorf("region geometry = %v %v", region[0], region[1])
	}
	if !containsArg(region, "libsvtav1") {
		t.Error("missing AV1 codec")
	}
	if containsArg(region, "preset=veryfast") {
		t.Error("AV1 must not get the x264 preset")
	}
	if !containsArg(region, "--audio="+audio) {
		t.Errorf("missing audio: %v", region)
	}
	if !containsArg(region, "crf=19") {
		t.Errorf("missing default CRF: %v", region)
	}

	if _, err := wfCaptureArgs(wfCapture{target: "portal"}); err == nil ||
		!strings.Contains(err.Error(), "monitor or an area") {
		t.Errorf("portal error = %v", err)
	}
}

func TestRecorderCanPause(t *testing.T) {
	off, on := false, true
	cases := []struct {
		name      string
		takeState state.TakeState
		want      bool
	}{
		{"cpu fallback", state.TakeState{Backend: "wf-recorder"}, false},
		{"explicit false", state.TakeState{CanPause: &off}, false},
		{"gpu", state.TakeState{Backend: "gpu-screen-recorder"}, true},
		{"old state", state.TakeState{}, true},
		{"explicit true", state.TakeState{CanPause: &on}, true},
	}
	for _, test := range cases {
		if got := test.takeState.SupportsPause(); got != test.want {
			t.Errorf("%s: SupportsPause = %t, want %t", test.name, got, test.want)
		}
	}
}

func TestManualZoomPushNeedsOptInAndNoFollowConsumer(t *testing.T) {
	cases := []struct {
		follow       bool
		autoZoom     bool
		clickEffects string
		settings     config.Settings
		want         bool
	}{
		{true, false, "off", config.Settings{FollowPointer: true}, false},
		{true, false, "off", config.Settings{FollowPointer: false}, true},
		{true, true, "off", config.Settings{FollowPointer: false}, false},
		{true, false, "ripple", config.Settings{FollowPointer: false}, false},
		{false, false, "off", config.Settings{FollowPointer: false}, false},
	}
	for _, test := range cases {
		if got := pushCameraForTake(test.follow, test.autoZoom, test.clickEffects, test.settings); got != test.want {
			t.Errorf("pushCameraForTake(%t, %t, %q) = %t, want %t",
				test.follow, test.autoZoom, test.clickEffects, got, test.want)
		}
	}
}

func TestResolveSettingsFlagsBeatStaleConfig(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"microphoneAudio":"on","noiseCancellation":"off","fps":"30","quality":"low"}`
	if err := os.WriteFile(paths.Config, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	on := "on"
	settings := resolveSettings(paths, StartArgs{
		MicrophoneAudio:   &on,
		NoiseCancellation: &on,
	})
	if !settings.MicrophoneAudio || !settings.NoiseCancellation {
		t.Errorf("explicit noise flags lost: mic=%t noise=%t", settings.MicrophoneAudio, settings.NoiseCancellation)
	}
	if settings.FPS != 30 || settings.Quality != "low" {
		t.Errorf("stored settings lost: fps=%d quality=%q", settings.FPS, settings.Quality)
	}

	stored := resolveSettings(paths, StartArgs{MicrophoneAudio: &on})
	if stored.NoiseCancellation {
		t.Error("stale noise cancellation should stay off")
	}
}

func TestAutoZoomAndClickEffectArgumentsBeatStaleConfig(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := config.SaveSettings(paths, config.Settings{Cursor: true, AutoZoom: true, ClickEffects: "halo"}); err != nil {
		t.Fatal(err)
	}
	off, on, blank := "off", "on", "  "

	settings := resolveSettings(paths, StartArgs{AutoZoom: &off})
	if settings.AutoZoom {
		t.Error("auto zoom off argument was ignored")
	}
	settings = resolveSettings(paths, StartArgs{AutoZoom: &on})
	if !settings.AutoZoom {
		t.Error("auto zoom on argument was ignored")
	}
	settings = resolveSettings(paths, StartArgs{AutoZoom: &blank})
	if !settings.AutoZoom {
		t.Error("blank argument should fall back to stored")
	}
	settings = resolveSettings(paths, StartArgs{})
	if !settings.AutoZoom {
		t.Error("missing argument should fall back to stored")
	}

	ripple, offText, pulse, blankText := "ripple", "off", "pulse", "  "
	settings = resolveSettings(paths, StartArgs{ClickEffects: &ripple})
	if settings.ClickEffects != "ripple" {
		t.Errorf("ripple choice = %q", settings.ClickEffects)
	}
	settings = resolveSettings(paths, StartArgs{ClickEffects: &offText})
	if settings.ClickEffects != "off" {
		t.Errorf("off choice = %q", settings.ClickEffects)
	}
	settings = resolveSettings(paths, StartArgs{ClickEffects: &pulse})
	if settings.ClickEffects != "off" {
		t.Errorf("unknown choice = %q", settings.ClickEffects)
	}
	settings = resolveSettings(paths, StartArgs{ClickEffects: &blankText})
	if settings.ClickEffects != "halo" {
		t.Errorf("blank choice = %q", settings.ClickEffects)
	}
	settings = resolveSettings(paths, StartArgs{Cursor: &off, ClickEffects: &ripple})
	if settings.ClickEffects != "off" {
		t.Errorf("click effect with the pointer off = %q, want off", settings.ClickEffects)
	}
}

func TestManualZoomRequiresThePointer(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	on, off := "on", "off"

	if err := config.SaveSettings(paths, config.Settings{Cursor: true, ManualZoom: true}); err != nil {
		t.Fatal(err)
	}
	settings := resolveSettings(paths, StartArgs{})
	if !settings.ManualZoom {
		t.Error("manual zoom should stay on with the pointer on")
	}

	settings = resolveSettings(paths, StartArgs{Cursor: &off, ManualZoom: &on})
	if settings.ManualZoom {
		t.Error("manual zoom should be off when the pointer is off")
	}

	settings = resolveSettings(paths, StartArgs{Cursor: &on, ManualZoom: &off})
	if settings.ManualZoom {
		t.Error("manual zoom off argument was ignored")
	}
}

func TestPolarisPresentFromSysfs(t *testing.T) {
	root := t.TempDir()
	device := filepath.Join(root, "0000:01:00.0")
	if err := os.MkdirAll(device, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(device, "vendor"), []byte("0x1002\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(device, "device"), []byte("0x67df\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !polarisPresent(root) {
		t.Error("Polaris device was not detected")
	}
	if err := os.WriteFile(filepath.Join(device, "device"), []byte("0x73df\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if polarisPresent(root) {
		t.Error("non-Polaris device was detected")
	}
	if polarisPresent(filepath.Join(root, "missing")) {
		t.Error("missing sysfs root was detected")
	}
}

func TestUniqueRecordingAvoidsEveryArtifactName(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	first := uniqueRecording(dir, "mp4", "Demo")
	if filepath.Dir(first) != dir || filepath.Ext(first) != ".mp4" {
		t.Fatalf("unexpected first name: %s", first)
	}
	if err := os.WriteFile(first, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	second := uniqueRecording(dir, "mp4", "Demo")
	if second == first {
		t.Fatal("an existing take name was reused")
	}
	if !strings.Contains(filepath.Base(second), "-2.") {
		t.Errorf("second name = %s, want a -2 suffix", second)
	}
}

func TestRecorderEnvEmptiesDisplayOnlyOnWayland(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	if env := recorderEnv(); env != nil {
		t.Fatalf("X11 session: got %q, want DISPLAY left alone", env)
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-1")
	if env := recorderEnv(); len(env) != 1 || env[0] != "DISPLAY=" {
		t.Fatalf("Wayland session: got %q, want an empty DISPLAY", env)
	}
}
