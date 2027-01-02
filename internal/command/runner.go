// Package command starts processes.
package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// ErrNotFound says the program is not on PATH.
var ErrNotFound = errors.New("not found on PATH")

const (
	// A child that leaves a grandchild holding its pipes would otherwise keep a cancelled Run waiting.
	waitDelay = 5 * time.Second
	// MaxCapture is how much of each stream Run keeps, so a chatty child cannot grow ng without limit.
	MaxCapture = 1 << 20
	// A line longer than this is passed on in pieces, unless Options.MostLine says otherwise, so a child that never ends a line cannot grow ng.
	maxLine = 64 << 10
)

// Secret is a value only the process may see. An ng.Secret is one.
type Secret interface {
	Reveal() string
}

// Stream names where a process wrote a line.
type Stream int

// The streams a process writes to.
const (
	Stdout Stream = iota
	Stderr
)

// Line is one line a process wrote, without its line end.
type Line struct {
	Stream Stream
	Text   string
}

// Options change how RunWithOptions starts a process. The zero value changes nothing.
type Options struct {
	// Env sets variables over what the process inherits from ng.
	Env map[string]string
	// Secrets sets variables like Env, for values that must never be shown.
	Secrets map[string]Secret
	// Unset removes variables from what the process inherits.
	Unset []string
	// Output is called with each line the process writes, while it runs, one line at a time.
	Output func(Line)
	// MostLine is how many bytes of a line Output gets in one piece, and 64 KiB when 0.
	MostLine int
	// Input is written to the process's standard input, which is how a secret reaches it.
	// It is the plain form of Stdin for text held whole, which most callers have, and the two are never set together.
	Input string
	// HoldInput keeps the process's standard input open and empty while it runs, for one that ends when its input does.
	HoldInput bool
	// KeepAll keeps all the process writes to its standard output, however much that is, for a caller that needs a file whole.
	KeepAll bool
	// Stdin is read into the process's standard input as it runs, for input too large to hold.
	Stdin io.Reader
	// Stdout gets what the process writes to its standard output as it writes it, for output too large to hold.
	// Result.Stdout is then empty.
	Stdout io.Writer
	// Terminal is handed to the process as its standard input and output, so it draws on that terminal itself.
	// Its stderr is still kept, so a failure can be explained. The zero value hands it no terminal.
	Terminal Terminal
}

// Terminal is a terminal a process is handed whole: the user's, or one ng opened for it.
type Terminal struct {
	In  *os.File
	Out *os.File
	// Own puts the process in a session of its own that the terminal controls, or it is never told of a resize.
	// The user's terminal already controls ng's session, so it cannot be a process's own.
	Own bool
}

// check refuses options that would take the terminal's input or output for something else.
func (o Options) check() error {
	switch t := o.Terminal; {
	case o.Input != "" && o.HoldInput:
		return errors.New("input held open is empty")
	case o.Stdin != nil && (o.Input != "" || o.HoldInput || t != Terminal{}):
		return errors.New("streamed input is the only input")
	case o.Stdout != nil && (o.Output != nil || o.KeepAll || t != Terminal{}):
		return errors.New("streamed output is the only output")
	case t == Terminal{}:
		return nil
	case t.In == nil || t.Out == nil:
		return errors.New("a terminal needs both its input and its output")
	case o.Input != "" || o.HoldInput || o.Output != nil:
		return errors.New("a process handed the terminal reads and writes only on it")
	}
	return nil
}

