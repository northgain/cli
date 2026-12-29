package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/ng"
)

func newVersionCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version of ng",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), ng.VersionLine(version)); err != nil {
				return fmt.Errorf("print version: %w", err)
			}
			return nil
		},
	}
}
