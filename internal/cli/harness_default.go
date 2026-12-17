package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newHarnessDefaultCommand(makeDefault setup.MakeDefault) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "default <harness>",
		Short: "Make an added harness the default",
		Long: "Make an added harness the default: the one named by default_harness in config.toml.\n\n" +
			"The first harness added becomes the default by itself. ng harness ls marks the default with a * under DEFAULT.",
		Args: atMostArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := setup.MakeDefaultInput{}
			if len(args) > 0 {
				in.Harness = args[0]
			}
			result, err := makeDefault.Run(cmd.Context(), in)
			return respond(cmd, err, false, func(out io.Writer) error {
				if asJSON {
					return writeJSON(out, defaultJSON{Harness: result.HarnessID, Changed: result.Changed})
				}
				if !result.Changed {
					return writeText(out, fmt.Sprintf("%s is already the default harness.\n", result.Harness))
				}
				return writeText(out, madeDefaultLine(result.Harness))
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the result as JSON")
	return cmd
}

func madeDefaultLine(harness string) string {
	return fmt.Sprintf("%s is now the default harness.\n", harness)
}

type defaultJSON struct {
	Harness string `json:"harness"`
	Changed bool   `json:"changed"`
}
