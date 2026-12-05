package cli

import (
	"github.com/spf13/cobra"
	"github.com/tahadx/reel/internal/config"
)

func addConfigCommand(root *cobra.Command, svc *Engine) {
	configCmd := &cobra.Command{
		Use:   "config",
		Short: "Read or write the settings file.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Run(config.Args{Action: config.Show})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}

	configCmd.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print the settings file path.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Run(config.Args{Action: config.Path})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	configCmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Print the merged settings.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Run(config.Args{Action: config.Show})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	configCmd.AddCommand(&cobra.Command{
		Use:   "init",
		Short: "Write the default settings if no file exists.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Run(config.Args{Action: config.Init})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	configCmd.AddCommand(&cobra.Command{
		Use:   "set KEY VALUE",
		Short: "Set one key (the value is parsed as JSON when possible).",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Run(config.Args{
				Action: config.Set,
				Key:    args[0],
				Value:  args[1],
			})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	configCmd.AddCommand(&cobra.Command{
		Use:   "apply [PATCH]",
		Short: "Merge a JSON object into the settings.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			patch := ""
			if len(args) > 0 {
				patch = args[0]
			}
			result, err := svc.Config.Run(config.Args{
				Action: config.Apply,
				Patch:  patch,
			})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	root.AddCommand(configCmd)
}
