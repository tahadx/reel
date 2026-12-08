package export

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/media"
	"github.com/tahadx/reel/internal/motion"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/project"
	"github.com/tahadx/reel/internal/state"
	"github.com/tahadx/reel/internal/telemetry"
	"github.com/tahadx/reel/internal/zoom"
)

// takeOptions carries the save-pass choices for this take. stop resolves them
// with the take and passes them in, because a newer take may own the live
// settings by the time this save starts. The state fallback keeps a hand-run
// __finalize working.
type takeOptions struct {
	enabled      bool
	depth        float64
	clickEffects string
}

func (s *Service) takeOptions(args FinalizeArgs) takeOptions {
	var settings *config.Settings
	if takeState, ok := state.LoadState(s.paths); ok {
		settings = takeState.Settings
	}
	clickEffects := "off"
	if settings != nil {
		clickEffects = settings.ClickEffect()
	}
	if args.ClickEffects != "" {
		clickEffects = config.NormalizeClickEffect(args.ClickEffects)
	}
	if args.AutoZoomDepth > 0 {
		return takeOptions{
			enabled:      args.AutoZoom,
			depth:        args.AutoZoomDepth,
			clickEffects: clickEffects,
		}
	}
	enabled, depth := false, 2.0
	if settings != nil {
		enabled = settings.AutoZoom
		depth = settings.AutoZoomDepthValue()
	}
	return takeOptions{
		enabled:      enabled,
		depth:        depth,
		clickEffects: clickEffects,
	}
}

// telemetryFor reports the telemetry file the save pass may use. An explicit
// per-job snapshot wins; otherwise the live take's session log is used only
// when the recorder ran the listener. An out-of-band save such as the replay
// buffer sets NoTelemetry: the buffer has no pointer telemetry, and borrowing
// the live take's session would attach an unrelated pointer path to the clip.
func (s *Service) telemetryFor(args FinalizeArgs) string {
	if args.NoTelemetry {
		return ""
	}
	if args.Telemetry != "" && platform.IsRegularFile(args.Telemetry) {
		return args.Telemetry
	}
	takeState, ok := state.LoadState(s.paths)
	if !ok || !takeState.Telemetry {
		return ""
	}
	if platform.IsRegularFile(s.paths.SessionTelemetry) {
		return s.paths.SessionTelemetry
	}
	return ""
}

