package cli

import (
	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/zoom"
)

func addZoomCommands(root *cobra.Command, svc *Engine) {
	root.AddCommand(
		zoomStepCommand("zoom-in", "Zoom in on the pointer during recording.", svc.Zoom.In, 0.25),
		zoomStepCommand("zoom-out", "Zoom out during recording.", svc.Zoom.Out, 0.25),
		&cobra.Command{
			Use:   "zoom-reset",
			Short: "Reset zoom to 1.0x (full frame) during recording.",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				result, err := svc.Zoom.Reset()
				if err != nil {
					return err
				}
				return printResult(result)
			},
		},
		zoomToggleCommand("zoom-toggle", svc.Zoom.Toggle),
		zoomStatusCommand("zoom-status", svc),
		zoomPanCommand("zoom-pan", svc),
	)

	zoomCmd := &cobra.Command{
		Use:   "zoom",
		Short: "Manual zoom controls.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(svc.Zoom.Status(false))
		},
	}
	zoomCmd.AddCommand(
		zoomStepCommand("in", "Zoom in on pointer during recording.", svc.Zoom.In, 0.25),
		zoomStepCommand("out", "Zoom out during recording.", svc.Zoom.Out, 0.25),
		&cobra.Command{
			Use:   "reset",
			Short: "Reset zoom to 1.0x (full frame).",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				result, err := svc.Zoom.Reset()
				if err != nil {
					return err
				}
				return printResult(result)
			},
		},
		zoomToggleCommand("toggle", svc.Zoom.Toggle),
		zoomStatusCommand("status", svc),
		zoomPanCommand("pan", svc),
	)
	root.AddCommand(zoomCmd)
}

func zoomStepCommand(
	name, short string,
	action func(float64) (platform.Result, error),
	fallback float64,
) *cobra.Command {
	cmd := &cobra.Command{
		Use:   name + " [STEP]",
		Short: short,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			step, err := resolvedNumber(cmd, args, "step", fallback)
			if err != nil {
				return err
			}
			result, actionErr := action(step)
			if actionErr != nil {
				return actionErr
			}
			return printResult(result)
		},
	}
	cmd.Flags().Float64P("step", "s", fallback, "Zoom step.")
	return cmd
}

func zoomToggleCommand(name string, action func(float64) (platform.Result, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:   name + " [FACTOR]",
		Short: "Toggle zoom between 1.0x and the configured magnification.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			factor, err := resolvedNumber(cmd, args, "factor", 0)
			if err != nil {
				return err
			}
			result, actionErr := action(factor)
			if actionErr != nil {
				return actionErr
			}
			return printResult(result)
		},
	}
	cmd.Flags().Float64P("factor", "f", 0, "Zoom factor.")
	return cmd
}

func zoomStatusCommand(name string, svc *Engine) *cobra.Command {
	cmd := &cobra.Command{
		Use:   name,
		Short: "Check the current manual zoom level during recording.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			return printResult(svc.Zoom.Status(asJSON))
		},
	}
	cmd.Flags().Bool("json", false, "Print the zoom as JSON.")
	return cmd
}

func zoomPanCommand(name string, svc *Engine) *cobra.Command {
	cmd := &cobra.Command{
		Use:   name + " [DIRECTION]",
		Short: "Pan the zoomed view during recording.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			direction := ""
			if len(args) > 0 {
				direction = args[0]
			}
			step, _ := cmd.Flags().GetFloat64("step")
			fast, _ := cmd.Flags().GetBool("fast")
			hold, _ := cmd.Flags().GetBool("hold")
			stop, _ := cmd.Flags().GetBool("stop")
			result, err := svc.Zoom.Pan(zoom.PanArgs{
				Direction: direction,
				Step:      step,
				Fast:      fast,
				Hold:      hold,
				Stop:      stop,
			})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	cmd.Flags().Float64P("step", "s", 0, "Pan step.")
	cmd.Flags().Bool("fast", false, "Use the larger step, for covering ground quickly.")
	cmd.Flags().Bool("hold", false, "Keep panning until stopped (used by the hold binds).")
	cmd.Flags().Bool("stop", false, "Stop a held pan.")
	return cmd
}

// resolvedNumber prefers the flag, then the positional, then the fallback.
func resolvedNumber(cmd *cobra.Command, args []string, flag string, fallback float64) (float64, error) {
	if cmd.Flags().Changed(flag) {
		return cmd.Flags().GetFloat64(flag)
	}
	value, ok, err := parseOptionalFloat(args)
	if err != nil {
		return 0, err
	}
	if ok {
		return value, nil
	}
	return fallback, nil
}
