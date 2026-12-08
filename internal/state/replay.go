package state

import (
	"encoding/json"

	"github.com/tahadx/reel/internal/platform"
)

// ReplayState is the rolling buffer's runtime record. It lives beside the take
// state so `reel status` and the panel can report an armed buffer without
// owning the encoder.
type ReplayState struct {
	Armed       bool           `json:"armed"`
	PID         int            `json:"pid,omitempty"`
	Seconds     int64          `json:"seconds,omitempty"`
	Storage     string         `json:"storage,omitempty"`
	FPS         int64          `json:"fps,omitempty"`
	Target      string         `json:"target,omitempty"`
	TargetKind  string         `json:"targetKind,omitempty"`
	TargetLabel string         `json:"targetLabel,omitempty"`
	StartedAt   int64          `json:"startedAt,omitempty"`
	Signature   string         `json:"signature,omitempty"`
	LastSaved   string         `json:"lastSaved,omitempty"`
	Error       string         `json:"error,omitempty"`
	Extra       map[string]any `json:"-"`
}

// MarshalJSON merges the record's unknown fields back in.
func (r ReplayState) MarshalJSON() ([]byte, error) {
	type plain ReplayState
	return platform.MarshalExtra(plain(r), r.Extra)
}

// UnmarshalJSON keeps fields this build does not know about.
func (r *ReplayState) UnmarshalJSON(data []byte) error {
	type plain ReplayState
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*r = ReplayState(decoded)
	r.Extra = platform.UnknownFields(data, ReplayState{})
	return nil
}

// LoadReplay reads the replay record.
func LoadReplay(paths platform.Paths) (ReplayState, bool) {
	text, ok := platform.ReadBounded(paths.ReplayState, maxStateBytes)
	if !ok {
		return ReplayState{}, false
	}
	var replay ReplayState
	if err := json.Unmarshal(text, &replay); err != nil {
		return ReplayState{}, false
	}
	return replay, true
}

// SaveReplay replaces the replay record atomically.
func SaveReplay(paths platform.Paths, replay ReplayState) error {
	body, err := json.Marshal(replay)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(paths.ReplayState, string(body))
}

// ReconcileReplay releases a record whose encoder is no longer running, so a
// dead buffer cannot keep looking armed. The record is kept with an error
// instead of deleted, so the panel can still explain what happened.
func ReconcileReplay(paths platform.Paths) ReplayState {
	replay, ok := LoadReplay(paths)
	if !ok || !replay.Armed {
		return replay
	}
	if replay.PID > 0 && platform.Alive(replay.PID) {
		return replay
	}
	replay.Armed = false
	replay.PID = 0
	if replay.Error == "" {
		replay.Error = "The replay buffer stopped unexpectedly."
	}
	_ = SaveReplay(paths, replay)
	platform.RemoveQuiet(paths.ReplaySocket)
	platform.RemoveQuiet(paths.ReplayPID)
	return replay
}

// ClearReplay removes the replay record.
func ClearReplay(paths platform.Paths) {
	platform.RemoveQuiet(paths.ReplayState)
	platform.RemoveQuiet(paths.ReplayPID)
	platform.RemoveQuiet(paths.ReplaySocket)
}
