package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/tahadx/reel/internal/platform"
)

// maxConfigBytes bounds the settings file. A larger file is corrupt or planted;
// it is ignored rather than turned into the shell's status output.
const maxConfigBytes = 256 * 1024

// SaveZoomKey is the panel's save-pass zoom key. It is deliberately not
// "autoZoom": the retired live-zoom build used that name.
const SaveZoomKey = "zoomOnClicks"

// Settings is the user's settings document. Unknown keys are preserved so a
// hand-edited or newer file survives a load and save.
type Settings struct {
	DesktopAudio      bool    `json:"desktopAudio"`
	MicrophoneAudio   bool    `json:"microphoneAudio"`
	NoiseCancellation bool    `json:"noiseCancellation"`
	DesktopDevice     string  `json:"desktopDevice"`
	MicrophoneDevice  string  `json:"microphoneDevice"`
	Cursor            bool    `json:"cursor"`
	Webcam            string  `json:"webcam"`
	Countdown         int64   `json:"countdown"`
	FPS               int64   `json:"fps"`
	Quality           string  `json:"quality"`
	Codec             string  `json:"codec"`
	Resolution        string  `json:"resolution"`
	Container         string  `json:"container"`
	OutputDir         string  `json:"outputDir"`
	FilenamePrefix    string  `json:"filenamePrefix"`
	WebcamDevice      string  `json:"webcamDevice"`
	Notifications     bool    `json:"notifications"`
	ManualZoom        bool    `json:"manualZoom"`
	ZoomMax           float64 `json:"zoomMax"`
	FollowPointer     bool    `json:"zoomFollow"`
	PanStep           int64   `json:"panStep"`
	AutoZoom          bool    `json:"autoZoom"`
	AutoZoomDepth     float64 `json:"autoZoomDepth"`
	ClickEffects      string  `json:"clickEffects"`
	ShowShortcuts     bool    `json:"showShortcuts"`
	ReplayBuffer      bool    `json:"replayBuffer"`
	ReplayLength      string  `json:"replayLength"`
	ReplaySeconds     int64   `json:"replaySeconds"`
	ReplayStorage     string  `json:"replayStorage"`
	ReplayFPS         int64   `json:"replayFps"`

	// ZoomOnClicks is the panel's save-pass key. It is a pointer so an
	// unset key falls back to the legacy autoZoom field.
	ZoomOnClicks *bool `json:"zoomOnClicks,omitempty"`

	Extra map[string]any `json:"-"`
}

// DefaultSettings is the settings object a fresh install starts from.
func DefaultSettings() Settings {
	// Omarchy's own screen recording is silent unless audio is asked for;
	// Reel starts from the same place so a fresh install matches it.
	return Settings{
		DesktopAudio:    false,
		MicrophoneAudio: false,
		Cursor:          true,
		Webcam:          "off",
		Countdown:       0,
		FPS:             60,
		Quality:         "very_high",
		Codec:           "auto",
		Resolution:      "0x0",
		Container:       "mp4",
		ManualZoom:      true,
		ZoomMax:         2,
		FollowPointer:   true,
		PanStep:         60,
		AutoZoom:        false,
		AutoZoomDepth:   2,
		ClickEffects:    "off",
		ShowShortcuts:   false,
		ReplayLength:    "30",
		ReplaySeconds:   30,
		ReplayStorage:   "ram",
		ReplayFPS:       0,
	}
}

// LoadSettings reads the settings file. A missing or malformed file yields the
// defaults, because a recorder must still start on a damaged config.
func LoadSettings(paths platform.Paths) Settings {
	text, ok := platform.ReadBounded(paths.Config, maxConfigBytes)
	if !ok {
		return DefaultSettings()
	}
	settings := DefaultSettings()
	if err := settings.decode(text); err != nil {
		return DefaultSettings()
	}
	return settings
}

func SaveSettings(paths platform.Paths, settings Settings) error {
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteAtomic(paths.Config, string(body))
}

// ApplySettings overlays a JSON object onto the stored settings. Unknown keys
// in either document are kept.
func ApplySettings(paths platform.Paths, patch map[string]any) (Settings, error) {
	base, err := json.Marshal(LoadSettings(paths))
	if err != nil {
		return Settings{}, err
	}
	var document map[string]any
	if err := json.Unmarshal(base, &document); err != nil {
		return Settings{}, err
	}
	for key, value := range patch {
		document[key] = value
	}
	merged, err := json.Marshal(document)
	if err != nil {
		return Settings{}, err
	}
	settings := DefaultSettings()
	if err := settings.decode(merged); err != nil {
		return Settings{}, err
	}
	return settings, nil
}

