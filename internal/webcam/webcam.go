package webcam

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/process"
)

// Service owns the webcam overlay and device list for one runtime layout.
type Service struct {
	paths platform.Paths
}

func New(paths platform.Paths) *Service {
	return &Service{paths: paths}
}

func (s *Service) logf(format string, args ...any) {
	platform.Log(s.paths, fmt.Sprintf(format, args...))
}

// A cold camera can take several seconds to deliver its first frame, and mpv
// maps the overlay window only once that frame is ready.
const overlayTimeout = 10 * time.Second

// webcamClient is the subset of a Hyprland client the overlay needs.
type webcamClient struct {
	PID     int64  `json:"pid"`
	Title   string `json:"title"`
	Address string `json:"address"`
}

// waitForOverlay returns how an overlay wait ended.
type overlayWait int

const (
	overlayFound overlayWait = iota
	overlayExited
	overlayTimedOut
)

// overlayAddress is the overlay window's address. Matching the player Reel
// spawned keeps a window left over from an earlier take from standing in for a
// camera that never opened.
func overlayAddress(clients []webcamClient, owner int) string {
	for _, client := range clients {
		if client.Title != "WebcamOverlay" {
			continue
		}
		if client.PID > 0 && client.PID != int64(owner) {
			continue
		}
		if client.Address == "" {
			return ""
		}
		return client.Address
	}
	return ""
}

func windowAddress(owner int) string {
	text, err := platform.RunStdout("hyprctl", "clients", "-j")
	if err != nil {
		return ""
	}
	var clients []webcamClient
	if err := json.Unmarshal([]byte(text), &clients); err != nil {
		return ""
	}
	return overlayAddress(clients, owner)
}

