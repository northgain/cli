package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newHarnessLoginCommand(login setup.Login, color bool, terminal *os.File) *cobra.Command {
	return &cobra.Command{
		Use:   "login <harness> [provider]",
		Short: "Log in to a harness, or log in again",
		Long: "Log in to one provider of an added harness, or log in again.\n\n" +
			"With no provider named, it asks for one when the harness has more than one.\n" +
			"The stored login is replaced only once the new one is in hand, so a login that fails or is cancelled keeps the old one.",
		Args: atMostArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := setup.LoginInput{}
			if len(args) > 0 {
				in.Harness = args[0]
			}
			if len(args) > 1 {
				in.Provider = args[1]
			}
			if terminal != nil {
				in.Ask = &terminalAsker{in: terminal, out: cmd.OutOrStdout(), color: color}
			}
			result, err := login.Run(cmd.Context(), in)
			var name setup.NameError
			switch {
			case errors.As(err, &name):
				return usageError{command: cmd.CommandPath(), err: name}
			case errors.Is(err, setup.ErrNoOneToAsk):
				return needsTerminalError{command: strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")}
			case err != nil:
				return fmt.Errorf("harness login: %w", err)
			}
			if _, err := io.WriteString(cmd.OutOrStdout(), "\n"+savedLogin(result.Harness, result.Provider)); err != nil {
				return fmt.Errorf("print harness login: %w", err)
			}
			return nil
		},
	}
}

func savedLogin(harness, provider string) string {
	return fmt.Sprintf("Saved the %s %s login in the Keychain.\n", harness, provider)
}
