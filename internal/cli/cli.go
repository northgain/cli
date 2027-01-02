// Package cli holds ng's commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

const (
	exitOK             = 0
	exitError          = 1
	exitCheckFoundWork = 2
	exitCancelled      = 130
)

// App is ng as cmd/ng wires it: where it writes, and what it was told about its build and terminal.
// A nil writer discards what is written to it.
type App struct {
	Stdout  io.Writer
	Stderr  io.Writer
	Version string
	// Color says Stdout is a terminal that wants color.
	Color bool
	// Terminal is where ng may ask a question, and is nil unless both standard input and Stdout are a terminal.
	Terminal *os.File
	// Setup is the setup use case. Its Machine is what the harness commands work on.
	Setup setup.Setup
	// Repos is what the repo commands work on, and the same settings file and mirrors as Setup's.
	Repos setup.Repos
	// Seeds is the trackers ng ships, which the setup menu installs.
	Seeds     setup.Shipped
	Brain     Brain
	Checkouts Checkouts
	Update    setup.Update
	Start     agent.Start
	Attach    agent.Attach
	Logs      agent.Logs
	Diff      agent.Diff
	List      agent.List
	Stop      agent.Stop
	Remove    agent.Remove
	Hand      agent.Hand
	Decide    agent.Decide
	Services  ServiceCommands
	Hub       Hub
	// Runner is the ng run loop.
	Runner RunRunner
	// Live opens the live list of agents, and is nil when there is no terminal to draw it on.
	// It returns what the starts, stops and removals it cancelled as it ended left undone.
	Live func(ctx context.Context) ([]ng.Diagnostic, error)
	// Now tells the time, and is time.Now when nil.
	Now func() time.Time
}

// Run executes the command named by args and returns the process exit code.
func (a App) Run(ctx context.Context, args []string) int {
	stdout, stderr := a.Stdout, a.Stderr
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	//nolint:contextcheck // Cobra hands ctx to each command through ExecuteContext
	return execute(ctx, newRootCommand(a), args, stdout, stderr)
}

// errLeftBehind ends the screen when a run it cancelled left something undone, which was already printed with its fix.
var errLeftBehind = errors.New("a run the screen cancelled left something undone")

func newRootCommand(a App) *cobra.Command {
	scr := screen{color: a.Color, terminal: a.Terminal}
	now := a.Now
	if now == nil {
		now = time.Now
	}
	root := newGroupCommand("ng", "NorthGain's engineering CLI",
		newAttachCommand(a.Attach, scr), newBrainCommand(a.Brain), newCheckCommand(a.Checkouts, scr), newDiffCommand(a.Diff), newHarnessCommand(a.Setup.Machine, scr), newHubCommand(a.Hub, scr, now), newSetupCommand(a.Setup, a.Repos, a.Seeds, scr),
		newHandCommand(a.Hand, scr), newApproveCommand(a.Decide, scr), newDeclineCommand(a.Decide, scr), newLogsCommand(a.Logs), newLsCommand(a.List), newRepoCommand(a.Repos), newRmCommand(a.Remove, scr), newRunCommand(a.Runner), newServiceCommand(a.Services, scr, now), newStartCommand(a.Start, scr, now), newStopCommand(a.Stop), newUpdateCommand(a.Update, a.Version), newVersionCommand(a.Version))
	root.Long = newBanner(a.Color) + "\n" + root.Short + "\n\nOn a terminal, ng with no command opens a live list of every agent."
	if a.Live != nil {
		root.RunE = func(cmd *cobra.Command, _ []string) error {
			left, err := a.Live(cmd.Context())
			return respondDiagnosed(cmd, err, false, left, errLeftBehind, func(out io.Writer) error {
				var text strings.Builder
				writeDiagnostics(&text, left)
				return writeText(out, text.String())
			})
		}
	}
	// execute prints every error once, in one format, and picks the exit code.
	root.SilenceErrors = true
	root.SilenceUsage = true
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usageError{command: cmd.CommandPath(), err: err}
	})
	root.SetHelpCommand(newHelpCommand())
	// Cobra's own completion group prints help and succeeds on a mistyped shell.
	root.InitDefaultCompletionCmd()
	if completion, _, err := root.Find([]string{"completion"}); err == nil && completion != root {
		completion.Args = noArgs
		completion.RunE = showHelp
	}
	return root
}

