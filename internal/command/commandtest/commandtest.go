// Package commandtest holds a fake command.Runner for the tests of every adapter, and runs Docker for the tests that need the real one.
package commandtest

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/northgain/cli/internal/command"
)

// Call is one process a Runner was asked to start.
type Call struct {
	Name    string
	Args    []string
	Options command.Options
	// Streamed is what the run read from its Stdin.
	Streamed string
}

// Command is the program and its arguments, as one list.
func (c Call) Command() []string {
	return append([]string{c.Name}, c.Args...)
}

// Response is what one run gives back.
type Response struct {
	Result command.Result
	Err    error
}

// Runner answers each run with Reply, or with an empty success when Reply is nil, and keeps every call in Calls.
// A run handed a Stdout gets its reply's stdout there; one handed a Stdin reads it whole into Call.Streamed. Runs may be at once.
type Runner struct {
	mu    sync.Mutex
	Reply func(Call) (command.Result, error)
	// Lines is what a run streams to its Output, as stderr, before it ends, and Printed the same as stdout.
	Lines   []string
	Printed []string
	Calls   []Call
}

// Always answers every run with result and err.
func Always(result command.Result, err error) func(Call) (command.Result, error) {
	return func(Call) (command.Result, error) { return result, err }
}

// InOrder answers each run with the next of replies, and fails a run when none is left.
func InOrder(replies ...Response) func(Call) (command.Result, error) {
	return func(call Call) (command.Result, error) {
		if len(replies) == 0 {
			return command.Result{}, fmt.Errorf("commandtest: no reply left for %s", strings.Join(call.Command(), " "))
		}
		next := replies[0]
		replies = replies[1:]
		return next.Result, next.Err
	}
}

// Run is RunWithOptions with no options.
func (r *Runner) Run(ctx context.Context, name string, args ...string) (command.Result, error) {
	return r.RunWithOptions(ctx, command.Options{}, name, args...)
}

// RunWithOptions keeps the call, streams Lines and Printed, then answers it.
func (r *Runner) RunWithOptions(_ context.Context, opts command.Options, name string, args ...string) (command.Result, error) {
	call := Call{Name: name, Args: args, Options: opts}
	r.mu.Lock()
	at := len(r.Calls)
	r.Calls = append(r.Calls, call)
	var result command.Result
	var err error
	if r.Reply != nil {
		result, err = r.Reply(call)
	}
	r.mu.Unlock()
	if opts.Output != nil {
		for _, line := range r.Lines {
			opts.Output(command.Line{Stream: command.Stderr, Text: line})
		}
		for _, line := range r.Printed {
			opts.Output(command.Line{Stream: command.Stdout, Text: line})
		}
	}
	// The streams are read and written with no lock held, so the two ends of a pipe can run at once.
	if opts.Stdin != nil {
		streamed, readErr := io.ReadAll(opts.Stdin)
		r.mu.Lock()
		r.Calls[at].Streamed = string(streamed)
		r.mu.Unlock()
		if readErr != nil && err == nil {
			err = fmt.Errorf("commandtest: read stdin: %w", readErr)
		}
	}
	if opts.Stdout != nil {
		if _, writeErr := io.WriteString(opts.Stdout, result.Stdout); writeErr != nil && err == nil {
			err = fmt.Errorf("commandtest: write stdout: %w", writeErr)
		}
		result.Stdout = ""
	}
	return result, err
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
