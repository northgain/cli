// Package commandtest holds a fake command.Runner for the tests of every adapter, and runs Docker for the tests that need the real one.
package commandtest

import (
	"context"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

// Call is one process a Runner was asked to start.
type Call struct {
	Name    string
	Args    []string
	Options command.Options
}

// Command is the program and its arguments, as one list.
func (c Call) Command() []string {
	return append([]string{c.Name}, c.Args...)
}

// Reply is what one run gives back.
type Reply struct {
	Result command.Result
	Err    error
}

// Runner answers each run with the next of Replies, and with Result and Err once they run out.
// Reply, when set, answers every run from its arguments instead. Every call is kept in Calls.
type Runner struct {
	Result  command.Result
	Err     error
	Replies []Reply
	Reply   func(args []string) (command.Result, error)
	// Lines is what a run streams to its Output, as stderr, before it ends.
	Lines []string
	Calls []Call
}

// Run is RunWithOptions with no options.
func (r *Runner) Run(ctx context.Context, name string, args ...string) (command.Result, error) {
	return r.RunWithOptions(ctx, command.Options{}, name, args...)
}

// RunWithOptions keeps the call, streams Lines, then answers it.
func (r *Runner) RunWithOptions(_ context.Context, opts command.Options, name string, args ...string) (command.Result, error) {
	r.Calls = append(r.Calls, Call{Name: name, Args: args, Options: opts})
	if opts.Output != nil {
		for _, line := range r.Lines {
			opts.Output(command.Line{Stream: command.Stderr, Text: line})
		}
	}
	switch {
	case r.Reply != nil:
		return r.Reply(args)
	case len(r.Replies) > 0:
		next := r.Replies[0]
		r.Replies = r.Replies[1:]
		return next.Result, next.Err
	}
	return r.Result, r.Err
}

// Commands is every call's program and arguments, in order.
func (r *Runner) Commands() [][]string {
	commands := make([][]string, 0, len(r.Calls))
	for _, call := range r.Calls {
		commands = append(commands, call.Command())
	}
	return commands
}

// Last is the last call, and the zero Call when there was none.
func (r *Runner) Last() Call {
	if len(r.Calls) == 0 {
		return Call{}
	}
	return r.Calls[len(r.Calls)-1]
}

// Docker runs the real docker with args, fails the test when it fails, and returns what it printed.
func Docker(t *testing.T, args ...string) string {
	t.Helper()
	result, err := command.Runner{}.Run(t.Context(), "docker", args...)
	if err != nil {
		t.Fatalf("docker %s: %v", strings.Join(args, " "), result.Explain(err))
	}
	return result.Stdout
}
