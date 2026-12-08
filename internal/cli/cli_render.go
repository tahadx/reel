package cli

import (
	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/export"
)

func addRenderCommands(root *cobra.Command, svc *Engine) {
	renderTake := &cobra.Command{
		Use:   "render",
		Short: "Render a take again from its project file.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireFlag(cmd, "project"); err != nil {
				return err
			}
			project, _ := cmd.Flags().GetString("project")
			output, _ := cmd.Flags().GetString("output")
			result, err := svc.Export.Render(cmd.Context(), export.RenderArgs{Project: project, Output: output})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	renderTake.Flags().String("project", "", "Project file written next to the take.")
	renderTake.Flags().String("output", "", "Output path. Defaults to <take-stem>.rendered.<ext>.")

	finalize := &cobra.Command{
		Use:    "__finalize",
		Short:  "Internal child process that owns the save pass.",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			file, _ := cmd.Flags().GetString("file")
			output, _ := cmd.Flags().GetString("output")
			preview, _ := cmd.Flags().GetString("preview")
			trimStart, _ := cmd.Flags().GetFloat64("trim-start")
			startedAt, _ := cmd.Flags().GetInt64("started-at")
			target, _ := cmd.Flags().GetString("target")
			targetKind, _ := cmd.Flags().GetString("target-kind")
			targetLabel, _ := cmd.Flags().GetString("target-label")
			noise, _ := cmd.Flags().GetBool("noise-cancellation")
			project, _ := cmd.Flags().GetString("project")
			telemetry, _ := cmd.Flags().GetString("telemetry")
			job, _ := cmd.Flags().GetString("job")
			autoZoom, _ := cmd.Flags().GetBool("auto-zoom")
			autoZoomDepth, _ := cmd.Flags().GetFloat64("auto-zoom-depth")
			clickEffects, _ := cmd.Flags().GetString("click-effects")
			notification, _ := cmd.Flags().GetString("notification")
			noTelemetry, _ := cmd.Flags().GetBool("no-telemetry")
			return svc.Export.Finalize(cmd.Context(), export.FinalizeArgs{
				File:              file,
				Output:            output,
				TrimStart:         trimStart,
				Preview:           preview,
				StartedAt:         startedAt,
				Target:            target,
				TargetKind:        targetKind,
				TargetLabel:       targetLabel,
				NoiseCancellation: noise,
				Project:           project,
				Telemetry:         telemetry,
				Job:               job,
				AutoZoom:          autoZoom,
				AutoZoomDepth:     autoZoomDepth,
				ClickEffects:      clickEffects,
				Notification:      notification,
				NoTelemetry:       noTelemetry,
			})
		},
	}
	flags := finalize.Flags()
	flags.String("file", "", "Raw take to finalize.")
	flags.String("output", "", "Final path for the trimmed take.")
	flags.Float64("trim-start", 0, "Seconds to trim from the start.")
	flags.String("preview", "", "Existing preview path.")
	flags.Int64("started-at", 0, "Recording start time.")
	flags.String("target", "", "Capture target.")
	flags.String("target-kind", "", "Capture target kind.")
	flags.String("target-label", "", "Capture target label.")
	flags.Bool("noise-cancellation", false, "Apply microphone noise reduction.")
	flags.String("project", "", "Use a project contract for this save.")
	flags.String("telemetry", "", "Pointer telemetry for this take.")
	flags.String("job", "", "Runtime save job this process owns.")
	flags.Bool("auto-zoom", false, "Auto zoom this take was recorded with.")
	flags.Float64("auto-zoom-depth", 0, "Auto zoom depth for this take.")
	flags.String("click-effects", "", "Click effect this take was recorded with.")
	flags.String("notification", "", "Title for the saved-take notification.")
	flags.Bool("no-telemetry", false, "Do not attach the live session's telemetry to this save.")

	root.AddCommand(renderTake, finalize)
}
