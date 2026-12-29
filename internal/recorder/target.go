package recorder

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/platform"
)

// targetCaptureOptions is what gpu-screen-recorder can capture on this
// session.
type targetCaptureOptions struct {
	monitors []string
	portal   bool
}

// parseCaptureOptions reads one entry per line: monitors as NAME|WxH, cameras
// as /dev/videoN|…, and the literal portal when the desktop portal is
// available.
func parseCaptureOptions(text string) targetCaptureOptions {
	var options targetCaptureOptions
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "portal" {
			options.portal = true
			continue
		}
		name, _, found := strings.Cut(line, "|")
		if found && name != "" && !strings.HasPrefix(name, "/dev/") {
			options.monitors = append(options.monitors, name)
		}
	}
	return options
}

// captureOptions probes the recorder. ok=false means the options could not be
// read, so callers keep their old behaviour instead of guessing.
func captureOptions() (targetCaptureOptions, bool) {
	text, err := platform.RunStdoutWithinEnv(recorderEnv(), 2*time.Second, "gpu-screen-recorder", "--list-capture-options")
	if err != nil {
		return targetCaptureOptions{}, false
	}
	options := parseCaptureOptions(text)
	if len(options.monitors) == 0 && !options.portal {
		platform.Debugf("target: gpu-screen-recorder listed no capture options")
		return targetCaptureOptions{}, false
	}
	return options, true
}

// portalChoice is a take the KMS path cannot record, routed through the
// desktop portal.
func portalChoice(monitor, reason string) capture.Choice {
	label := "Portal · pick a source in the system dialog"
	if monitor != "" {
		label = monitor + " · portal"
	}
	warning := ""
	if reason != "" {
		warning = reason + " Reel records through the system portal picker instead: choose the source there, and an area take records the whole output."
	}
	return capture.Choice{
		Target:  "portal",
		Label:   label,
		Warning: warning,
		Kind:    "portal",
		Monitor: monitor,
	}
}

// kmsFallback falls back to the portal for an output that KMS cannot see.
// nil, nil means the KMS path is fine; an error is the honest explanation when
// neither works.
func kmsFallback(name, reason string) (*capture.Choice, error) {
	// Physical monitors are answered by sysfs; only ask the recorder when the
	// output has no DRM connector.
	if present, _ := capture.KMSConnector(name); present {
		return nil, nil
	}
	options, ok := captureOptions()
	if !ok {
		return nil, nil
	}
	for _, monitor := range options.monitors {
		if monitor == name {
			return nil, nil
		}
	}
	if options.portal {
		choice := portalChoice(name, reason)
		return &choice, nil
	}
	return nil, fmt.Errorf(
		"%s has no KMS connector, so gpu-screen-recorder cannot capture it, and portal capture is unavailable. Enable xdg-desktop-portal screen sharing or choose a physical output.",
		name,
	)
}

func monitorChoice(name string) (capture.Choice, error) {
	var monitor capture.Monitor
	found := false
	for _, candidate := range capture.Monitors() {
		if candidate.Name == name {
			monitor = candidate
			found = true
			break
		}
	}
	if !found {
		if name == "" {
			return capture.Choice{}, errors.New("Reel could not read the monitor layout from Hyprland.")
		}
		return capture.Choice{}, fmt.Errorf("%s is not connected. Choose another monitor.", name)
	}
	width, height := capture.MonitorPixels(monitor)
	if width <= 0 || height <= 0 {
		return capture.Choice{}, fmt.Errorf("%s has no usable resolution.", name)
	}
	fallback, err := kmsFallback(name, fmt.Sprintf("%s is a virtual output with no KMS connector.", name))
	if err != nil {
		return capture.Choice{}, err
	}
	if fallback != nil {
		return *fallback, nil
	}
	label := fmt.Sprintf("%s · %d × %d", name, width, height)
	if monitor.Focused {
		label = fmt.Sprintf("%s · %d × %d · focused", name, width, height)
	}
	return capture.Choice{
		Target:  "monitor:" + name,
		Label:   label,
		Kind:    "monitor",
		Monitor: name,
	}, nil
}

