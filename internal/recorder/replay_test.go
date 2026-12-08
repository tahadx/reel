package recorder

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

func TestReplayCaptureArgsUsesCBRAndTheMonitor(t *testing.T) {
	t.Setenv("REEL_PCI_DEVICES_PATH", t.TempDir())
	settings := config.DefaultSettings()
	settings.FPS = 30
	settings.Quality = "very_high"
	settings.Codec = "h264"
	settings.Resolution = "1920x1080"
	settings.Container = "mkv"
	settings.Cursor = false
	settings.DesktopAudio = true
	settings.MicrophoneAudio = true

	args, err := replayCaptureArgs(&settings, "monitor:DP-1", "/videos/.reel-replay", "/run/reel/replay.sock", 30, "disk", 30)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{
		{"-w", "DP-1"},
		{"-c", "mkv"},
		{"-f", "30"},
		{"-k", "h264"},
		{"-q", "20000"},
		{"-bm", "cbr"},
		{"-cursor", "no"},
		{"-r", "30"},
		{"-replay-storage", "disk"},
		{"-restart-replay-on-save", "no"},
		{"-ipc", "/run/reel/replay.sock"},
		{"-o", "/videos/.reel-replay"},
		{"-s", "1920x1080"},
		{"-a", "default_output|default_input"},
	} {
		if !containsArgPair(args, pair[0], pair[1]) {
			t.Fatalf("replay args missing %s %s: %#v", pair[0], pair[1], args)
		}
	}
	if !containsArg(args, "aac") {
		t.Fatalf("replay args missing the audio codec: %#v", args)
	}
}

func TestReplayCaptureArgsRejectsNonMonitors(t *testing.T) {
	settings := config.DefaultSettings()
	for _, target := range []string{"portal", "region:640x480+0+0", "monitor:"} {
		if _, err := replayCaptureArgs(&settings, target, "/tmp", "/tmp/r.sock", 30, "ram", 30); err == nil {
			t.Fatalf("target %q was accepted", target)
		}
	}
}

func TestReplayBitrateFollowsQuality(t *testing.T) {
	cases := map[string]int64{
		"very_low":  4000,
		"low":       6000,
		"medium":    10000,
		"high":      14000,
		"very_high": 20000,
		"ultra":     30000,
		"stale":     20000,
	}
	for quality, want := range cases {
		if got := replayBitrate(quality); got != want {
			t.Errorf("replayBitrate(%q) = %d, want %d", quality, got, want)
		}
	}
}

func TestReplayFramesDefaultFollowsRecordingUnlessPinned(t *testing.T) {
	settings := config.DefaultSettings()
	if got, err := replayFrames(&settings, nil); err != nil || got != 60 {
		t.Fatalf("default buffer fps = %d, err = %v, want the recording rate 60", got, err)
	}
	settings.FPS = 120
	if got, err := replayFrames(&settings, nil); err != nil || got != 120 {
		t.Fatalf("default buffer fps = %d, err = %v, want 120", got, err)
	}
	settings.ReplayFPS = 30
	if got, err := replayFrames(&settings, nil); err != nil || got != 30 {
		t.Fatalf("pinned buffer fps = %d, err = %v, want 30", got, err)
	}
	override := int64(60)
	if got, err := replayFrames(&settings, &override); err != nil || got != 60 {
		t.Fatalf("overridden buffer fps = %d, err = %v, want 60", got, err)
	}
	bad := int64(24)
	if _, err := replayFrames(&settings, &bad); err == nil {
		t.Fatal("an unsupported buffer frame rate was accepted")
	}
}

func TestReplayViewReportsTheResolvedFrameRate(t *testing.T) {
	view := replayView(state.ReplayState{Armed: true, Seconds: 30, Storage: "ram", FPS: 60})
	if got, ok := view["fps"].(int64); !ok || got != 60 {
		t.Fatalf("replay view fps = %#v, want 60", view["fps"])
	}
}

func TestReplayOutputDirResolvesTheDefault(t *testing.T) {
	settings := config.DefaultSettings()
	if got := replayOutputDir(&settings); got == "" {
		t.Fatal("the default recordings folder resolved to empty")
	}
	settings.OutputDir = "/videos/takes"
	if got := replayOutputDir(&settings); got != "/videos/takes" {
		t.Fatalf("output dir = %q, want /videos/takes", got)
	}
}

func TestReplaySignatureChangesWithCaptureOptions(t *testing.T) {
	settings := config.DefaultSettings()
	base := replaySignature(&settings, 30)
	if replaySignature(&settings, 60) == base {
		t.Fatal("buffer fps change did not change the signature")
	}
	settings = config.DefaultSettings()
	settings.Cursor = false
	if replaySignature(&settings, 30) == base {
		t.Fatal("cursor change did not change the signature")
	}
}

func TestRequestReplaySaveReadsTheSavedPath(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "replay.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	requests := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		requests <- line
		_, _ = conn.Write([]byte(`{"id":1,"result":"ok","data":"/videos/Replay_2026-01-02.mp4"}` + "\n"))
	}()

	got, err := requestReplaySave(socket, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/videos/Replay_2026-01-02.mp4" {
		t.Fatalf("saved path = %q", got)
	}
	if line := <-requests; !strings.Contains(line, `"save-replay"`) {
		t.Fatalf("request = %q", line)
	}
}

func TestRequestReplaySaveSurfacesAnEncoderError(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "replay.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = bufio.NewReader(conn).ReadString('\n')
		_, _ = conn.Write([]byte(`{"id":1,"result":"error","data":"a replay is already being saved"}` + "\n"))
	}()

	if _, err := requestReplaySave(socket, 2*time.Second); err == nil ||
		!strings.Contains(err.Error(), "already being saved") {
		t.Fatalf("error = %v", err)
	}
}

func TestCleanReplayStagingRemovesCrashedLeftovers(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "Replay_2026-01-02_10-00-00.mp4")
	keep := filepath.Join(dir, "notes.txt")
	disk := filepath.Join(dir, "gsr-replay-2026-01-02_10-00-00.gsr")
	for _, path := range []string{stale, keep} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(disk, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(disk, "Replay_0.gsr"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	cleanReplayStaging(dir)

	if platform.IsRegularFile(stale) {
		t.Fatalf("stale replay %s survived the cleanup", stale)
	}
	if _, err := os.Stat(disk); !os.IsNotExist(err) {
		t.Fatalf("disk buffer %s survived the cleanup: %v", disk, err)
	}
	if !platform.IsRegularFile(keep) {
		t.Fatalf("unrelated file %s was removed", keep)
	}
}

func TestReplayStatusReleasesADeadBuffer(t *testing.T) {
	paths := platform.ForTest(t.TempDir())
	if err := state.SaveReplay(paths, state.ReplayState{
		Armed:   true,
		PID:     1 << 30,
		Seconds: 30,
	}); err != nil {
		t.Fatal(err)
	}
	NewReplay(paths, nil, nil).Status(true)

	replay, ok := state.LoadReplay(paths)
	if !ok {
		t.Fatal("replay state was removed instead of kept with an error")
	}
	if replay.Armed {
		t.Fatal("a dead replay buffer is still armed")
	}
	if !strings.Contains(replay.Error, "stopped unexpectedly") {
		t.Fatalf("error = %q", replay.Error)
	}
}
