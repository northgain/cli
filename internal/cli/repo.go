package cli

import (
	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/setup"
)

func newRepoCommand(r setup.Repos) *cobra.Command {
	return newGroupCommand("repo", "Manage the repos agents work on", newRepoAddCommand(setup.AddRepo{Repos: r}))
}
