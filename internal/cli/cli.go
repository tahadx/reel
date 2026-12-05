// Package cli is Reel's command-line adapter: it builds the Cobra tree, maps
// flags to slice request types, and renders results. Process wiring lives in
// cmd/reel.
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/config"
	"github.com/tahadx/reel/internal/export"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/recorder"
	"github.com/tahadx/reel/internal/zoom"
)

// The CLI speaks in the slices' request and result types. Keeping the aliases
// here lets the command files stay independent of the slice package paths.
type (
	Result = platform.Result

	ConfigAction = config.Action
	ConfigArgs   = config.Args

	StartArgs     = recorder.StartArgs
	ExportArgs    = export.ExportArgs
	ExportJobArgs = export.ExportJobArgs
	RenderArgs    = export.RenderArgs
	FinalizeArgs  = export.FinalizeArgs
	ZoomPanArgs   = zoom.ZoomPanArgs
)

const (
	ConfigPath  = config.Path
	ConfigShow  = config.Show
	ConfigInit  = config.Init
	ConfigSet   = config.Set
	ConfigApply = config.Apply
)

// NewRootCmd builds the command tree bound to the wired engine.
func NewRootCmd(svc *Engine, version string) *cobra.Command {
	root := &cobra.Command{
		Use:           "reel",
		Short:         "Reel — screen recorder for Omarchy.",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(svc.Status.Status(false))
		},
	}
	root.SetVersionTemplate("{{.Name}} {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetHelpCommand(&cobra.Command{Use: "__no_help", Hidden: true})

	addTakeCommands(root, svc)
	addLibraryCommands(root, svc)
	addConfigCommand(root, svc)
	addRenderCommands(root, svc)
	addExportCommands(root, svc)
	addZoomCommands(root, svc)
	addUpdateCommands(root, svc)
	return root
}

func printResult(result Result) error {
	return writeResult(os.Stdout, result)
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
	return printResult(Result{Text: path})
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
