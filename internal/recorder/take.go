package recorder

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/capture"
	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/process"
	"github.com/tahadx/reel/internal/state"
	"github.com/tahadx/reel/internal/telemetry"
)

// sendPause writes one pause/resume request to the recorder's socket and reads
// just the reply line.
func sendPause(paths platform.Paths, paused bool) bool {
	conn, err := net.Dial("unix", paths.Socket)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	_ = conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
	payload := fmt.Sprintf("{\"id\":1,\"name\":\"set-paused\",\"data\":%t}\n", paused)
	if _, err := conn.Write([]byte(payload)); err != nil {
		return false
	}
	reply, _ := bufio.NewReader(conn).ReadString('\n')
	return strings.Contains(reply, "\"result\":\"ok\"")
}

// writeTakeState writes a take state while ignoring a lock timeout, matching
// the recorder's best-effort state updates.
func writeTakeState(paths platform.Paths, takeState state.TakeState) {
	if lock, err := platform.Acquire(paths); err == nil {
		defer lock.Close()
	}
	_ = state.SaveState(paths, takeState)
}

// launchedTake is a recorder that really produced a frame, plus the clocks its
// telemetry listener needs.
type launchedTake struct {
	waiter        *process.Waiter
	backend       encBackend
	pid           int
	t0            time.Time
	t0ns          uint64
	firstFrameUS  uint64
	hasFirstFrame bool
	estimate      float64
}

// needsPointerTelemetry reports whether the save pass needs pointer positions
// for this take. Auto zoom can follow the pointer without showing it; click
// effects need the pointer setting, which the caller resolves first.
func needsPointerTelemetry(settings *config.Settings) bool {
	return settings.Cursor || settings.AutoZoom
}