// environ is inherited with the changes applied, or nil when there are none.
func (o Options) environ(inherited []string) ([]string, error) {
	if len(o.Env) == 0 && len(o.Secrets) == 0 && len(o.Unset) == 0 {
		return nil, nil
	}
	names := slices.Clone(o.Unset)
	var added []string
	for name, value := range o.Env {
		names = append(names, name)
		added = append(added, name+"="+value)
	}
	for name, secret := range o.Secrets {
		if secret == nil {
			return nil, fmt.Errorf("environment variable %q has no secret", name)
		}
		names = append(names, name)
		added = append(added, name+"="+secret.Reveal())
	}
	for i, name := range names {
		switch {
		case name == "" || strings.ContainsAny(name, "=\x00"):
			return nil, fmt.Errorf("environment variable name %q is not valid", name)
		case slices.Contains(names[:i], name):
			return nil, fmt.Errorf("environment variable %q is changed twice", name)
		}
	}

	env := slices.DeleteFunc(inherited, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains(names, name)
	})
	return append(env, added...), nil
}

// Result is what a finished process wrote.
type Result struct {
	Stdout string
	Stderr string
}

// Complaint is why the process failed in its own words: the first line it wrote to stderr, or failure when it wrote none.
func (r Result) Complaint(failure error) string {
	first, _, _ := strings.Cut(strings.TrimSpace(r.Stderr), "\n")
	if first = strings.TrimSpace(first); first != "" {
		return first
	}
	return failure.Error()
}

// Explain is err with the process's own reason in place of its exit status when it ran and failed, and err as it is otherwise.
// The *ExitError stays in the chain, so errors.As still finds it.
func (r Result) Explain(err error) error {
	var exit *ExitError
	if !errors.As(err, &exit) {
		return err
	}
	return explained{reason: r.Complaint(exit), exit: exit}
}

type explained struct {
	reason string
	exit   *ExitError
}

func (e explained) Error() string { return e.reason }
func (e explained) Unwrap() error { return e.exit }

// ExitError says a process ran and exited with a status other than zero.
type ExitError struct {
	Name string
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("%s exited with status %d", e.Name, e.Code)
}

// Find is the program name in the first of folders that holds it, or else the one that running name starts, by PATH. The error is ErrNotFound when there is none.
func Find(name string, folders ...string) (string, error) {
	for _, folder := range folders {
		if path, err := exec.LookPath(filepath.Join(folder, name)); err == nil && filepath.IsAbs(path) {
			return path, nil
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", name, ErrNotFound)
	}
	return path, nil
}

// Runner starts processes that die with ctx.
type Runner struct{}

// Run waits for the process and returns the first mebibyte of each stream it wrote, also when it failed.
// The error is ErrNotFound when the program is missing, and an *ExitError when it exited non-zero.
func (Runner) Run(ctx context.Context, name string, args ...string) (Result, error) {
	return run(ctx, Options{}, name, args)
}

// RunWithOptions is Run with the process's environment, input and output changed as opts says.
func (Runner) RunWithOptions(ctx context.Context, opts Options, name string, args ...string) (Result, error) {
	return run(ctx, opts, name, args)
}

func run(ctx context.Context, opts Options, name string, args []string) (Result, error) {
	if err := opts.check(); err != nil {
		return Result{}, fmt.Errorf("run %s: %w", name, err)
	}
	stdout, stderr := capture{all: opts.KeepAll}, capture{}
	cmd := exec.CommandContext(ctx, name, args...)
	env, err := opts.environ(cmd.Environ())
	if err != nil {
		return Result{}, fmt.Errorf("run %s: %w", name, err)
	}
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, &stdout, &stderr
	if opts.Input != "" {
		cmd.Stdin = strings.NewReader(opts.Input)
	}
	if opts.Stdin != nil {
		cmd.Stdin = opts.Stdin
	}
	if opts.Stdout != nil {
		cmd.Stdout = opts.Stdout
	}
	if opts.HoldInput {
		// A file, and not a reader, so nothing waits on it once the process has ended.
		held, open, err := os.Pipe()
		if err != nil {
			return Result{}, fmt.Errorf("run %s: %w", name, err)
		}
		defer func() { _, _ = held.Close(), open.Close() }() //nolint:errcheck // nothing was written
		cmd.Stdin = held
	}
	// An *os.File is handed over as it is, so the process sees a terminal and not a pipe.
	if opts.Terminal.In != nil {
		cmd.Stdin, cmd.Stdout = opts.Terminal.In, opts.Terminal.Out
	}
	if opts.Terminal.Own {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	}
	cmd.WaitDelay = waitDelay

	if opts.Output != nil {
		defer stream(ctx, cmd, opts)()
	}

	err = cmd.Run()
	result := Result{Stdout: stdout.kept.String(), Stderr: stderr.kept.String()}

	return result, failure(name, err, ctx.Err())
}

// failure says why a process did not succeed, in the errors every caller of Runner checks for.
// cancelled is the context's error when the context ended the process, and outranks how it exited.
func failure(name string, err, cancelled error) error {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case cancelled != nil:
		return fmt.Errorf("run %s: %w", name, cancelled)
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Errorf("run %s: %w", name, ErrNotFound)
	case errors.As(err, &exit):
		return &ExitError{Name: name, Code: exit.ExitCode()}
	default:
		return fmt.Errorf("run %s: %w", name, err)
	}
}

