package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/northgain/cli/internal/ng"
)

var (
	errNotATerminal = errors.New("the input is not a terminal")
	errMarkedPaste  = errors.New("the terminal is in bracketed-paste mode and pasted more than the one line asked for")
)

// askSecret shows label on out and reads one line from the terminal in without showing what is typed.
// Ctrl-C, and ctx ending, return context.Canceled. No other prompt may follow one that was cancelled.
func askSecret(ctx context.Context, in *os.File, out io.Writer, label string) (ng.Secret, error) {
	if err := ctx.Err(); err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", err)
	}
	line, err := readLine(ctx, in, out, label, true)
	if err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", err)
	}
	return ng.NewSecret(line), nil
}

// askLine is askSecret for an answer that is shown as it is typed.
func askLine(ctx context.Context, in *os.File, out io.Writer, label string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("ask: %w", err)
	}
	line, err := readLine(ctx, in, out, label, false)
	if err != nil {
		return "", fmt.Errorf("ask: %w", err)
	}
	return line, nil
}

func readLine(ctx context.Context, in *os.File, out io.Writer, label string, hidden bool) (string, error) {
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		return "", errNotATerminal
	}
	// The terminal is changed and put back here, never by the read, so a cancel cannot leave it changed.
	before, err := term.MakeRaw(fd)
	if err != nil {
		return "", fmt.Errorf("take each key from the terminal: %w", err)
	}

	type answer struct {
		line string
		err  error
	}
	// Buffered, and never waited for after a cancel: a read from a terminal cannot be interrupted, so it ends with ng.
	typed := make(chan answer, 1)
	screen := newRelay()
	defer close(screen.done)
	go func() {
		keys := struct {
			io.Reader
			io.Writer
		}{in, screen}
		var line string
		var err error
		if hidden {
			line, err = term.NewTerminal(keys, "").ReadPassword(label)
		} else {
			line, err = term.NewTerminal(keys, label).ReadLine()
		}
		typed <- answer{line: line, err: err}
	}()

	var got answer
	for waiting := true; waiting; {
		select {
		case text := <-screen.writes:
			_, err := out.Write(text)
			screen.written <- err
		case got = <-typed:
			waiting = false
		case <-ctx.Done():
			got = answer{err: ctx.Err()}
			waiting = false
		}
	}
	switch {
	// More of the paste is still unread, and taking its first line as the answer would leave the rest for the shell.
	case errors.Is(got.err, term.ErrPasteIndicator):
		got.err = errMarkedPaste
	// A terminal that hands over every key reports Ctrl-C, and Ctrl-D on an empty line, as the end of the input.
	case errors.Is(got.err, io.EOF):
		got.err = context.Canceled
	}
	if err := term.Restore(fd, before); err != nil {
		got.err = errors.Join(got.err, fmt.Errorf("put the terminal back: %w", err))
	}
	if got.err != nil {
		// The cursor is still on the prompt's line. This write failing changes nothing the caller can act on.
		_, _ = io.WriteString(out, "\n") //nolint:errcheck // the error already being returned is the one that matters
		return "", got.err
	}
	return got.line, nil
}

// relay hands each write to the goroutine that owns the real writer.
// The read a cancel leaves behind can then never write to it after the prompt has returned.
type relay struct {
	writes  chan []byte
	written chan error
	done    chan struct{}
}

func newRelay() relay {
	return relay{writes: make(chan []byte), written: make(chan error), done: make(chan struct{})}
}

func (r relay) Write(p []byte) (int, error) {
	select {
	case r.writes <- p:
	case <-r.done:
		return len(p), nil
	}
	select {
	case err := <-r.written:
		return len(p), err
	case <-r.done:
		return len(p), nil
	}
}

// IsTerminal reports whether f is a terminal, which a character device such as /dev/null is not.
func IsTerminal(f *os.File) bool {
	return f != nil && term.IsTerminal(int(f.Fd()))
}