// runTake counts down, starts the webcam, launches the encoder, and moves to
// recording only after the encoder really captured its first frame.
func (s *Service) runTake(ctx context.Context, settings *config.Settings, choice capture.Choice, warmup *audioWarmup, backends []encBackend, gpuFirstFrameMarker bool) (string, error) {
	target := choice.Target
	if target == "portal" && !hasRecordingBackend(backends, backendGPU) {
		message := "Portal capture needs gpu-screen-recorder. The CPU fallback can record a monitor or an area instead."
		s.failStart(message)
		return "", errors.New(message)
	}
	if err := s.ValidateTarget(target); err != nil {
		s.failStart(err.Error())
		return "", err
	}
	// A portal fallback has a warning the picker never got to show, because
	// the panel closes before recording.
	if choice.Kind == "portal" && choice.Warning != "" {
		s.notify("normal", "This output has no KMS connector, so Reel records through the system portal picker.")
	}

	takeState := state.TakeState{
		Status:        state.StatusStarting,
		Stage:         "prepare",
		Target:        target,
		TargetKind:    choice.Kind,
		TargetLabel:   choice.Label,
		TargetWarning: choice.Warning,
		Monitor:       choice.Monitor,
		Settings:      settings,
		StartedAt:     platform.NowSecs(),
	}
	writeTakeState(s.paths, takeState)

	platform.RemoveQuiet(s.paths.Cancel)

	// The recorder still runs without a camera.
	_ = s.webcam.StartWebcam(target, settings.Webcam, settings.WebcamDevice)

	if process.Cancelled(s.paths) {
		s.webcam.CleanupWebcam()
		_ = state.SaveState(s.paths, state.IdleState())
		platform.RemoveQuiet(s.paths.Starting)
		platform.RemoveQuiet(s.paths.Cancel)
		return "", nil
	}

	file := uniqueRecording(settings.OutputDir, settings.Container, settings.FilenamePrefix)
	// Always record into a hidden capture name. The save pass publishes the
	// ordinary take name only after the camera and audio pass.
	captureFile := platform.CapturePath(file)
	takeState.File = captureFile
	takeState.Output = file
	firstFrame := ""
	if gpuFirstFrameMarker {
		firstFrame = captureFile + ".ts"
	}
	captureFPS := settings.FPS

	platform.ResetLog(s.paths)

	// Pointer telemetry runs when the take needs it: the pointer is recorded,
	// auto zoom is on, or a click effect is on.
	trackPointer := needsPointerTelemetry(settings)
	var space *telemetry.CaptureSpace
	if trackPointer {
		resolved, code := telemetry.ResolveCaptureSpace(target, choice.Kind, choice.Monitor, settings.Resolution)
		if code != "" {
			s.logf("telemetry: cannot map %s (%s); the take continues without pointer data", target, code.Code())
		} else {
			space = resolved
		}
	}
	telemetry.ClearTelemetry(s.paths)
	var prepared *telemetry.PreparedTelemetry
	if space != nil {
		prepared = telemetry.NewPreparedTelemetry(s.paths, space)
	}
	telemetryReady := prepared != nil && prepared.Available()
	if trackPointer && !telemetryReady {
		code := telemetry.SourceErrorUnsupportedTarget
		if prepared != nil {
			if preparedCode, ok := prepared.ErrorCode(); ok {
				code = preparedCode
			} else if space != nil {
				code = telemetry.SourceErrorNoDevice
			}
		}
		message := fmt.Sprintf(
			"telemetry: unavailable (%s); the take continues without pointer data",
			code.Code(),
		)
		if hint, ok := code.Hint(); ok {
			message += " — " + hint
		}
		s.logf("%s", message)
	}

	platform.RemoveQuiet(s.paths.Socket)
	platform.RemoveQuiet(s.paths.PIDFile)

	logFile, err := os.OpenFile(s.paths.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return "", fmt.Errorf("cannot open the Reel log: %w", err)
	}
	defer logFile.Close()

	// Wait for the audio monitor to resume before the encoder opens it.
	warmup.ready()

	var hardwareCursor *process.HardwareCursorState
	lastError := ""
	var launched *launchedTake
	cpuEncoder := hasRecordingBackend(backends, backendGPU) && needsCPUEncoder()
	if cpuEncoder {
		s.logf("capture: AMD Polaris detected; encoding on the CPU to avoid a VCE hang")
	}

	for _, backend := range backends {
		if backend == backendWF && target == "portal" {
			continue
		}

		platform.RemoveQuiet(captureFile)
		platform.RemoveQuiet(captureFile + ".ts")

		var args []string
		marker := ""
		if backend == backendGPU {
			if !settings.Cursor && target != "portal" {
				hardwareCursor = process.ForceHardwareCursor(s.paths)
			}
			built, err := gpuCaptureArgs(settings, target, captureFile, s.paths.Socket, firstFrame != "", cpuEncoder)
			if err != nil {
				return "", err
			}
			args = built
			marker = firstFrame
		} else if backend == backendWF {
			var desktop, microphone *string
			if settings.DesktopAudio {
				device := settings.EffectiveDesktopDevice()
				desktop = &device
			}
			if settings.MicrophoneAudio {
				device := settings.EffectiveMicrophoneDevice()
				microphone = &device
			}
			audio := wfAudio(s.paths, desktop, microphone)
			for _, side := range audio.missing {
				s.notify("normal", fmt.Sprintf("Recording without %s audio. The CPU fallback could not find that source.", side))
			}
			if !settings.Cursor {
				// wf-recorder asks the compositor for the overlay cursor
				// unconditionally, so this take cannot honor cursor=off.
				s.logf("capture: wf-recorder always includes the pointer; cursor=off cannot be honored")
				s.notify("normal", "The CPU fallback always includes the pointer in this take.")
			}
			built, err := wfCaptureArgs(wfCapture{
				target:  target,
				fps:     captureFPS,
				codec:   settings.Codec,
				quality: settings.Quality,
				file:    captureFile,
				audio:   audio.device,
			})
			if err != nil {
				wfCleanupAudio(s.paths)
				lastError = err.Error()
				continue
			}
			args = built
		}

		executable := backend.executable()
		platform.Debugf("capture: launching %s for %s", executable, captureFile)
		cursorState := "off"
		if settings.Cursor {
			cursorState = "on"
		}
		telemetryState := "off"
		if telemetryReady {
			telemetryState = "on"
		}
		autoZoomState := "off"
		if settings.AutoZoom {
			autoZoomState = "on"
		}
		s.logf(
			"capture: backend=%s target=%s fps=%d cursor=%s telemetry=%s autoZoom=%s output=%s",
			backend.id(), target, captureFPS, cursorState, telemetryState, autoZoomState, captureFile,
		)

		cmd := exec.Command(executable, args...)
		cmd.Env = append(os.Environ(), recorderEnv()...)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = logFile

		// T0 is the moment the encoder launches. Both T0 and every event use
		// CLOCK_MONOTONIC.
		t0, t0ns := telemetry.ClockStart()
		waiter, spawnErr := process.Start(cmd)
		if spawnErr != nil {
			lastError = fmt.Sprintf("%s did not start: %v", backend.id(), spawnErr)
			s.logf("capture: %s did not start: %v", backend.id(), spawnErr)
			s.discardAttempt(nil, backend, hardwareCursor, captureFile)
			continue
		}
		pid := waiter.PID()
		platform.Debugf("capture: recorder pid %d", pid)
		_ = platform.WritePID(s.paths.PIDFile, pid)

		// The recorder is running now, so the take has started even though its
		// first file can take a moment to appear.
		takeState.Stage = "warmup"
		takeState.PID = pid
		takeState.Backend = backend.id()
		takeState.CanPause = boolPtr(backend.canPause())
		takeState.Telemetry = telemetryReady
		takeState.StartedAt = platform.NowSecs()
		writeTakeState(s.paths, takeState)

		readyFile, firstFrameUS, hasFirstFrame := process.WaitForCaptureFile(ctx, s.paths, captureFile, marker, pid, 15*time.Second)
		readyAt := time.Now()
		// The encoder now owns the monitor; the warm-up stream is done.
		warmup.stop()

		// A stop during the warmup writes the cancel marker; the take never
		// got going, so tear it down quietly. A canceled context does the same.
		if ctx.Err() != nil || process.Cancelled(s.paths) {
			s.stopEarly(earlyTake{
				waiter:   waiter,
				cursor:   hardwareCursor,
				capture:  captureFile,
				file:     file,
				produced: readyFile,
			})
			_ = state.SaveState(s.paths, state.IdleState())
			platform.RemoveQuiet(s.paths.Starting)
			platform.RemoveQuiet(s.paths.Cancel)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", nil
		}

		if !readyFile {
			// No frame was captured, so there is nothing to flush; killing it
			// also avoids the GPU encoder's shutdown crash in this state.
			s.discardAttempt(waiter, backend, hardwareCursor, captureFile)
			lastError = fmt.Sprintf("%s did not produce a frame", backend.id())
			s.logf("capture: %s did not produce a frame; trying the next recorder", backend.id())
			continue
		}

		launched = &launchedTake{
			waiter:        waiter,
			backend:       backend,
			pid:           pid,
			t0:            t0,
			t0ns:          t0ns,
			firstFrameUS:  firstFrameUS,
			hasFirstFrame: hasFirstFrame,
			estimate:      readyAt.Sub(t0).Seconds(),
		}
		break
	}

	if launched == nil {
		s.stopEarly(earlyTake{cursor: hardwareCursor, capture: captureFile, file: file})
		detail := lastError
		if detail == "" {
			detail = "The recorder did not start"
		}
		message := fmt.Sprintf("%s. See %s", detail, s.paths.Log)
		s.failStart(message)
		return "", errors.New(message)
	}

	// Telemetry's t=0 is the encoder launch; the video's t=0 is the first
	// frame. The GPU recorder states that moment in its marker; the CPU
	// fallback only has the file appearing as an estimate.
	firstFrameOffset := launched.estimate
	if launched.hasFirstFrame {
		firstFrameOffset = float64(launched.firstFrameUS)/1_000_000 - float64(launched.t0ns)/1_000_000_000
	}

	// The encoder is live. Start the listener when this take needs pointer data.
	var listener *telemetry.Listener
	if trackPointer {
		switch {
		case prepared != nil && space != nil && telemetryReady:
			listener = prepared.Start(*space, captureFPS, launched.t0, launched.t0ns)
			if listener == nil {
				s.logf("telemetry: listener did not start; the take has no pointer data")
			}
		case prepared != nil && space != nil:
			code, _ := prepared.ErrorCode()
			if code == "" {
				code = telemetry.SourceErrorNoDevice
			}
			prepared.RecordFailure(*space, captureFPS, code)
		case space != nil:
			telemetry.RecordUnavailable(s.paths, space, captureFPS, telemetry.SourceErrorUnsupportedTarget)
		default:
			placeholder := telemetry.UnsupportedCaptureSpace(choice.Kind, target, choice.Monitor)
			telemetry.RecordUnavailable(s.paths, &placeholder, captureFPS, telemetry.SourceErrorUnsupportedTarget)
		}
	}
	telemetryOn := listener != nil
	if listener != nil && firstFrameOffset >= 0 && platform.Finite(firstFrameOffset) {
		listener.NoteVideoStart(firstFrameOffset)
	}

	// The encoder is live now. Show the countdown against a running capture,
	// then trim those seconds from the file so the take starts at zero.
	trimStart := 0.0
	if settings.Countdown > 0 {
		takeState.Stage = "countdown"
		takeState.PID = launched.pid
		takeState.Backend = launched.backend.id()
		takeState.CanPause = boolPtr(launched.backend.canPause())
		takeState.Telemetry = telemetryOn
		takeState.StartedAt = platform.NowSecs()
		writeTakeState(s.paths, takeState)

		cancelled := false
		for tick := settings.Countdown; tick > 0; tick-- {
			select {
			case <-ctx.Done():
				cancelled = true
			case <-time.After(time.Second):
			}
			if cancelled || process.Cancelled(s.paths) {
				break
			}
		}

		if cancelled || process.Cancelled(s.paths) {
			s.stopEarly(earlyTake{
				waiter:   launched.waiter,
				cursor:   hardwareCursor,
				capture:  captureFile,
				file:     file,
				produced: true,
			})
			stopListener(listener, "process.Cancelled", nil)
			_ = state.SaveState(s.paths, state.IdleState())
			platform.RemoveQuiet(s.paths.Starting)
			platform.RemoveQuiet(s.paths.Cancel)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", nil
		}

		trimStart = float64(settings.Countdown) + 0.1
	}
	recordingStartedAt := platform.NowSecs()

	takeState.Status = state.StatusRecording
	takeState.Stage = ""
	takeState.PID = launched.pid
	takeState.Backend = launched.backend.id()
	takeState.CanPause = boolPtr(launched.backend.canPause())
	takeState.Telemetry = telemetryOn
	takeState.Quality = settings.Quality
	takeState.Codec = settings.Codec
	takeState.DesktopAudio = settings.DesktopAudio
	takeState.MicrophoneAudio = settings.MicrophoneAudio
	takeState.NoiseCancellation = settings.NoiseCancellation
	takeState.Cursor = settings.Cursor
	takeState.Webcam = settings.Webcam
	takeState.FPS = captureFPS
	takeState.StartedAt = recordingStartedAt
	takeState.TrimStart = trimStart
	takeState.Paused = false
	takeState.PausedTotal = 0
	takeState.PausedAt = 0
	_ = state.SaveState(s.paths, takeState)

	platform.RemoveQuiet(s.paths.Starting)
	platform.RemoveQuiet(s.paths.Cancel)
	if settings.ManualZoom {
		follow := choice.Kind == "monitor"
		push := pushCameraForTake(follow, settings.AutoZoom, settings.ClickEffect(), *settings)
		s.zoom.EnableRecordingZoom(settings.ZoomMax, follow, push)
	}
	// When telemetry is running, keep this process alive so the listener can
	// watch the encoder's lifetime and close the telemetry file.
	if listener != nil {
		select {
		case <-ctx.Done():
			// A shell reload or logout should not orphan a take. Save it through
			// the same path as `reel stop`, then close the telemetry file.
			if _, err := s.Stop(false); err != nil {
				s.logf("shutdown: stop: %v", err)
			}
			listener.Stop("stopped", nil)
			if _, err := os.Stat(process.HardwareCursorMarker(s.paths)); err == nil {
				hardwareCursor.Restore(s.paths)
			}
			return "", ctx.Err()
		case <-launched.waiter.Done():
			reason := "error"
			waitErr := launched.waiter.Wait()
			if waitErr == nil {
				reason = "stopped"
			} else if sig, ok := process.SyscallSignal(waitErr); ok && (sig == platform.SIGINT || sig == platform.SIGTERM) {
				reason = "stopped"
			}
			listener.Stop(reason, nil)
			// `stop` normally restored these already. If the encoder exited on its
			// own, the supervisor is the last one that can put the desktop back.
			if _, err := os.Stat(process.HardwareCursorMarker(s.paths)); err == nil {
				hardwareCursor.Restore(s.paths)
			}
			s.webcam.CleanupWebcam()
			s.CleanupAudio()
		}
	}
	return file, nil
}

// stopListener closes the telemetry file on an early exit.
func stopListener(listener *telemetry.Listener, reason string, err *string) {
	if listener != nil {
		listener.Stop(reason, err)
	}
}
