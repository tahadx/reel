package state

import (
	"encoding/json"

	"github.com/tahadx/reel/internal/platform"
)

// LastTake is the record of the most recently saved take. The panel's hero and
// the save notification both name it, and a rename keeps it pointing at the
// current file.
type LastTake struct {
	Path        string             `json:"path"`
	Preview     string             `json:"preview,omitempty"`
	Target      string             `json:"target,omitempty"`
	TargetKind  string             `json:"targetKind,omitempty"`
	TargetLabel string             `json:"targetLabel,omitempty"`
	Duration    platform.JSONFloat `json:"duration"`
	Size        int64              `json:"size"`
	Telemetry   bool               `json:"telemetry"`
	Untrimmed   bool               `json:"untrimmed"`
	StartedAt   int64              `json:"startedAt,omitempty"`
	FinishedAt  int64              `json:"finishedAt,omitempty"`
	Error       string             `json:"error,omitempty"`
	Extra       map[string]any     `json:"-"`
}

// MarshalJSON merges the record's unknown fields back in.
func (t LastTake) MarshalJSON() ([]byte, error) {
	type plain LastTake
	return platform.MarshalExtra(plain(t), t.Extra)
}

// UnmarshalJSON keeps fields this build does not know about.
func (t *LastTake) UnmarshalJSON(data []byte) error {
	type plain LastTake
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*t = LastTake(decoded)
	t.Extra = platform.UnknownFields(data, LastTake{})
	return nil
}

// LoadLast reads the last-take record.
func LoadLast(paths platform.Paths) (LastTake, bool) {
	text, ok := platform.ReadBounded(paths.Last, maxStateBytes)
	if !ok {
		return LastTake{}, false
	}
	var last LastTake
	if err := json.Unmarshal(text, &last); err != nil {
		return LastTake{}, false
	}
	return last, true
}

// SaveLast replaces the last-take record atomically.
func SaveLast(paths platform.Paths, last LastTake) error {
	body, err := json.Marshal(last)
	if err != nil {
		return err
	}
	return platform.WriteAtomic(paths.Last, string(body))
}
