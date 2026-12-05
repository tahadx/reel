package cli

import (
	"errors"

	"github.com/spf13/cobra"
)

func addUpdateCommands(root *cobra.Command, svc *Engine) {
	update := &cobra.Command{
		Use:   "update",
		Short: "Update the installed plugin from its git origin and re-run its installer.",
		Args:  cobra.NoArgs,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			check, _ := cmd.Flags().GetBool("check")
			asJSON, _ := cmd.Flags().GetBool("json")
			force, _ := cmd.Flags().GetBool("force")
			if !check && (asJSON || force) {
				return errors.New("the following required flag was not provided: --check")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			binds, _ := cmd.Flags().GetBool("binds")
			check, _ := cmd.Flags().GetBool("check")
			asJSON, _ := cmd.Flags().GetBool("json")
			force, _ := cmd.Flags().GetBool("force")
			result, err := svc.Update.Update(cmd.Context(), binds, check, asJSON, force)
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	update.Flags().Bool("binds", false, "Add or refresh the optional Hyprland bindings without prompting.")
	update.Flags().Bool("check", false, "Check whether newer commits are available without installing them.")
	update.Flags().Bool("json", false, "Print the check as JSON.")
	update.Flags().Bool("force", false, "Ignore the cached result and contact the remote now.")

	swapMain := &cobra.Command{
		Use:   "swap-main",
		Short: "Switch a development install back to origin/main.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			yes, _ := cmd.Flags().GetBool("yes")
			binds, _ := cmd.Flags().GetBool("binds")
			result, err := svc.Update.SwapMain(cmd.Context(), yes, binds)
			if err != nil {
				return err
			}
			return printResult(result)
		},
	}
	swapMain.Flags().Bool("yes", false, "Switch without prompting.")
	swapMain.Flags().Bool("binds", false, "Add or refresh the optional Hyprland bindings without prompting.")

	root.AddCommand(update, swapMain)
}
