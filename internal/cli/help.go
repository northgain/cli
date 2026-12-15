package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// Cobra's own help command reports an unknown topic on stdout and succeeds.
func newHelpCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Help about any command",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			target, rest, err := cmd.Root().Find(args)
			if err != nil || len(rest) > 0 {
				return usageError{command: cmd.Root().CommandPath(), err: fmt.Errorf("unknown help topic %q", strings.Join(args, " "))}
			}
			return showHelp(target, nil)
		},
	}
}
