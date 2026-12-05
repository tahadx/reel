package cli

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/platform"
)

func addConfigCommand(root *cobra.Command, svc *Engine) {
	configCmd := &cobra.Command{
		Use:   "config",
		Short: "Read or write the settings file.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(configShow(svc))
		},
	}

	configCmd.AddCommand(
		&cobra.Command{
			Use:   "path",
			Short: "Print the settings file path.",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return printResult(configPath(svc))
			},
		},
		&cobra.Command{
			Use:   "show",
			Short: "Print the merged settings.",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return printResult(configShow(svc))
			},
		},
		&cobra.Command{
			Use:   "init",
			Short: "Write the default settings if no file exists.",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return configInit(svc)
			},
		},
		&cobra.Command{
			Use:   "set KEY VALUE",
			Short: "Set one key (the value is parsed as JSON when possible).",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return configSet(svc, args[0], args[1])
			},
		},
		&cobra.Command{
			Use:   "apply [PATCH]",
			Short: "Merge a JSON object into the settings.",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				patch := ""
				if len(args) > 0 {
					patch = args[0]
				}
				return configApply(svc, patch)
			},
		},
	)

	root.AddCommand(configCmd)
}

// configPath is `reel config path`.
func configPath(svc *Engine) platform.Result {
	return platform.Result{Text: svc.Paths.Config}
}

// configShow is `reel config show`: the merged settings as pretty JSON.
func configShow(svc *Engine) platform.Result {
	return platform.Result{JSON: config.LoadSettings(svc.Paths), Pretty: true}
}

// configInit writes the defaults only when no settings file exists.
func configInit(svc *Engine) error {
	if platform.IsRegularFile(svc.Paths.Config) {
		return nil
	}
	return config.SaveSettings(svc.Paths, config.DefaultSettings())
}

// configSet stores one key, parsed as JSON when possible.
func configSet(svc *Engine, key, value string) error {
	return config.SetSettingsKey(svc.Paths, key, parseConfigValue(value))
}

// configApply merges a JSON patch from the argument or standard input.
func configApply(svc *Engine, patch string) error {
	object, err := settingsPatch(patch)
	if err != nil {
		return err
	}
	settings, err := config.ApplySettings(svc.Paths, object)
	if err != nil {
		return err
	}
	return config.SaveSettings(svc.Paths, settings)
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
