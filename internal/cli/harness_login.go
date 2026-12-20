package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newHarnessLoginCommand(login setup.Login, s screen) *cobra.Command {
	return &cobra.Command{
		Use:   "login <harness> [provider]",
		Short: "Log in to a harness, or log in again",
		Long: "Log in to one provider of an added harness, or log in again.\n\n" +
			"With no provider named, it asks for one when the harness has more than one.\n" +
			"The stored login is replaced only once the new one is in hand, so a login that fails or is cancelled keeps the old one.",
		Args: atMostArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ask := askerFor(cmd, s, false)
			in := setup.LoginInput{Harness: arg(args, 0), Provider: arg(args, 1), Ask: askerAs[setup.LoginAsker](ask, ask)}
			result, err := login.Run(cmd.Context(), in)
			return respond(cmd, err, false, func(out io.Writer) error {
				return writeAfterQuestions(out, ask, savedLogin(result.Harness, result.Provider))
			})
		},
	}
}

func savedLogin(harness, provider string) string {
	return fmt.Sprintf("Saved the %s %s login in the Keychain.\n", harness, provider)
}