// SetSettingsKey stores one key as a JSON value, keeping the rest of the file.
func SetSettingsKey(paths platform.Paths, key string, value any) error {
	settings, err := ApplySettings(paths, map[string]any{key: value})
	if err != nil {
		return err
	}
	return SaveSettings(paths, settings)
}

// decode unmarshals a settings document over the defaults. Scalar values the
// shell may have written as text are coerced to the field's type first, so a
// hand-edited file keeps working.
func (s *Settings) decode(data []byte) error {
	coerced, err := coerceSettings(data)
	if err != nil {
		return err
	}
	type plain Settings
	if err := json.Unmarshal(coerced, (*plain)(s)); err != nil {
		return err
	}
	s.Extra = platform.UnknownFields(data, Settings{})
	return nil
}

// MarshalJSON merges the settings' unknown fields back in.
func (s Settings) MarshalJSON() ([]byte, error) {
	type plain Settings
	return platform.MarshalExtra(plain(s), s.Extra)
}

// UnmarshalJSON reads a settings document over the defaults.
func (s *Settings) UnmarshalJSON(data []byte) error {
	*s = DefaultSettings()
	return s.decode(data)
}

// RecordingsDir is the configured recordings folder.
func (s Settings) RecordingsDir() string {
	return platform.ResolveOutputDir(s.OutputDir)
}

// NotificationsOn reports whether the user asked for desktop notifications.
func (s Settings) NotificationsOn() bool {
	return s.Notifications
}

// AutoZoomOn is the take's save-pass zoom choice. zoomOnClicks is the panel's
// key; autoZoom is read only for a file with no trace of the retired build.
func (s Settings) AutoZoomOn() bool {
	if s.ZoomOnClicks != nil {
		return *s.ZoomOnClicks
	}
	for _, key := range []string{"autoZoomMode", "autoZoomIdle", "autoZoomMax", "focusAutoZoom"} {
		if _, ok := s.Extra[key]; ok {
			return false
		}
	}
	return s.AutoZoom
}

// AutoZoomDepthValue is the save-pass zoom depth. Only the contract depths are
// accepted; anything else falls back to 2x.
func (s Settings) AutoZoomDepthValue() float64 {
	depth := s.AutoZoomDepth
	if depth == 1.5 || depth == 2 || depth == 2.5 {
		return depth
	}
	return 2
}

// ManualZoomMax is the manual zoom ceiling, clamped to the 1.1x–4x scale.
func (s Settings) ManualZoomMax() float64 {
	if s.ZoomMax < 1.1 {
		return 1.1
	}
	if s.ZoomMax > 4 {
		return 4
	}
	return s.ZoomMax
}

// ClickEffect is the click effect burned into a take.
func (s Settings) ClickEffect() string {
	return NormalizeClickEffect(s.ClickEffects)
}

// normalizeClickEffect keeps the two effects the renderer knows.
func NormalizeClickEffect(value string) string {
	effect := strings.ToLower(strings.TrimSpace(value))
	if effect == "ripple" || effect == "halo" {
		return effect
	}
	return "off"
}

// EffectiveDesktopDevice is the desktop-audio source, defaulting to the
// monitor source.
func (s Settings) EffectiveDesktopDevice() string {
	if s.DesktopDevice == "" {
		return "default_output"
	}
	return s.DesktopDevice
}

// EffectiveMicrophoneDevice is the microphone source, defaulting to the
// default input.
func (s Settings) EffectiveMicrophoneDevice() string {
	if s.MicrophoneDevice == "" {
		return "default_input"
	}
	return s.MicrophoneDevice
}

// ReplayLengthSeconds is the rolling window the buffer keeps. The panel stores
// a preset word or "custom"; the custom value is clamped to the range
// gpu-screen-recorder accepts while staying useful for a desktop buffer.
func (s Settings) ReplayLengthSeconds() int64 {
	switch strings.ToLower(strings.TrimSpace(s.ReplayLength)) {
	case "15":
		return 15
	case "60":
		return 60
	case "120":
		return 120
	case "300":
		return 300
	case "custom":
		return clampReplaySeconds(s.ReplaySeconds)
	default:
		return 30
	}
}

