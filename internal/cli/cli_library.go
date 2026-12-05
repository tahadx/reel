package cli

import (
	"strconv"

	"github.com/spf13/cobra"
)

func addLibraryCommands(root *cobra.Command, svc *Engine) {
	status := &cobra.Command{
		Use:   "status",
		Short: "Print the current state.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			return printResult(svc.Status.Current(asJSON))
		},
	}
	status.Flags().Bool("json", false, "Print the state as JSON.")
	root.AddCommand(status)

	recent := &cobra.Command{
		Use:   "recent",
		Short: "List recent takes in the output folder.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			limit, _ := cmd.Flags().GetInt("limit")
			return printResult(svc.History.Recent(asJSON, limit))
		},
	}
	recent.Flags().Bool("json", false, "Print the takes as JSON.")
	recent.Flags().Int("limit", 8, "Maximum takes to list.")
	root.AddCommand(recent)

	audioDevices := &cobra.Command{
		Use:   "audio-devices",
		Short: "List audio capture devices available to the active recorder.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			return printResult(svc.Doctor.AudioDevices(asJSON))
		},
	}
	audioDevices.Flags().Bool("json", false, "Print the devices as JSON.")
	root.AddCommand(audioDevices)

	trash := &cobra.Command{
		Use:   "trash FILE",
		Short: "Move a take to the trash.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.History.Trash(args[0])
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	root.AddCommand(trash)

	thumbnails := &cobra.Command{
		Use:   "thumbnails",
		Short: "Generate missing thumbnails for recent takes.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			limit, _ := cmd.Flags().GetInt("limit")
			return printResult(svc.History.Thumbnails(cmd.Context(), limit))
		},
	}
	thumbnails.Flags().Int("limit", 20, "Maximum takes to scan.")
	root.AddCommand(thumbnails)

	rename := &cobra.Command{
		Use:   "rename FILE NAME",
		Short: "Rename a take on disk, keeping its preview and sidecars together.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.History.Rename(args[0], args[1])
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	rename.Flags().SetInterspersed(false)
	root.AddCommand(rename)

	preview := &cobra.Command{
		Use:   "preview",
		Short: "Capture a still of the next take's framing for the panel.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			noteOnly, _ := cmd.Flags().GetBool("note-only")
			result, err := svc.Recorder.Preview(asJSON, noteOnly)
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	preview.Flags().Bool("json", false, "Print the preview as JSON.")
	preview.Flags().Bool("note-only", false, "Resolve the target and note without taking a new still.")
	root.AddCommand(preview)

	webcams := &cobra.Command{
		Use:   "webcams",
		Short: "List the cameras available for the webcam corner.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, _ := cmd.Flags().GetBool("json")
			return printResult(svc.Webcam.Webcams(asJSON))
		},
	}
	webcams.Flags().Bool("json", false, "Print the cameras as JSON.")
	root.AddCommand(webcams)

	output := &cobra.Command{
		Use:   "output",
		Short: "Print the recordings folder.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(svc.Doctor.Output())
		},
	}
	root.AddCommand(output)

	doctor := &cobra.Command{
		Use:   "doctor",
		Short: "Check the tools Reel needs.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return printResult(svc.Doctor.Doctor())
		},
	}
	root.AddCommand(doctor)
}

// parseOptionalFloat reads a positional number when present.
func parseOptionalFloat(args []string) (float64, bool, error) {
	if len(args) == 0 {
		return 0, false, nil
	}
	value, err := strconv.ParseFloat(args[0], 64)
	if err != nil {
		return 0, false, err
	}
	return value, true, nil
}
