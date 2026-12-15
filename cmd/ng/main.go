// Command ng is NorthGain's engineering CLI.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/northgain/cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// The first signal cancels; handing signals back lets a second one kill a command that will not stop.
	context.AfterFunc(ctx, stop)
	app := cli.App{Stdout: os.Stdout, Stderr: os.Stderr, Version: version(), Color: wantsColor(os.Stdout)}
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

// wantsColor follows no-color.org: colour only on a terminal, and never when NO_COLOR is set.
func wantsColor(out *os.File) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	info, err := out.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