type capture struct {
	kept bytes.Buffer
	all  bool
}

// Write accepts everything, so the child never blocks or fails on a full pipe, and keeps only what fits unless it keeps all.
func (c *capture) Write(p []byte) (int, error) {
	if c.all {
		return c.kept.Write(p) //nolint:wrapcheck // a bytes.Buffer never fails
	}
	if room := MaxCapture - c.kept.Len(); room > 0 {
		c.kept.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// stream also passes each line cmd writes to opts.Output, and returns what to call once cmd has ended.
// Output runs on one goroutine of its own, so it may print without a lock held and without blocking the child's pipes.
func stream(ctx context.Context, cmd *exec.Cmd, opts Options) (finish func()) {
	lines := make(chan Line)
	var delivered sync.WaitGroup
	delivered.Go(func() {
		for line := range lines {
			opts.Output(line)
		}
	})
	most := opts.MostLine
	if most == 0 {
		most = maxLine
	}
	outLines := &lineWriter{ctx: ctx, most: most, stream: Stdout, lines: lines}
	errLines := &lineWriter{ctx: ctx, most: most, stream: Stderr, lines: lines}
	cmd.Stdout = io.MultiWriter(cmd.Stdout, outLines)
	cmd.Stderr = io.MultiWriter(cmd.Stderr, errLines)
	return func() {
		outLines.flush()
		errLines.flush()
		close(lines)
		delivered.Wait()
	}
}

// lineWriter cuts what a process writes into lines and sends each one on, dropping them once ctx ends.
type lineWriter struct {
	ctx     context.Context
	most    int
	stream  Stream
	lines   chan<- Line
	pending []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.pending = append(w.pending, p...)
	for {
		end := bytes.IndexByte(w.pending, '\n')
		switch {
		case end >= 0 && end <= w.most:
			w.send(w.pending[:end])
			w.pending = w.pending[end+1:]
		case len(w.pending) > w.most:
			cut := pieceEnd(w.pending, w.most)
			w.send(w.pending[:cut])
			w.pending = w.pending[cut:]
		default:
			return len(p), nil
		}
	}
}

// flush sends the last line when the process ended it without a line end.
func (w *lineWriter) flush() {
	if len(w.pending) > 0 {
		w.send(w.pending)
		w.pending = nil
	}
}

// pieceEnd is where to cut a long line, backed off so no character is split in two.
func pieceEnd(text []byte, most int) int {
	for cut := most; cut > most-utf8.UTFMax; cut-- {
		if utf8.RuneStart(text[cut]) {
			return cut
		}
	}
	return most
}

func (w *lineWriter) send(text []byte) {
	// Once ctx ends no line is passed on, rather than some of them by chance.
	if w.ctx.Err() != nil {
		return
	}
	line := Line{Stream: w.stream, Text: strings.TrimSuffix(string(text), "\r")}
	select {
	case w.lines <- line:
	case <-w.ctx.Done():
	}
}
