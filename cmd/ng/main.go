// Command ng is NorthGain's engineering CLI.
package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"

	"github.com/northgain/cli/internal/brain"
	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/git"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/harness/opencode"
	"github.com/northgain/cli/internal/keychain"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/tmux"
	"github.com/northgain/cli/internal/tracker/github"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// The first signal cancels; handing signals back lets a second one kill a command that will not stop.
	context.AfterFunc(ctx, stop)

	// Only setup and the brain need the home directory, so a Mac with none still runs every other command.
	home, configDir := "", ""
	if found, err := os.UserHomeDir(); err == nil {
		home, configDir = found, filepath.Join(found, ".config", "ng")
	}
	runner := command.Runner{}
	files := config.New(configDir)
	keys := keychain.New(runner)
	harnesses := []ng.Harness{claudecode.Harness{}, opencode.Harness{}}
	ready := setup.Setup{
		Docker:    docker.New(runner),
		Tmux:      tmux.New(runner),
		GitHub:    github.New(runner),
		Config:    files,
		Keychain:  keys,
		Harnesses: harnesses,
	}
	add := setup.Add{Config: files, Keychain: keys, Harnesses: harnesses}
	list := setup.List{Config: files, Keychain: keys, Harnesses: harnesses}
	login := setup.Login{Config: files, Keychain: keys, Harnesses: harnesses}
	logout := setup.Logout{Config: files, Keychain: keys, Harnesses: harnesses}
	remove := setup.Remove{Config: files, Keychain: keys, Harnesses: harnesses}
	// Settings ng cannot read stop only the commands that need them, which report the problem.
	brainSettings, brainSettingsErr := files.Brain(ctx, home)
	brainCommands := cli.Brain{
		Sync:    brain.Sync{Git: git.New(runner)},
		Repo:    brainSettings.Repo,
		Dir:     brainSettings.Dir,
		Problem: brainSettingsErr,
	}
	color := cli.WantsColor(os.Getenv("NO_COLOR"), os.Getenv("TERM"), cli.IsTerminal(os.Stdout))
	var terminal *os.File
	if cli.IsTerminal(os.Stdin) && cli.IsTerminal(os.Stdout) {
		terminal = os.Stdin
	}
	app := cli.App{Stdout: os.Stdout, Stderr: os.Stderr, Version: version(), Color: color, Terminal: terminal, Setup: ready, Add: add, List: list, Login: login, Logout: logout, Remove: remove, Brain: brainCommands}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return info.Main.Version
}
