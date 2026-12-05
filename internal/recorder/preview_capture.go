package recorder

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/platform"
)

// Preview captures a still of the focused monitor. The take itself is framed
// later in the picker, so this is only a rough look at the screen before
// recording.
//
// A failure is returned as an error; the CLI prints it and exits 1.
func (s *Service) Preview(asJSON, noteOnly bool) (platform.Result, error) {
	name, x, y, width, height, ok := focusedMonitorFrame()
	if !ok {
		return platform.Result{}, errors.New("Reel could not read the monitor layout from Hyprland.")
	}
	target := "monitor:" + name
	if width <= 0 || height <= 0 {
		return platform.Result{}, errors.New("The next-take preview has no area to capture.")
	}
	note := "Pick a window, area, or monitor at record time"

	if noteOnly {
		if asJSON {
			return platform.Result{JSON: map[string]any{
				"path":   "",
				"target": target,
				"width":  width,
				"height": height,
				"note":   note,
			}}, nil
		}
		return platform.Result{Text: note}, nil
	}

	if !platform.ToolAvailable("grim") {
		return platform.Result{}, errors.New("grim is missing, so Reel cannot draw the next-take preview.")
	}

	destination := filepath.Join(s.paths.Runtime, fmt.Sprintf("next-preview-%d.jpg", platform.NowMillis()))
	if entries, err := os.ReadDir(s.paths.Runtime); err == nil {
		for _, entry := range entries {
			entryName := entry.Name()
			if strings.HasPrefix(entryName, "next-preview-") && strings.HasSuffix(entryName, ".jpg") {
				old := filepath.Join(s.paths.Runtime, entryName)
				if old != destination {
					platform.RemoveQuiet(old)
				}
			}
		}
	}

	scale := 1.0
	if width > 720 {
		scale = 720.0 / float64(width)
	}
	region := fmt.Sprintf("%d,%d %dx%d", x, y, width, height)
	captureErr := platform.RunOK("grim",
		"-g", region,
		"-s", strconv.FormatFloat(scale, 'f', 4, 64),
		"-t", "jpeg",
		"-q", "85",
		destination,
	)
	if captureErr != nil || !platform.IsRegularFile(destination) {
		return platform.Result{}, errors.New("The next-take preview could not be captured.")
	}

	if asJSON {
		return platform.Result{JSON: map[string]any{
			"path":   destination,
			"target": target,
			"width":  width,
			"height": height,
			"note":   note,
		}}, nil
	}
	return platform.Result{Text: destination}, nil
}

// focusedMonitorFrame is the compositor rectangle of the focused output.
func focusedMonitorFrame() (name string, x, y, width, height int64, ok bool) {
	for _, monitor := range capture.Monitors() {
		if !monitor.Focused || monitor.Name == "" {
			continue
		}
		width, height = capture.MonitorSize(monitor)
		return monitor.Name, monitor.X, monitor.Y, width, height, true
	}
	return "", 0, 0, 0, 0, false
}