func targetExcluded(class, title string) bool {
	class = strings.ToLower(class)
	title = strings.ToLower(title)
	classes := []string{
		"reel",
		"io.github.tahadx.reel",
		"rofi",
		"wofi",
		"fuzzel",
		"walker",
		"hyprlauncher",
		"omarchy-menu",
		"omarchy-launcher",
	}
	for _, needle := range classes {
		if strings.Contains(class, needle) {
			return true
		}
	}
	return title == "reel" || strings.HasPrefix(title, "reel ·") || strings.HasPrefix(title, "reel -")
}

func windowLabel(class, title string) string {
	app := "Window"
	if class != "" {
		runes := []rune(class)
		app = strings.ToUpper(string(runes[0])) + string(runes[1:])
	}
	if title == "" {
		return app
	}
	return app + " · " + title
}

func centreMonitor(x, y, w, h int64) string {
	cx := x + w/2
	cy := y + h/2
	for _, monitor := range capture.Monitors() {
		width, height := capture.MonitorPixels(monitor)
		if cx >= monitor.X && cx < monitor.X+width && cy >= monitor.Y && cy < monitor.Y+height {
			return monitor.Name
		}
	}
	return ""
}

func targetPhysicalSize(x, y, w, h int64) (int64, int64) {
	cx := x + w/2
	cy := y + h/2
	scale := 1.0
	for _, monitor := range capture.Monitors() {
		width, height := capture.MonitorPixels(monitor)
		if cx >= monitor.X && cx < monitor.X+width && cy >= monitor.Y && cy < monitor.Y+height {
			if monitor.Scale > 0 {
				scale = monitor.Scale
			}
			break
		}
	}
	// Match the compositor's boundary rounding: round the physical start and
	// end of the crop, then subtract.
	left := int64(math.Round(float64(x) * scale))
	right := int64(math.Round(float64(x+w) * scale))
	top := int64(math.Round(float64(y) * scale))
	bottom := int64(math.Round(float64(y+h) * scale))
	pixelWidth := right - left
	if pixelWidth < 0 {
		pixelWidth = 0
	}
	pixelHeight := bottom - top
	if pixelHeight < 0 {
		pixelHeight = 0
	}
	return pixelWidth, pixelHeight
}

func targetClientForRect(x, y, w, h int64) (capture.Client, bool) {
	for _, client := range capture.Clients() {
		if !client.Mapped || client.Hidden || targetExcluded(client.Class, client.Title) {
			continue
		}
		if len(client.At) < 2 || len(client.Size) < 2 {
			continue
		}
		if client.At[0] == x && client.At[1] == y && client.Size[0] == w && client.Size[1] == h {
			return client, true
		}
	}
	return capture.Client{}, false
}

func choiceFromRect(x, y, w, h int64) (capture.Choice, error) {
	target := fmt.Sprintf("region:%dx%d+%d+%d", w, h, x, y)
	monitor := centreMonitor(x, y, w, h)
	if monitor != "" {
		fallback, err := kmsFallback(
			monitor,
			fmt.Sprintf("The selection is on %s, a virtual output with no KMS connector.", monitor),
		)
		if err != nil {
			return capture.Choice{}, err
		}
		if fallback != nil {
			return *fallback, nil
		}
	}
	pixelWidth, pixelHeight := targetPhysicalSize(x, y, w, h)
	if client, ok := targetClientForRect(x, y, w, h); ok {
		return capture.Choice{
			Target: target,
			Label: fmt.Sprintf(
				"%s · %d × %d",
				windowLabel(client.Class, client.Title), pixelWidth, pixelHeight,
			),
			Warning: "Records the visible window bounds. Overlapping windows and window movement can appear in the recording.",
			Kind:    "window",
			Monitor: monitor,
		}, nil
	}
	return capture.Choice{
		Target:  target,
		Label:   fmt.Sprintf("Selected area · %d × %d", pixelWidth, pixelHeight),
		Warning: "Records the pixels inside the selected area. Overlapping windows can appear.",
		Kind:    "region",
		Monitor: monitor,
	}, nil
}

// pickerCancelled reports the shared picker's user-cancel exit. It exits 1 with
// no selection when Esc is pressed, and every other failure is real.
func pickerCancelled(result platform.RunResult, err error) bool {
	if result.Stdout != "" {
		return false
	}
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}

