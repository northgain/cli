package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

type harnessCases struct {
	Add    setup.Add
	List   setup.List
	Login  setup.Login
	Logout setup.Logout
	Remove setup.Remove
}

func newHarnessCommand(cases harnessCases, color bool, terminal *os.File) *cobra.Command {
	return newGroupCommand("harness", "Manage the harnesses ng runs agents with",
		newHarnessAddCommand(cases.Add, color, terminal), newHarnessLoginCommand(cases.Login, color, terminal),
		newHarnessLogoutCommand(cases.Logout, color, terminal), newHarnessLsCommand(cases.List), newHarnessRmCommand(cases.Remove, color, terminal))
}
