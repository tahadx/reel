package config

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/tahadx/reel/internal/platform"
)

// Action names one `reel config` subcommand.
type Action string

const (
	Path  Action = "path"
	Show  Action = "show"
	Init  Action = "init"
	Set   Action = "set"
	Apply Action = "apply"
)

// Args carries the flags for `reel config`.
type Args struct {
	Action Action
	Key    string
	Value  string
	Patch  string
}

// Service reads and writes the settings document for one runtime layout.
type Service struct {
	paths platform.Paths
}

func New(paths platform.Paths) *Service {
	return &Service{paths: paths}
}

// Config runs one `reel config` subcommand.
func (s *Service) Config(args Args) (platform.Result, error) {
	switch args.Action {
	case Path:
		return platform.Result{Text: s.paths.Config}, nil
	case Init:
		if platform.IsRegularFile(s.paths.Config) {
			return platform.Result{}, nil
		}
		return platform.Result{}, SaveSettings(s.paths, DefaultSettings())
	case Apply:
		patch, err := settingsPatch(args.Patch)
		if err != nil {
			return platform.Result{}, err
		}
		settings, err := ApplySettings(s.paths, patch)
		if err != nil {
			return platform.Result{}, err
		}
		return platform.Result{}, SaveSettings(s.paths, settings)
	case Set:
		return platform.Result{}, SetSettingsKey(s.paths, args.Key, parseConfigValue(args.Value))
	case Show:
		return platform.Result{JSON: LoadSettings(s.paths), Pretty: true}, nil
	default:
		return platform.Result{JSON: LoadSettings(s.paths), Pretty: true}, nil
	}
}

// settingsPatch reads a JSON object from the argument or standard input.
func settingsPatch(patch string) (map[string]any, error) {
	if strings.TrimSpace(patch) == "" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, errors.New("cannot read the settings patch")
		}
		patch = string(data)
	}
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(patch))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, errors.New("config apply expects a JSON object")
	}
	object, ok := decoded.(map[string]any)
	if !ok {
		return nil, errors.New("config apply expects a JSON object")
	}
	return object, nil
}

// parseConfigValue reads one `config set` value as JSON when possible.
func parseConfigValue(raw string) any {
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return raw
	}
	return value
}
