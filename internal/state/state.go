package state

import (
	"encoding/json"

	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
)

// maxStateBytes bounds a state file. State files are tiny by design, so a
// larger one is corrupt or planted.
const maxStateBytes = 256 * 1024

// Status is a take's lifecycle stage.
type Status string

// Take statuses.
const (
	StatusIdle       Status = "idle"
	StatusStarting   Status = "starting"
	StatusRecording  Status = "recording"
	StatusPaused     Status = "paused"
	StatusFinalizing Status = "finalizing"
)

// Active reports a take that owns the recorder right now.
func (s Status) Active() bool {
	return s == StatusRecording || s == StatusPaused
}

// TakeState is the recorder state document. The panel reads it through
// `reel status --json`, and a save pass reads the take facts the recorder
// wrote. Unknown fields are kept so a newer build's state survives a downgrade.
type TakeState struct {
	Status            Status           `json:"status"`
	Stage             string           `json:"stage,omitempty"`
	PID               int              `json:"pid,omitempty"`
	File              string           `json:"file,omitempty"`
	Output            string           `json:"output,omitempty"`
	Target            string           `json:"target,omitempty"`
	TargetKind        string           `json:"targetKind,omitempty"`
	TargetLabel       string           `json:"targetLabel,omitempty"`
	TargetWarning     string           `json:"targetWarning,omitempty"`
	Monitor           string           `json:"monitor,omitempty"`
	Backend           string           `json:"backend,omitempty"`
	CanPause          *bool            `json:"canPause,omitempty"`
	Telemetry         bool             `json:"telemetry,omitempty"`
	Quality           string           `json:"quality,omitempty"`
	Codec             string           `json:"codec,omitempty"`
	DesktopAudio      bool             `json:"desktopAudio,omitempty"`
	MicrophoneAudio   bool             `json:"microphoneAudio,omitempty"`
	NoiseCancellation bool             `json:"noiseCancellation,omitempty"`
	Cursor            bool             `json:"cursor,omitempty"`
	Webcam            string           `json:"webcam,omitempty"`
	FPS               int64            `json:"fps,omitempty"`
	StartedAt         int64            `json:"startedAt,omitempty"`
	TrimStart         float64          `json:"trimStart,omitempty"`
	Paused            bool             `json:"paused,omitempty"`
	PausedTotal       int64            `json:"pausedTotal,omitempty"`
	PausedAt          int64            `json:"pausedAt,omitempty"`
	FinalizePID       int              `json:"finalizePid,omitempty"`
	FinalizeAt        int64            `json:"finalizeAt,omitempty"`
	Error             string           `json:"error,omitempty"`
	PendingCapture    string           `json:"pendingCapture,omitempty"`
	Settings          *config.Settings `json:"settings,omitempty"`
	Extra             map[string]any   `json:"-"`
}

// IdleState is the minimal idle state.
func IdleState() TakeState {
	return TakeState{Status: StatusIdle}
}

// WithError words the state's failure so the panel can show it.
func (t TakeState) WithError(message string) TakeState {
	t.Status = StatusIdle
	t.Error = message
	return t
}

// IdleKeepingCapture returns to idle while keeping the capture an error is
// about, so the panel can still point at the file.
func (t TakeState) IdleKeepingCapture(message string) TakeState {
	idle := IdleState()
	idle.File = t.File
	idle.Output = t.Output
	idle.TrimStart = t.TrimStart
	idle.Target = t.Target
	idle.TargetKind = t.TargetKind
	idle.TargetLabel = t.TargetLabel
	idle.PendingCapture = t.File
	idle.Error = message
	return idle
}

// ManualZoomActive reports whether the live controls belong to a recording.
func (t TakeState) ManualZoomActive() bool {
	return t.Status == StatusRecording && t.Settings != nil && t.Settings.ManualZoom
}

// Elapsed is whole seconds of recorded material, excluding pauses.
func (t TakeState) Elapsed(now int64) int64 {
	startedAt := t.StartedAt
	if startedAt == 0 {
		startedAt = now
	}
	elapsed := now - startedAt - t.PausedTotal
	if t.Status == StatusPaused {
		elapsed = t.PausedAt - startedAt - t.PausedTotal
	}
	if elapsed < 0 {
		return 0
	}
	return elapsed
}

// SupportsPause reports whether the recorder for this take supports pause.
func (t TakeState) SupportsPause() bool {
	if t.CanPause != nil {
		return *t.CanPause
	}
	return t.Backend != "wf-recorder"
}

// MarshalJSON merges the state's unknown fields back in.
func (t TakeState) MarshalJSON() ([]byte, error) {
	type plain TakeState
	return platform.MarshalExtra(plain(t), t.Extra)
}

// UnmarshalJSON keeps fields this build does not know about.
func (t *TakeState) UnmarshalJSON(data []byte) error {
	type plain TakeState
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*t = TakeState(decoded)
	if t.Status == "" {
		t.Status = StatusIdle
	}
	t.Extra = platform.UnknownFields(data, TakeState{})
	return nil
}

// LoadState reads the state file.
func LoadState(paths platform.Paths) (TakeState, bool) {
	text, ok := platform.ReadBounded(paths.State, maxStateBytes)
	if !ok {
		return TakeState{}, false
	}
	var state TakeState
	if err := json.Unmarshal(text, &state); err != nil {
		return TakeState{}, false
	}
	return state, true
}

// LoadStateOrIdle reads the state, or returns idle when the file is missing,
// corrupt, or empty.
func LoadStateOrIdle(paths platform.Paths) TakeState {
	if state, ok := LoadState(paths); ok && state.Status != "" {
		return state
	}
	return IdleState()
}

// SaveState replaces the state file atomically.
func SaveState(paths platform.Paths, state TakeState) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(paths.State, string(body))
}