func execute(ctx context.Context, root *cobra.Command, args []string, stdout, stderr io.Writer) int {
	// Cobra falls back to os.Args when given nil.
	root.SetArgs(append([]string{}, args...))
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.ExecuteContext(ctx)

	var (
		usage         usageError
		needsTerminal needsTerminalError
		needsYes      needsYesError
	)
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, context.Canceled):
		return exitCancelled
	case errors.Is(err, errCheckFoundWork):
		return exitCheckFoundWork
	case errors.As(err, &needsTerminal), errors.As(err, &needsYes):
		report(stderr, "ng: "+err.Error())
		return exitCheckFoundWork
	case errors.As(err, &usage):
		report(stderr, fmt.Sprintf("ng: %v\nRun '%s --help' for usage.", err, usage.command))
		return exitError
	default:
		report(stderr, "ng: "+err.Error())
		return exitError
	}
}

func report(stderr io.Writer, message string) {
	_, _ = fmt.Fprintln(stderr, message) //nolint:errcheck // a failed write to stderr has nowhere left to be reported
}

type usageError struct {
	command string
	err     error
}

func (e usageError) Error() string { return e.err.Error() }

func (e usageError) Unwrap() error { return e.err }

// needsTerminalError exits 2, as --check does, because the caller is left with the work.
type needsTerminalError struct {
	command string
	// use is what the command needs the terminal for, as in "to ask its questions on".
	use string
	// or is another way past the question, such as a flag, and is empty when there is none.
	or string
}

func (e needsTerminalError) Error() string {
	message := e.command + " needs a terminal " + e.use + ": run it in your own terminal"
	if e.or != "" {
		message += ", or " + e.or
	}
	return message
}

// needsYesError exits 2 for a run that may not ask, because the caller is left with the confirmation.
type needsYesError struct {
	command string
}

func (e needsYesError) Error() string {
	return e.command + " asks nothing, so it changes nothing without --yes"
}

// exactArgs takes n arguments, which what names, as in "a kind and a name".
func exactArgs(what string, n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		switch {
		case len(args) < n:
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("%q takes %s", cmd.CommandPath(), what)}
		case len(args) > n:
			return usageError{command: cmd.CommandPath(), err: fmt.Errorf("unknown argument %q for %q", args[n], cmd.CommandPath())}
		}
		return nil
	}
}

// atMostArgs leaves a missing name to the use case, which can list the valid ones.
func atMostArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) <= n {
			return nil
		}
		return usageError{command: cmd.CommandPath(), err: fmt.Errorf("unknown argument %q for %q", args[n], cmd.CommandPath())}
	}
}

func noArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if !cmd.HasSubCommands() {
		return usageError{command: cmd.CommandPath(), err: fmt.Errorf("unknown argument %q for %q", args[0], cmd.CommandPath())}
	}
	message := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
	if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
		message += "\nDid you mean " + strings.Join(suggestions, " or ") + "?"
	}
	return usageError{command: cmd.CommandPath(), err: errors.New(message)}
}

// arg is the argument at i, or empty when the command was given fewer, for a use case that asks for what is missing.
func arg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// exclusiveFlags refuses, as misuse, a command given more than one of the flags names, which each pick the same thing another way.
func exclusiveFlags(cmd *cobra.Command, names ...string) error {
	var given []string
	for _, name := range names {
		flag := cmd.Flags().Lookup(name)
		value := flag.Value.String()
		// A switch set to false, or text set empty, picks nothing, as a script that always passes it may.
		unset := (flag.Value.Type() == "bool" && value == "false") || (flag.Value.Type() == "string" && value == "")
		if flag.Changed && !unset {
			given = append(given, "--"+name)
		}
	}
	if len(given) < 2 {
		return nil
	}
	return usageError{command: cmd.CommandPath(), err: errors.New(ng.InWords(given) + " cannot be used together")}
}