// waitForOverlay waits for the overlay window, an exited player, or the
// deadline. A camera that is merely cold gets the full timeout.
func waitForOverlay(waiter *process.Waiter, pid int) (string, overlayWait) {
	deadline := time.Now().Add(overlayTimeout)
	for {
		if address := windowAddress(pid); address != "" {
			return address, overlayFound
		}
		if waiter.Exited() {
			return "", overlayExited
		}
		if !time.Now().Before(deadline) {
			return "", overlayTimedOut
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// stopOverlay stops the overlay Reel spawned and reaps it.
func stopOverlay(waiter *process.Waiter) {
	platform.Signal(waiter.PID(), platform.SIGTERM)
	deadline := time.Now().Add(100 * time.Millisecond)
	for time.Now().Before(deadline) {
		if waiter.Exited() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	platform.Signal(waiter.PID(), platform.SIGKILL)
	_ = waiter.Wait()
}

// CleanupWebcam stops the overlay process from a take, if one is recorded.
func (s *Service) CleanupWebcam() {
	if pid, ok := platform.ReadPID(s.paths.WebcamPID); ok {
		platform.Kill(pid, platform.SIGTERM)
		// Poll briefly instead of always paying a fixed wait on stop.
		for attempt := 0; attempt < 20; attempt++ {
			if !platform.Alive(pid) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if platform.Alive(pid) {
			platform.Kill(pid, platform.SIGKILL)
		}
	}
	platform.RemoveQuiet(s.paths.WebcamPID)
}

// webcamDevice is the camera to open. A chosen camera that is not plugged in
// falls back to the first one found, with a notice.
func (s *Service) webcamDevice(explicit string) (string, bool) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, true
		}
	}
	found := listWebcams()
	if len(found) == 0 {
		return "", false
	}
	first := found[0]
	if explicit != "" {
		platform.Notify("Reel", "normal", fmt.Sprintf("The chosen webcam is not connected, so Reel is using %s.", first.Label))
	}
	return first.ID, true
}

// startWebcam launches the mpv overlay and places it in the recorded corner.
func (s *Service) StartWebcam(target, size, explicitDevice string) bool {
	if size == "off" || size == "" {
		return true
	}
	if !platform.ToolAvailable("mpv") {
		platform.Notify("Reel", "critical", "mpv is missing, so the webcam overlay cannot start.")
		return false
	}

	device, ok := s.webcamDevice(explicitDevice)
	if !ok {
		platform.Notify("Reel", "critical", "No webcam was found.")
		return false
	}

	s.CleanupWebcam()

	captureOptions := "framerate=30"
	if formats, err := platform.RunStdout("v4l2-ctl", "--list-formats-ext", "-d", device); err == nil {
		for _, resolution := range []string{"640x360", "1280x720", "1920x1080"} {
			if strings.Contains(formats, resolution) {
				captureOptions = "video_size=" + resolution + "," + captureOptions
				break
			}
		}
	}

	cmd := exec.Command("mpv",
		"av://v4l2:"+device,
		"--profile=low-latency",
		"--untimed",
		"--no-cache",
		"--demuxer-lavf-o="+captureOptions,
		"--vf=lavfi=[crop=ih*8/9:ih]",
		"--title=WebcamOverlay",
		"--wayland-app-id=WebcamOverlay-"+size,
		"--no-border",
		"--no-audio",
		"--no-osc",
		"--osd-level=0",
		"--really-quiet",
	)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil

	waiter, err := process.Start(cmd)
	if err != nil {
		return false
	}
	pid := waiter.PID()
	_ = platform.WritePID(s.paths.WebcamPID, pid)

	address, reason := waitForOverlay(waiter, pid)
	if reason != overlayFound {
		// An exited player has already been reaped, so only a live one may
		// still be signalled.
		if reason == overlayTimedOut {
			stopOverlay(waiter)
		}
		platform.RemoveQuiet(s.paths.WebcamPID)
		s.logf("webcam: the overlay did not open; the take continues without it")
		platform.Notify("Reel", "normal", "The webcam did not start, so this take has no camera.")
		return false
	}

	resizeOverlay(address, target, size)
	time.Sleep(350 * time.Millisecond)
	resizeOverlay(address, target, size)
	return true
}

// resizeOverlay places the 8:9 camera in the bottom-right corner of the
// recorded rectangle, mirroring omarchy-capture-webcam-resize.
func resizeOverlay(address, target, size string) {
	x, y, width, height, ok := capture.TargetGeometry(target)
	if !ok {
		return
	}
	camX, camY, camWidth, camHeight, ok := overlayRect(x, y, width, height, size)
	if !ok {
		return
	}

	window := "address:" + address
	dispatch(
		fmt.Sprintf("hl.dsp.window.resize({ window = \"%s\", x = %d, y = %d })", window, camWidth, camHeight),
		[2]string{"resizewindowpixel", fmt.Sprintf("exact %d %d,%s", camWidth, camHeight, window)},
	)
	dispatch(
		fmt.Sprintf("hl.dsp.window.move({ window = \"%s\", x = %d, y = %d })", window, camX, camY),
		[2]string{"movewindowpixel", fmt.Sprintf("exact %d %d,%s", camX, camY, window)},
	)
}

// overlayRect is the camera's size and corner inside a recorded rectangle.
func overlayRect(x, y, width, height int64, size string) (int64, int64, int64, int64, bool) {
	const margin = int64(40)
	if width <= 2*margin || height <= 2*margin {
		return 0, 0, 0, 0, false
	}

	scaleHeight := height
	availableWidth := width - 2*margin
	if scaleHeight*3/10 > availableWidth {
		scaleHeight = availableWidth * 10 / 3
	}

	var camHeight int64
	if size == "small" {
		camHeight = (scaleHeight*9 + 25) / 50
	} else if size == "large" {
		camHeight = (scaleHeight*27 + 40) / 80
	} else {
		camHeight = (scaleHeight + 2) / 4
	}
	camWidth := (camHeight*8 + 4) / 9
	if camWidth <= 0 || camHeight <= 0 {
		return 0, 0, 0, 0, false
	}

	camX := x + width - camWidth - margin
	camY := y + height - camHeight - margin
	if camX < x+margin {
		camX = x + margin
	}
	if camY < y+margin {
		camY = y + margin
	}
	return camX, camY, camWidth, camHeight, true
}

func dispatch(lua string, legacy [2]string) {
	if platform.RunOK("hyprctl", "dispatch", lua) != nil {
		_ = platform.RunOK("hyprctl", "dispatch", legacy[0], legacy[1])
	}
}