// projectFromTelemetry builds the project for a take from its telemetry.
//
// Every saved take with telemetry gets one, even when auto zoom is off: the
// file records the capture facts, the trim, and whether auto zoom was on so a
// later reel render does not need live settings. The keyframe times are
// saved-take time (t - trimStart, floored at 0).
func (s *Service) projectFromTelemetry(
	telemetryFile, input, output string,
	trimStart float64,
	options takeOptions,
	target, targetKind string,
) (project.Project, error) {
	text, err := os.ReadFile(telemetryFile)
	if err != nil {
		return project.Project{}, fmt.Errorf("cannot read the telemetry at %s: %w", telemetryFile, err)
	}
	parsedTelemetry := telemetry.ParseTelemetry(text)
	width := parsedTelemetry.Width
	height := parsedTelemetry.Height
	if width == 0 || height == 0 {
		return project.Project{}, fmt.Errorf("the telemetry at %s has no capture size", telemetryFile)
	}
	trim := 0.0
	if platform.Finite(trimStart) {
		trim = math.Max(trimStart, 0)
	}
	captured := platform.DurationOf(input)
	raw := captured
	if captured <= 0 {
		raw = parsedTelemetry.StopT
	}
	duration := math.Max(raw-trim, 0)
	fps := 60.0
	if platform.Finite(parsedTelemetry.FPS) && parsedTelemetry.FPS > 0 {
		fps = parsedTelemetry.FPS
	}

	takeProject := project.ForTake(project.RelativeTake(output), width, height, fps, duration)
	takeProject.TrimStart = trim
	// The start record is the authoritative capture; the recorder's stop
	// arguments are the fallback for a log without one.
	if parsedTelemetry.Capture.Kind == "" {
		takeProject.Capture = project.Capture{
			Kind:   targetKind,
			Target: target,
		}
	} else {
		takeProject.Capture = parsedTelemetry.Capture
		if target != "" {
			takeProject.Capture.Target = target
		}
		if targetKind != "" {
			takeProject.Capture.Kind = targetKind
		}
	}
	takeProject.Telemetry = filepath.Base(platform.TelemetryPath(output))
	// Manual zoom happens inside the compositor, so a take recorded while
	// zoomed already shows a magnified frame. Pointer telemetry is still in
	// desktop pixels; map every pointer event into the pixels the saved frame
	// actually shows before the camera or the click effects use it. A monitor
	// take runs Hyprland's attached rigid camera, which can be reconstructed
	// from the click and its zoom alone. A window or area take runs a detached
	// camera whose position telemetry does not record, so its points stay as
	// they are rather than being guessed.
	attached := takeProject.Capture.Kind == "monitor"
	frameWidth := float64(width)
	frameHeight := float64(height)
	recorded := func(x, y, zoom float64) (float64, float64) {
		return capture.RecordedPoint(x, y, zoom, frameWidth, frameHeight, attached)
	}
	presses := make([]motion.Click, 0, len(parsedTelemetry.Presses))
	for _, press := range parsedTelemetry.Presses {
		x, y := recorded(press.X, press.Y, press.Zoom)
		presses = append(presses, motion.Click{T: press.T, X: x, Y: y, Zoom: press.Zoom})
	}
	clicks := make([]motion.Click, 0, len(parsedTelemetry.Clicks))
	for _, click := range parsedTelemetry.Clicks {
		x, y := recorded(click.X, click.Y, click.Zoom)
		clicks = append(clicks, motion.Click{T: click.T, X: x, Y: y, Zoom: click.Zoom})
	}
	samples := make([]motion.Sample, 0, len(parsedTelemetry.Samples))
	for _, sample := range parsedTelemetry.Samples {
		x, y := recorded(sample.X, sample.Y, parsedTelemetry.ZoomAt(sample.T))
		samples = append(samples, motion.Sample{T: sample.T, X: x, Y: y})
	}
	refiner := zoom.NewRefiner(s.paths, input, trim).WithSamples(samples)
	refine := func(enter, hold, cx, cy float64) []project.Target {
		return refiner.Targets(enter, hold, cx, cy, float64(width), float64(height))
	}
	bounds := capture.FrameBounds(float64(width), float64(height))
	mode := capture.CaptureModeFromKind(takeProject.Capture.Kind)
	takeProject.Camera = project.BuildCameraForCapture(
		presses,
		options.enabled,
		options.depth,
		bounds,
		mode,
		trim,
		parsedTelemetry.Scrolls,
		refine,
	)
	takeProject.Ripples = effectRipples(clicks, bounds, trim, options.clickEffects)
	return takeProject, nil
}

// effectRipples is the effect block for a take. The accent is resolved now so
// the saved project keeps the look it was rendered with even after a theme
// switch; an effects-off take still records the switch as off.
func effectRipples(clicks []motion.Click, bounds capture.CaptureBounds, trim float64, style string) project.Ripples {
	style = project.ValidEffectStyle(style)
	if style == "off" {
		return project.DefaultRipples()
	}
	ripples := project.DefaultRipples()
	ripples.Enabled = true
	ripples.Style = style
	ripples.Color = platform.ThemeAccent()
	for _, click := range project.ClicksInCapture(clicks, bounds, trim) {
		ripples.Clicks = append(ripples.Clicks, project.NewRippleClick(click.T, click.X, click.Y))
	}
	return ripples
}

// writeProject writes <take>.json into the hidden sidecar folder. A
// write failure is logged and never fails the save: the take is already valid
// and a project is only useful for re-renders.
func (s *Service) writeProject(take string, takeProject project.Project) (string, bool) {
	path := project.ProjectPath(take)
	if _, err := platform.EnsureSidecarDir(take); err != nil {
		s.logf("finalize: no project written: %v", err)
		return "", false
	}
	if err := project.SaveProject(path, takeProject); err != nil {
		s.logf("finalize: cannot write %s: %v", path, err)
		return "", false
	}
	platform.RemoveQuiet(project.LegacyProjectPath(take))
	s.logf("finalize: project written to %s (%d keyframes)", path, len(takeProject.Camera.Keyframes))
	return path, true
}

