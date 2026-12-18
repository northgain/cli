package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/northgain/cli/internal/agent"
)

// errNotAttached ends an attach that was refused; the reason was already printed with its fix.
var errNotAttached = errors.New("the terminal was not attached")

func newAttachCommand(attach agent.Attach, s screen) *cobra.Command {
	return &cobra.Command{
		Use:   "attach <name>",
		Short: "Put this terminal on an agent's harness",
		Long: "Put this terminal on an agent's harness, in its tmux session.\n\n" +
			"Detach with Ctrl-b d, and the agent keeps running. Inside tmux on this Mac, press Ctrl-b twice, then d.",
		Args: exactArgs("an agent's name", 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if s.terminal == nil {
				return needsTerminalError{command: commandName(cmd), use: "to show the agent on"}
			}
			fd := int(s.terminal.Fd())
			before, err := term.GetState(fd)
			if err != nil {
				return fmt.Errorf("read the terminal's settings: %w", err)
			}
			result, err := attach.Run(cmd.Context(), agent.AttachInput{Target: args[0]})
			// docker puts the terminal back as it found it, unless ng had to kill it.
			if restoreErr := term.Restore(fd, before); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("put the terminal back: %w", restoreErr))
			}
			if err == nil && result.Failed() {
				err = errNotAttached
			}
			return respond(cmd, err, len(result.Diagnostics) > 0, func(out io.Writer) error {
				var text strings.Builder
				for _, d := range result.Diagnostics {
					writeDiagnostic(&text, d)
				}
				return writeText(out, text.String())
			})
		},
	}
}
