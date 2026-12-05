package cli

import (
	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/export"
)

func addExportCommands(root *cobra.Command, svc *Engine) {
	exportCmd := &cobra.Command{
		Use:   "export [TAKE]",
		Short: "Export a take at a share preset, on a themed canvas.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireFlag(cmd, "preset"); err != nil {
				return err
			}
			take := ""
			if len(args) > 0 {
				take = args[0]
			}
			project, _ := cmd.Flags().GetString("project")
			preset, _ := cmd.Flags().GetString("preset")
			output, _ := cmd.Flags().GetString("output")
			asJSON, _ := cmd.Flags().GetBool("json")
			detach, _ := cmd.Flags().GetBool("detach")
			replace, _ := cmd.Flags().GetBool("replace")
			result, err := svc.Export.Run(cmd.Context(), export.Args{
				Take:    take,
				Project: project,
				Preset:  preset,
				Output:  output,
				JSON:    asJSON,
				Detach:  detach,
				Replace: replace,
			})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	flags := exportCmd.Flags()
	flags.String("project", "", "Project file to export from instead of a take.")
	flags.String("preset", "", "Share preset: vertical, square, portrait, mp4, mkv, or gif.")
	flags.String("output", "", "Output path. Defaults to <take-stem>.<preset>.<ext>.")
	flags.Bool("json", false, "Print the result as JSON.")
	flags.Bool("detach", false, "Start the export as a detached job and return immediately.")
	flags.Bool("replace", false, "Replace an existing export variant at the output path.")

	exportJob := &cobra.Command{
		Use:    "__export",
		Short:  "Internal: render one detached export job.",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			source, _ := cmd.Flags().GetString("source")
			project, _ := cmd.Flags().GetString("project")
			preset, _ := cmd.Flags().GetString("preset")
			output, _ := cmd.Flags().GetString("output")
			job, _ := cmd.Flags().GetString("job")
			replace, _ := cmd.Flags().GetBool("replace")
			return svc.Export.RunJob(cmd.Context(), export.JobArgs{
				Source:  source,
				Project: project,
				Preset:  preset,
				Output:  output,
				Job:     job,
				Replace: replace,
			})
		},
	}
	jobFlags := exportJob.Flags()
	jobFlags.String("source", "", "The take or raw source to export.")
	jobFlags.String("project", "", "The sidecar project, when one exists.")
	jobFlags.String("preset", "", "Share preset.")
	jobFlags.String("output", "", "Output path.")
	jobFlags.String("job", "", "The job record the panel watches.")
	jobFlags.Bool("replace", false, "Replace an existing export variant.")

	root.AddCommand(exportCmd, exportJob)
}
