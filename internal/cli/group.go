package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// newGroupCommand builds a command that only holds other commands.
// Cobra prints help and succeeds for a group with no RunE, even when the subcommand is mistyped.
func newGroupCommand(use, short string, children ...*cobra.Command) *cobra.Command {
	group := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  noArgs,
		RunE:  showHelp,
	}
	group.AddCommand(children...)
	return group
}

func showHelp(cmd *cobra.Command, _ []string) error {
	if err := cmd.Help(); err != nil {
		return fmt.Errorf("print help: %w", err)
	}
	return nil
}
