// Package cli is Reel's command-line adapter: it builds the Cobra tree, maps
// flags to slice request types, and renders results. Process wiring lives in
// cmd/reel.
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/doctor"
	"github.com/tahadx/reel/internal/export"
	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/recorder"
	"github.com/tahadx/reel/internal/status"
	"github.com/tahadx/reel/internal/update"
	"github.com/tahadx/reel/internal/webcam"
	"github.com/tahadx/reel/internal/zoom"
)

// Engine is the set of feature slices the command tree drives. main wires it,
// so every dependency is explicit at the process entry point.
type Engine struct {
	Paths    platform.Paths
	Doctor   *doctor.Service
	Export   *export.Service
	History  *history.Service
	Recorder *recorder.Service
	Replay   *recorder.ReplayService
	Status   *status.Service
	Update   *update.Service
	Webcam   *webcam.Service
	Zoom     *zoom.Service
}

// NewRootCmd builds the command tree bound to the wired engine.
func NewRootCmd(svc *Engine, version string) *cobra.Command {
	root := &cobra.Command{
		Use:           "reel",
		Short:         "Reel — screen recorder for Omarchy.",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(svc.Status.Current(false))
		},
	}
	root.SetVersionTemplate("{{.Name}} {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetHelpCommand(&cobra.Command{Use: "__no_help", Hidden: true})

	addTakeCommands(root, svc)
	addReplayCommands(root, svc)
	addLibraryCommands(root, svc)
	addConfigCommand(root, svc)
	addRenderCommands(root, svc)
	addExportCommands(root, svc)
	addZoomCommands(root, svc)
	addUpdateCommands(root, svc)
	return root
}

func printResult(result platform.Result) error {
	return result.Render(os.Stdout)
}

// startResult renders the take path the engine started, if any. A cancelled
// picker is a clean exit, not a failure.
func startResult(path string, err error) error {
	if err != nil {
		return err
	}
	if path == "" {
		return nil
	}
	return printResult(platform.Result{Text: path})
}

// optionalString returns a pointer only when the flag was set.
func optionalString(cmd *cobra.Command, name string) *string {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	value, _ := cmd.Flags().GetString(name)
	return &value
}

// optionalFloat is the float form of optionalString.
func optionalFloat(cmd *cobra.Command, name string) *float64 {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	value, _ := cmd.Flags().GetFloat64(name)
	return &value
}

// stringAlias reads the first flag that was set, so both spellings keep working.
func stringAlias(cmd *cobra.Command, names ...string) *string {
	for _, name := range names {
		if cmd.Flags().Changed(name) {
			value, _ := cmd.Flags().GetString(name)
			return &value
		}
	}
	return nil
}

func requireFlag(cmd *cobra.Command, name string) error {
	if !cmd.Flags().Changed(name) {
		return fmt.Errorf("required flag(s) %q not set", name)
	}
	return nil
}