// persistTelemetry copies pointer telemetry beside a successfully saved take.
// A copy failure is logged and never fails the save.
func (s *Service) persistTelemetry(take, source string) bool {
	if !platform.IsRegularFile(take) {
		s.logf("finalize: telemetry not copied because %s is missing", take)
		return false
	}
	path, err := telemetry.PersistTelemetry(s.paths, take, source)
	if err != nil {
		s.logf("finalize: telemetry copy failed for %s: %v", take, err)
		return false
	}
	s.logf("finalize: telemetry copied to %s", path)
	return true
}

// Finalize is the hidden __finalize process spawned by stop. Its job record
// is removed on every exit path; a process that dies without reaching here is
// cleaned by saves reconcile.
func (s *Service) Finalize(ctx context.Context, args FinalizeArgs) error {
	err := s.runFinalizeInner(ctx, args)
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if args.Job != "" {
		history.RemoveJob(s.paths, args.Job)
	}
	return err
}

func (s *Service) runFinalizeInner(ctx context.Context, args FinalizeArgs) error {
	// Keep the take's framing with its result so the panel can show the same
	// area after the recording has finished.
	target, targetKind, targetLabel := "", "", ""
	if args.Target != "" {
		target = args.Target
	}
	if args.TargetKind != "" {
		targetKind = args.TargetKind
	}
	if args.TargetLabel != "" {
		targetLabel = args.TargetLabel
	}
	options := s.takeOptions(args)
	telemetryFile := s.telemetryFor(args)

	file := args.File
	output := args.Output
	if output == "" {
		output = file
	}
	quarantined := output != file

	// Defense in depth for a state file written before output existed: a
	// countdown capture must never be finalized in place. stop normally
	// quarantines it first; if an older or malformed caller did not, move it
	// aside here rather than risk leaving pre-roll footage under the ordinary
	// take name after a failed trim.
	file, output, quarantined, err := s.quarantineBeforeSave(file, output, args.TrimStart, quarantined)
	if err != nil {
		return err
	}

	// Publish the job pid before touching ffmpeg. The service can then tell a
	// live save from one that died, and a late quarantine rename is reflected
	// in the row the panel shows.
	if args.Job != "" {
		history.SetJobPID(s.paths, args.Job, os.Getpid())
		if quarantined {
			history.UpdateJobPaths(s.paths, args.Job, file, output)
		}
	}

	// Render the thumbnail before the save pass. It comes from the raw capture
	// either way, and generating it first means history keeps an image even if
	// the save is interrupted. An existing cache file from an earlier pass is
	// reused.
	preview := args.Preview
	if preview == "" || !platform.IsRegularFile(preview) {
		generated := s.paths.PreviewPath(output)
		if media.MakePreview(ctx, file, generated, args.TrimStart+0.2) {
			preview = generated
		} else {
			preview = ""
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	errorText := ""
	saved := output
	var builtProject *project.Project
	var passErr error

	if args.Project != "" {
		takeProject, err := project.LoadProject(args.Project)
		if err != nil {
			passErr = err
		} else {
			// A project handed to the save pass can be a skeleton: fill its
			// camera from --telemetry when it has none of its own.
			if telemetryFile != "" && len(takeProject.Camera.Keyframes) == 0 && takeProject.Camera.Style != "off" {
				trim := takeProject.TrimStart
				built, err := s.projectFromTelemetry(
					telemetryFile, file, output, trim, options, args.Target, args.TargetKind,
				)
				if err != nil {
					s.logf("finalize: telemetry not applied: %v", err)
				} else {
					takeProject.Camera = built.Camera
				}
			}
			_, passErr = s.RenderTake(ctx, takeProject, file, output, takeProject.TrimStart, args.NoiseCancellation)
		}
	} else if telemetryFile != "" {
		takeProject, err := s.projectFromTelemetry(
			telemetryFile, file, output, args.TrimStart, options, args.Target, args.TargetKind,
		)
		if err != nil {
			// Missing or unusable telemetry must never cost the take.
			s.logf("finalize: telemetry skipped, saving without it: %v", err)
			passErr = s.finalizeVideo(ctx, file, args.TrimStart, output, args.NoiseCancellation)
		} else {
			zoomState := "off"
			if takeProject.Camera.Style != "off" {
				zoomState = "on"
			}
			s.logf(
				"finalize: auto zoom %s depth=%v keyframes=%d effects=%s clicks=%d",
				zoomState,
				takeProject.Camera.Depth,
				len(takeProject.Camera.Keyframes),
				takeProject.Ripples.Style,
				len(takeProject.Ripples.Clicks),
			)
			// No zoom block and no effect click means the render would be a
			// no-op. Use the trim/loudness pass instead, which can stream-copy
			// the tail, and still write the project for a later re-render.
			if !takeProject.Camera.NeedsZoom() && !takeProject.Ripples.NeedsRender() {
				s.logf("finalize: no zoom blocks or click effects; using the trim pass")
				err := s.finalizeVideo(ctx, file, args.TrimStart, output, args.NoiseCancellation)
				if err == nil {
					builtProject = &takeProject
				}
				passErr = err
			} else {
				effectsApplied, err := s.RenderTake(
					ctx, takeProject, file, output, takeProject.TrimStart, args.NoiseCancellation,
				)
				if err == nil {
					// The retry path can drop the effects to keep the camera.
					// The project must describe the saved file, not the choice
					// that failed.
					if !effectsApplied {
						takeProject.Ripples = project.DefaultRipples()
					}
					builtProject = &takeProject
				} else {
					// A camera path or effect must never cost the take. Fall
					// back to the trim/loudness pass and keep the footage, but
					// do not write a project that describes a look the saved
					// take never had.
					s.logf("finalize: render pass failed, saving without it: %v", err)
					passErr = s.finalizeVideo(ctx, file, args.TrimStart, output, args.NoiseCancellation)
				}
			}
		}
	} else {
		passErr = s.finalizeVideo(ctx, file, args.TrimStart, output, args.NoiseCancellation)
	}

	if passErr != nil {
		s.logf("finalize: save pass: %v", passErr)
	}

	telemetrySaved := false
	if passErr == nil {
		// The save pass now owns the normal name. The raw capture must not
		// linger as a second, shippable copy.
		if file != output {
			platform.RemoveQuiet(file)
		}
		// The work file has been validated and renamed into place. The
		// per-job telemetry snapshot is copied beside the take.
		if telemetryFile != "" {
			telemetrySaved = s.persistTelemetry(output, telemetryFile)
		}
		// The project is written last: it points at the take and at the
		// telemetry file that was just copied, and a failed save must not
		// leave a project describing a take that was never produced.
		if builtProject != nil {
			s.writeProject(output, *builtProject)
		}
	} else if file != output {
		// The raw capture is hidden from history and the take name was never
		// published. Keep it and point the user at it instead of losing the
		// footage.
		saved = file
		if args.TrimStart > 0 {
			errorText = fmt.Sprintf(
				"The countdown could not be trimmed. Raw footage is at %s.", file,
			)
		} else {
			errorText = fmt.Sprintf(
				"The save pass failed. The raw capture is kept at %s.", file,
			)
		}
	} else {
		errorText = "The take was saved, but the final pass failed."
	}

	duration := platform.DurationOf(saved)
	size := int64(0)
	if info, err := os.Stat(saved); err == nil {
		size = info.Size()
	}

	last := state.LastTake{
		Path:        saved,
		Preview:     preview,
		Target:      target,
		TargetKind:  targetKind,
		TargetLabel: targetLabel,
		Duration:    platform.JSONFloat(duration),
		Size:        size,
		Telemetry:   telemetrySaved,
		Untrimmed:   quarantined && errorText != "",
		StartedAt:   args.StartedAt,
		FinishedAt:  platform.NowSecs(),
		Error:       errorText,
	}
	if err := state.SaveLast(s.paths, last); err != nil {
		return err
	}

	// A save runs beside the recorder. Only fill an idle state that is not
	// already showing a withheld capture; a live take owns the file now.
	if takeState, ok := state.LoadState(s.paths); ok {
		if takeState.Status == state.StatusIdle && takeState.File == "" {
			_ = state.SaveState(s.paths, state.IdleState())
		}
	}

	if errorText != "" {
		s.notify("critical", errorText)
		return errors.New(errorText)
	}

	seconds := int64(math.Round(duration))
	minutes := fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
	s.logf("finalize: saved %s (%ds, %d bytes)", file, seconds, size)

	if config.LoadSettings(s.paths).NotificationsOn() && platform.ToolAvailable("omarchy-notification-send") {
		// The raw capture is gone by now; both actions point at the saved take.
		cmd := exec.Command("omarchy-notification-send", savedNotificationArgv(args.Notification, minutes, preview, saved)...)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		_ = cmd.Run()
	}
	return nil
}