// pickWith runs the shared Omarchy picker. A process.Cancelled pick is ok=false; a
// broken picker is an error.
func pickWith(ctx context.Context) (string, bool, error) {
	if !platform.ToolAvailable("omarchy-capture-region") {
		return "", false, errors.New("omarchy-capture-region is missing.")
	}
	result, err := platform.RunContext(ctx, "omarchy-capture-region", "smart", "--match-monitor")
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	if err != nil {
		if pickerCancelled(result, err) {
			return "", false, nil
		}
		platform.Debugf("target: picker failed: %v", err)
		return "", false, errors.New("The screen picker could not be started.")
	}
	if result.Stdout == "" {
		return "", false, nil
	}
	normalized, ok := capture.NormalizeTarget(result.Stdout)
	if !ok {
		return "", false, errors.New("The picker returned a selection Reel could not read, or one that is too small.")
	}
	return normalized, true, nil
}

// pickTargetChoice opens Omarchy's picker. A click snaps to the window or
// monitor under the pointer; a drag selects an area.
func pickTargetChoice(ctx context.Context) (capture.Choice, bool, error) {
	raw, ok, err := pickWith(ctx)
	if err != nil {
		return capture.Choice{}, false, err
	}
	if !ok {
		return capture.Choice{}, false, nil
	}
	if name, ok := strings.CutPrefix(raw, "monitor:"); ok {
		choice, err := monitorChoice(name)
		return choice, true, err
	}
	body := strings.TrimPrefix(raw, "region:")
	width, height, x, y, ok := capture.ParseGeometry(body)
	if !ok {
		return capture.Choice{}, true, errors.New("The picker returned a selection Reel could not read.")
	}
	if width < 16 || height < 16 {
		return capture.Choice{}, true, errors.New("That selection is too small to record.")
	}
	choice, err := choiceFromRect(x, y, int64(width), int64(height))
	return choice, true, err
}

// ResolveTarget resolves an explicit capture target instead of opening the
// picker.
func (s *Service) ResolveTarget(raw string) (capture.Choice, error) {
	// `focused` is the one-click full-screen path: it resolves to whichever
	// monitor Hyprland has focused, without any picker overlay.
	if strings.EqualFold(strings.TrimSpace(raw), "focused") {
		name, ok := capture.FocusedMonitor()
		if !ok {
			return capture.Choice{}, errors.New("Reel could not read the focused monitor from Hyprland.")
		}
		return monitorChoice(name)
	}
	normalized, ok := capture.NormalizeTarget(raw)
	if !ok {
		return capture.Choice{}, errors.New("That capture target could not be read. Use focused, portal, monitor:NAME, or region:WxH+X+Y.")
	}
	if normalized == "portal" {
		return portalChoice("", ""), nil
	}
	if name, ok := strings.CutPrefix(normalized, "monitor:"); ok {
		return monitorChoice(name)
	}
	body := strings.TrimPrefix(normalized, "region:")
	width, height, x, y, ok := capture.ParseGeometry(body)
	if !ok {
		return capture.Choice{}, errors.New("That capture target could not be read.")
	}
	if width < 16 || height < 16 {
		return capture.Choice{}, errors.New("That selection is too small to record.")
	}
	return choiceFromRect(x, y, int64(width), int64(height))
}

// ValidateTarget catches a monitor unplugged between the picker and the
// countdown, and a region that no longer intersects any connected output.
func (s *Service) ValidateTarget(target string) error {
	if name, ok := strings.CutPrefix(target, "monitor:"); ok {
		for _, monitor := range capture.Monitors() {
			if monitor.Name == name {
				return nil
			}
		}
		return fmt.Errorf("%s is no longer connected. Choose another monitor.", name)
	}
	if target == "portal" {
		return nil
	}
	body := strings.TrimPrefix(target, "region:")
	width, height, x, y, ok := capture.ParseGeometry(body)
	if !ok {
		return errors.New("The saved target is malformed. Choose it again.")
	}
	if width < 16 || height < 16 {
		return errors.New("That target is too small to record. Choose it again.")
	}
	cx := x + int64(width)/2
	cy := y + int64(height)/2
	for _, monitor := range capture.Monitors() {
		monitorWidth, monitorHeight := capture.MonitorPixels(monitor)
		if cx >= monitor.X && cx < monitor.X+monitorWidth && cy >= monitor.Y && cy < monitor.Y+monitorHeight {
			return nil
		}
	}
	return errors.New("The selected area is no longer on a connected monitor. Choose the target again.")
}
