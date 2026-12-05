package telemetry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/platform"
)

// readTelemetryZoom is the compositor zoom mirrored for a take.
func readTelemetryZoom(path string) float64 {
	text, err := os.ReadFile(path)
	if err != nil {
		return 1
	}
	zoom, err := strconv.ParseFloat(strings.TrimSpace(string(text)), 64)
	if err != nil || !platform.Finite(zoom) || zoom < 1 {
		return 1
	}
	return platform.Clamp(zoom, 1, 4)
}

// writeTelemetryZoom mirrors the live zoom factor for telemetry.
func writeTelemetryZoom(path string, zoom float64) {
	if !platform.Finite(zoom) {
		zoom = 1
	}
	zoom = platform.Clamp(zoom, 1, 4)
	temp := strings.TrimSuffix(path, filepath.Ext(path)) + ".tmp"
	if err := os.WriteFile(temp, []byte(fmt.Sprintf("%.4f", zoom)), 0o644); err != nil {
		return
	}
	_ = os.Rename(temp, path)
}

// PersistTelemetry copies a telemetry file into the take's hidden sidecar
// folder.
func PersistTelemetry(paths platform.Paths, take, source string) (string, error) {
	if !platform.IsRegularFile(source) {
		return "", errors.New("no telemetry was recorded for this take")
	}
	if _, err := platform.EnsureSidecarDir(take); err != nil {
		return "", err
	}
	target := platform.TelemetryPath(take)
	data, err := os.ReadFile(source)
	if err != nil {
		return "", fmt.Errorf("cannot copy telemetry to %s: %w", target, err)
	}
	if err := os.WriteFile(target, data, 0o600); err != nil {
		return "", fmt.Errorf("cannot copy telemetry to %s: %w", target, err)
	}
	_ = os.Chmod(target, 0o600)
	platform.RemoveQuiet(platform.LegacyTelemetryPath(take))
	return target, nil
}

// ClearTelemetry removes the runtime telemetry file so a failed save from the
// previous take cannot be mistaken for this one.
func ClearTelemetry(paths platform.Paths) {
	platform.RemoveQuiet(paths.SessionTelemetry)
}

// RecordUnavailable writes a diagnostic start/stop pair when telemetry cannot
// map its source at all.
func RecordUnavailable(paths platform.Paths, space *CaptureSpace, fps int64, code SourceError) {
	file, err := os.OpenFile(paths.SessionTelemetry, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	writer := &telemetryWriter{file: file, t0: time.Now(), t0ns: monotonicNS()}
	writer.write(startValue(space, fps, "none", code, writer.t0ns))
	t := writer.t()
	writer.write(stopValue(t, "error", code))
	_ = file.Close()
}
