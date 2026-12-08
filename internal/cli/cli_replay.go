package cli

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/recorder"
)

// addReplayCommands is the rolling replay buffer. The panel drives it through
// start, stop, and save; ensure is the login path that honors the stored
// setting.
func addReplayCommands(root *cobra.Command, svc *Engine) {
	replay := &cobra.Command{
		Use:   "replay",
		Short: "Keep a rolling replay buffer and save the last few seconds.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(svc.Replay.Status(false))
		},
	}

	start := &cobra.Command{
		Use:   "start",
		Short: "Arm the replay buffer, restarting it when its options changed.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := svc.Replay.Start(cmd.Context(), replayArgs(cmd))
			return err
		},
	}
	start.Flags().String("target", "", "Monitor to buffer: focused or monitor:NAME.")
	start.Flags().Int64("seconds", 0, "Buffer length in seconds.")
	start.Flags().String("storage", "", "Buffer storage: ram or disk.")
	start.Flags().Int64("fps", 0, "Buffer frame rate: default, 30, 60, or 120 (0 follows the recording frame rate).")
	start.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if !cmd.Flags().Changed("fps") {
			return nil
		}
		fps, _ := cmd.Flags().GetInt64("fps")
		switch fps {
		case 0, 30, 60, 120:
			return nil
		}
		return fmt.Errorf("--fps must be 0 (default), 30, 60, or 120")
	}

	stop := &cobra.Command{
		Use:   "stop",
		Short: "Stop the replay buffer without saving it.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return svc.Replay.Stop()
		},
	}

	save := &cobra.Command{
		Use:   "save",
		Short: "Save the whole buffer as a take.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := svc.Replay.Save(cmd.Context())
			return startResult(path, err)
		},
	}

	status := &cobra.Command{
		Use:   "status",
		Short: "Print the replay buffer state.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			return printResult(svc.Replay.Status(asJSON))
		},
	}
	status.Flags().Bool("json", false, "Print the state as JSON.")

	ensure := &cobra.Command{
		Use:   "ensure",
		Short: "Arm the buffer when the stored setting asks for it.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return svc.Replay.Ensure(cmd.Context())
		},
	}

	replay.AddCommand(start, stop, save, status, ensure)
	root.AddCommand(replay)
}

func replayArgs(cmd *cobra.Command) recorder.ReplayArgs {
	args := recorder.ReplayArgs{Target: optionalString(cmd, "target")}
	if cmd.Flags().Changed("seconds") {
		seconds, _ := cmd.Flags().GetInt64("seconds")
		args.Seconds = &seconds
	}
	args.Storage = optionalString(cmd, "storage")
	if cmd.Flags().Changed("fps") {
		fps, _ := cmd.Flags().GetInt64("fps")
		args.FPS = &fps
	}
	return args
}