// clampReplaySeconds keeps a hand-edited custom value inside the range Reel
// advertises. gpu-screen-recorder itself accepts 2–86400 seconds.
func clampReplaySeconds(seconds int64) int64 {
	if seconds < 2 {
		return 2
	}
	if seconds > 3600 {
		return 3600
	}
	return seconds
}

// ReplayStorageValue is the buffer's storage backend.
func (s Settings) ReplayStorageValue() string {
	if strings.ToLower(strings.TrimSpace(s.ReplayStorage)) == "disk" {
		return "disk"
	}
	return "ram"
}

// RecordingFrames is the take frame rate the rest of the engine records at.
// The panel only offers 30, 60, and 120; a hand-edited value outside that set
// falls back to the default rather than reaching an encoder.
func (s Settings) RecordingFrames() int64 {
	switch s.FPS {
	case 30, 60, 120:
		return s.FPS
	default:
		return 60
	}
}

// ReplayFrames is the buffer's resolved frame rate. Zero is the default and
// follows the recording frame rate; the rolling buffer is not a separate
// capture, so it should not diverge from the user's choice unless they pin it.
// An unsupported value is an error rather than a silent rewrite of the user's
// setting.
func (s Settings) ReplayFrames() (int64, error) {
	switch s.ReplayFPS {
	case 0:
		return s.RecordingFrames(), nil
	case 30, 60, 120:
		return s.ReplayFPS, nil
	default:
		return 0, fmt.Errorf(
			"Buffer frame rate %d is not supported; choose default, 30, 60, or 120 fps.",
			s.ReplayFPS,
		)
	}
}

// ReplayEnabled reports whether the buffer should be armed when Reel's service
// starts.
func (s Settings) ReplayEnabled() bool {
	return s.ReplayBuffer
}

// scalarKind is the JSON type a settings field expects.
type scalarKind int

const (
	kindString scalarKind = iota
	kindBool
	kindInt
	kindFloat
)

// settingsKinds keeps the tolerant decoding table in one place. It only needs
// the keys whose JSON type a shell or hand edit may spell as text.
var settingsKinds = map[string]scalarKind{
	"desktopAudio":      kindBool,
	"microphoneAudio":   kindBool,
	"noiseCancellation": kindBool,
	"cursor":            kindBool,
	"notifications":     kindBool,
	"manualZoom":        kindBool,
	"autoZoom":          kindBool,
	"showShortcuts":     kindBool,
	"zoomOnClicks":      kindBool,
	"countdown":         kindInt,
	"fps":               kindInt,
	"panStep":           kindInt,
	"zoomMax":           kindFloat,
	"autoZoomDepth":     kindFloat,
	"quality":           kindString,
	"codec":             kindString,
	"resolution":        kindString,
	"container":         kindString,
	"outputDir":         kindString,
	"filenamePrefix":    kindString,
	"webcam":            kindString,
	"webcamDevice":      kindString,
	"desktopDevice":     kindString,
	"microphoneDevice":  kindString,
	"manualZoomMode":    kindString,
	"zoomFollow":        kindBool,
	"clickEffects":      kindString,
	"replayBuffer":      kindBool,
	"replayLength":      kindString,
	"replaySeconds":     kindInt,
	"replayStorage":     kindString,
	"replayFps":         kindInt,
}

// coerceSettings rewrites scalar values the shell may have written as text into
// the type the field expects.
func coerceSettings(data []byte) ([]byte, error) {
	var document map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	for key, kind := range settingsKinds {
		raw, ok := document[key]
		if !ok {
			continue
		}
		if coerced, ok := coerceScalar(raw, kind); ok {
			document[key] = coerced
		}
	}
	return json.Marshal(document)
}

func coerceScalar(raw json.RawMessage, kind scalarKind) (json.RawMessage, bool) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	switch kind {
	case kindBool:
		if on, ok := platform.ParseSwitch(value); ok {
			return json.RawMessage(strconv.FormatBool(on)), true
		}
	case kindInt:
		if number, ok := platform.ParseNumber(value); ok {
			return json.RawMessage(strconv.FormatInt(int64(number), 10)), true
		}
	case kindFloat:
		if number, ok := platform.ParseNumber(value); ok {
			return json.RawMessage(strconv.FormatFloat(number, 'f', -1, 64)), true
		}
	case kindString:
		switch typed := value.(type) {
		case string:
			return raw, true
		case bool:
			return json.RawMessage(strconv.Quote(strconv.FormatBool(typed))), true
		case json.Number:
			return json.RawMessage(strconv.Quote(typed.String())), true
		}
	}
	return nil, false
}
