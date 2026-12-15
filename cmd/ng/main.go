// Command ng is NorthGain's engineering CLI.
package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"

	"github.com/northgain/cli/internal/cli"
	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/docker"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/tmux"
	"github.com/northgain/cli/internal/tracker/github"
)

func main() {
	// Only setup needs the config directory, so a Mac with no home still runs every other command.
	configDir := ""
	if home, err := os.UserHomeDir(); err == nil {
		configDir = filepath.Join(home, ".config", "ng")
	}
	runner := command.Runner{}
	ready := setup.Setup{
		Docker: docker.New(runner),
		Tmux:   tmux.New(runner),
		GitHub: github.New(runner),
		Config: config.New(configDir),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// The first signal cancels; handing signals back lets a second one kill a command that will not stop.
	context.AfterFunc(ctx, stop)
	color := cli.WantsColor(os.Getenv("NO_COLOR"), os.Getenv("TERM"), isTerminal(os.Stdout))
	app := cli.App{Stdout: os.Stdout, Stderr: os.Stderr, Version: version(), Color: color, Setup: ready}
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

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
