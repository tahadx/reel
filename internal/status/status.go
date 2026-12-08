package status

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/process"
	"github.com/tahadx/reel/internal/state"
	"github.com/tahadx/reel/internal/zoom"
)

// Service owns the status document and state recovery for one runtime layout.
type Service struct {
	paths platform.Paths
	zoom  *zoom.Service
}

func New(paths platform.Paths, zoomSvc *zoom.Service) *Service {
	return &Service{paths: paths, zoom: zoomSvc}
}

// Document is the document `reel status --json` prints: the take state
// plus the live save jobs, the last saved take, the clock, and the elapsed
// time.
type Document struct {
	state.TakeState
	Last    *state.LastTake    `json:"-"`
	Replay  *state.ReplayState `json:"-"`
	Saves   []history.Job      `json:"-"`
	Now     int64              `json:"-"`
	Elapsed int64              `json:"-"`
	Active  bool               `json:"-"`
}

// MarshalJSON flattens the state and adds the derived view fields.
func (d Document) MarshalJSON() ([]byte, error) {
	body, err := json.Marshal(d.TakeState)
	if err != nil {
		return nil, err
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil {
		return nil, err
	}
	add := func(key string, value any) error {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		object[key] = raw
		return nil
	}
	if err := add("now", d.Now); err != nil {
		return nil, err
	}
	if err := add("elapsed", d.Elapsed); err != nil {
		return nil, err
	}
	if err := add("active", d.Active); err != nil {
		return nil, err
	}
	if len(d.Saves) > 0 {
		if err := add("saves", d.Saves); err != nil {
			return nil, err
		}
	}
	if d.Last != nil {
		if err := add("last", d.Last); err != nil {
			return nil, err
		}
	}
	if d.Replay != nil {
		if err := add("replay", replayDocument(*d.Replay)); err != nil {
			return nil, err
		}
	}
	return json.Marshal(object)
}

// replayDocument is the panel's view of the rolling buffer. Availability is a
// live tool check, so a missing gpu-screen-recorder disables the setting
// without having to start anything.
func replayDocument(replay state.ReplayState) map[string]any {
	armed := replay.Armed && platform.Alive(replay.PID)
	if replay.Armed && !armed && replay.Error == "" {
		replay.Error = "The replay buffer stopped unexpectedly."
	}
	return map[string]any{
		"armed":       armed,
		"available":   platform.ToolAvailable("gpu-screen-recorder"),
		"pid":         replay.PID,
		"seconds":     replay.Seconds,
		"storage":     replay.Storage,
		"fps":         replay.FPS,
		"target":      replay.Target,
		"targetKind":  replay.TargetKind,
		"targetLabel": replay.TargetLabel,
		"startedAt":   replay.StartedAt,
		"lastSaved":   replay.LastSaved,
		"error":       replay.Error,
	}
}

// Current prints the current state, or the compact JSON the panel reads. It
// reconciles first so a state file left behind by a recorder or save pass that
// exited on its own never keeps the shell stuck on a take.
func (s *Service) Current(asJSON bool) platform.Result {
	s.Reconcile()
	takeState := state.LoadStateOrIdle(s.paths)

	if asJSON {
		return platform.Result{JSON: s.statusDocument(takeState)}
	}

	var text string
	switch takeState.Status {
	case state.StatusRecording:
		text = "Recording " + platform.FormatDuration(takeState.Elapsed(platform.NowSecs()))
	case state.StatusPaused:
		text = "Paused " + platform.FormatDuration(takeState.Elapsed(platform.NowSecs()))
	case state.StatusFinalizing:
		text = "Saving"
	case state.StatusStarting:
		text = "Starting"
	default:
		if history.CountJobs(s.paths) > 0 {
			text = "Saving"
		} else if replay, ok := state.LoadReplay(s.paths); ok && replay.Armed && platform.Alive(replay.PID) {
			text = "Replay buffer on · last " + replayLengthWords(replay.Seconds)
			if replay.FPS > 0 {
				text += fmt.Sprintf(" · %d fps", replay.FPS)
			}
		} else {
			text = "Idle"
		}
	}
	return platform.Result{Text: text}
}

// replayLengthWords is the compact buffer length for the text status.
func replayLengthWords(seconds int64) string {
	if seconds >= 60 && seconds%60 == 0 {
		return fmt.Sprintf("%dm", seconds/60)
	}
	return fmt.Sprintf("%ds", seconds)
}

func (s *Service) statusDocument(takeState state.TakeState) Document {
	now := platform.NowSecs()
	document := Document{
		TakeState: takeState,
		Saves:     history.ListJobs(s.paths),
		Now:       now,
		Elapsed:   takeState.Elapsed(now),
		Active:    takeState.Status.Active(),
	}
	replay, _ := state.LoadReplay(s.paths)
	document.Replay = &replay
	// A save publishes last.json; surface it while the engine is idle so the
	// panel keeps the finished take after the recording state clears.
	if takeState.Status == state.StatusIdle {
		if last, ok := state.LoadLast(s.paths); ok {
			document.Last = &last
		}
	}
	return document
}

// reconcileReplay releases a record whose encoder exited on its own, so the
// panel reports a stopped buffer instead of an armed one that saves nothing.
func (s *Service) reconcileReplay() {
	state.ReconcileReplay(s.paths)
}

// reconcile flips a state file left behind by a recorder that exited on its own
// back to idle, retries quarantines a read-only recordings folder denied, and
// releases state owned by a save pass that is no longer running.
func (s *Service) Reconcile() {
	recovered := state.RetryQuarantine(s.paths)
	history.ReconcileJobs(s.paths)
	s.reconcileReplay()
	takeState, ok := state.LoadState(s.paths)
	if !ok {
		return
	}

	for _, pair := range recovered {
		oldPath, newPath := pair[0], pair[1]
		if takeState.File != oldPath {
			continue
		}
		takeState.File = newPath
		if takeState.Output == "" || takeState.Output == oldPath {
			takeState.Output = oldPath
		}
		takeState.PendingCapture = ""
		takeState.Error = fmt.Sprintf("Untrimmed footage is at %s.", newPath)
		_ = state.SaveState(s.paths, takeState)
	}

	switch takeState.Status {
	case state.StatusStarting:
		pid, _ := platform.ReadPID(s.paths.Starting)
		if pid > 0 && platform.Alive(pid) {
			return
		}
		// The arming supervisor is gone. A warm-up encoder may still be live;
		// stop it before declaring the take abandoned so it cannot keep
		// recording behind an idle state.
		if takeState.PID > 0 && platform.Alive(takeState.PID) {
			platform.Kill(takeState.PID, platform.SIGINT)
			if !process.WaitForExit(takeState.PID, 2*time.Second) {
				platform.Kill(takeState.PID, platform.SIGKILL)
			}
		}
		takeState.Status = state.StatusIdle
		if takeState.File == "" {
			takeState.Error = "The selection ended without a target."
		} else {
			capture, found := s.recoverCapture(&takeState)
			takeState.Error = noteRecovery(&takeState, "The recorder stopped while starting.", capture, found,
				"The recorder stopped while starting.")
		}
		_ = state.SaveState(s.paths, takeState)
		platform.RemoveQuiet(s.paths.Starting)
		platform.RemoveQuiet(s.paths.PIDFile)
		platform.RemoveQuiet(s.paths.Socket)
		platform.RemoveQuiet(s.paths.Cancel)
		return

	case state.StatusFinalizing:
		// The encoder is gone even if `stop` died before it could return the
		// state to idle. A live save job owns the capture now; release the
		// engine without touching that file.
		if history.CountJobs(s.paths) > 0 {
			takeState.Status = state.StatusIdle
			_ = state.SaveState(s.paths, takeState)
			return
		}
		at := takeState.FinalizeAt
		now := platform.NowSecs()
		if platform.Alive(takeState.FinalizePID) {
			return
		}
		// The save job needs a moment to start and publish its pid. Do not
		// race the stop path while it is still shutting the encoder down.
		if takeState.FinalizePID <= 0 && at > 0 && now-at < 20 {
			return
		}
		takeState.Status = state.StatusIdle
		capture, found := s.recoverCapture(&takeState)
		takeState.Error = noteRecovery(&takeState, "The save pass stopped.", capture, found,
			"The save pass stopped. The take is still in your recordings folder.")
		_ = state.SaveState(s.paths, takeState)
		return

	case state.StatusRecording, state.StatusPaused:
	default:
		return
	}

	if platform.Alive(takeState.PID) {
		return
	}
	takeState.Status = state.StatusIdle
	capture, found := s.recoverCapture(&takeState)
	takeState.Error = noteRecovery(&takeState, "The recorder exited without a stop.", capture, found,
		"The recorder exited without a stop.")
	_ = state.SaveState(s.paths, takeState)
	s.zoom.DisableRecordingZoom()
}

// recovery is a capture that survived a dead recorder or save pass.
type recovery struct {
	capture string
	// quarantined is true once the capture really sits under an -untrimmed name.
	quarantined bool
}

// recoverCapture quarantines a countdown capture that predates the `output`
// field, or reports the untrimmed capture the dead pass left behind.
func (s *Service) recoverCapture(takeState *state.TakeState) (recovery, bool) {
	if capture, ok := s.quarantineLegacyCapture(takeState); ok {
		return recovery{capture: capture, quarantined: true}, true
	}
	capture, ok := untrimmedCapture(*takeState)
	if !ok {
		return recovery{}, false
	}
	return recovery{capture: capture, quarantined: platform.IsUntrimmed(capture)}, true
}

// quarantineLegacyCapture moves a countdown capture that predates the `output`
// field before it can appear in history. An ordinary take needs no move.
func (s *Service) quarantineLegacyCapture(takeState *state.TakeState) (string, bool) {
	file := takeState.File
	if file == "" {
		return "", false
	}
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() || platform.IsUntrimmed(file) {
		return "", false
	}
	if takeState.Output != "" && takeState.Output != file {
		return "", false
	}
	if takeState.TrimStart <= 0 {
		return "", false
	}

	quarantined, err := state.QuarantineCaptureLedger(s.paths, file)
	if err != nil {
		return "", false
	}
	takeState.File = quarantined
	if takeState.Output == "" {
		takeState.Output = file
	}
	takeState.PendingCapture = ""
	return quarantined, true
}

// untrimmedCapture is a capture that still needs its countdown trimmed off, if
// it is still on disk.
func untrimmedCapture(takeState state.TakeState) (string, bool) {
	capture := takeState.File
	if capture == "" {
		return "", false
	}
	if info, err := os.Stat(capture); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	if takeState.Output == "" {
		return capture, takeState.TrimStart > 0
	}
	return capture, capture != takeState.Output
}

// noteRecovery words the failure so the user knows the file is kept but
// withheld. A capture whose folder refused the move is still on disk under its
// ordinary name, and the ledger keeps history from offering it.
func noteRecovery(takeState *state.TakeState, prefix string, capture recovery, found bool, fallback string) string {
	if !found {
		return fallback
	}
	if capture.quarantined {
		takeState.PendingCapture = ""
		return fmt.Sprintf("%s Untrimmed footage is at %s.", prefix, capture.capture)
	}
	takeState.PendingCapture = capture.capture
	return fmt.Sprintf(
		"%s The countdown capture at %s is withheld from history and sharing until it can be moved aside.",
		prefix, capture.capture,
	)
}
