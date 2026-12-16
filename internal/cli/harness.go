package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newHarnessCommand(add setup.Add, list setup.List, login setup.Login, logout setup.Logout, color bool, terminal *os.File) *cobra.Command {
	return newGroupCommand("harness", "Manage the harnesses ng runs agents with",
		newHarnessAddCommand(add, color, terminal), newHarnessLoginCommand(login, color, terminal), newHarnessLogoutCommand(logout, color, terminal),
		newHarnessLsCommand(list))
}
