package cli

import (
	"github.com/spf13/cobra"
)

func addConfigCommand(root *cobra.Command, svc *Engine) {
	config := &cobra.Command{
		Use:   "config",
		Short: "Read or write the settings file.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Config(ConfigArgs{Action: ConfigShow})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}

	config.AddCommand(&cobra.Command{
		Use:   "path",
		Short: "Print the settings file path.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Config(ConfigArgs{Action: ConfigPath})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	config.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Print the merged settings.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Config(ConfigArgs{Action: ConfigShow})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	config.AddCommand(&cobra.Command{
		Use:   "init",
		Short: "Write the default settings if no file exists.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Config(ConfigArgs{Action: ConfigInit})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	config.AddCommand(&cobra.Command{
		Use:   "set KEY VALUE",
		Short: "Set one key (the value is parsed as JSON when possible).",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := svc.Config.Config(ConfigArgs{
				Action: ConfigSet,
				Key:    args[0],
				Value:  args[1],
			})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	config.AddCommand(&cobra.Command{
		Use:   "apply [PATCH]",
		Short: "Merge a JSON object into the settings.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			patch := ""
			if len(args) > 0 {
				patch = args[0]
			}
			result, err := svc.Config.Config(ConfigArgs{
				Action: ConfigApply,
				Patch:  patch,
			})
			if err != nil {
				return err
			}
			return printResult(result)
		},
	})

	root.AddCommand(config)
}
