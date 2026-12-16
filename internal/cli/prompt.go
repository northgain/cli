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
	line, err := readSecret(ctx, in, out, label)
	if err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", err)
	}
	return ng.NewSecret(line), nil
}

// askLine shows label on out and reads one line from the terminal in, showing it as it is typed.
// Ctrl-C, and ctx ending, return context.Canceled. No other prompt may follow one that was cancelled.
func askLine(ctx context.Context, in *os.File, out io.Writer, label string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("ask: %w", err)
	}
	line, err := readLine(ctx, in, out, label)
	if err != nil {
		return "", fmt.Errorf("ask: %w", err)
	}
	return line, nil
}

// withRawTerminal hands every key to read, and puts the terminal back after, whatever read returns.
// The terminal is changed and put back here, never by the read, so a cancel cannot leave it changed.
func withRawTerminal(in *os.File, read func() error) error {
	if !IsTerminal(in) {
		return errNotATerminal
	}
	fd := int(in.Fd())
	before, err := term.MakeRaw(fd)
	if err != nil {
		return fmt.Errorf("take each key from the terminal: %w", err)
	}
	err = read()
	if restoreErr := term.Restore(fd, before); restoreErr != nil {
		err = errors.Join(err, fmt.Errorf("put the terminal back: %w", restoreErr))
	}
	return err
}

func readLine(ctx context.Context, in *os.File, out io.Writer, label string) (string, error) {
	var line string
	asked := false
	err := withRawTerminal(in, func() error {
		asked = true
		var err error
		line, err = readTerminalLine(ctx, in, out, label)
		return err
	})
	if err != nil {
		if asked {
			_, _ = io.WriteString(out, "\n") //nolint:errcheck // the cursor is left on the prompt's line, which the caller cannot act on
		}
		return "", err
	}
	return line, nil
}

func readTerminalLine(ctx context.Context, in *os.File, out io.Writer, label string) (string, error) {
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
		line, err := term.NewTerminal(keys, label).ReadLine()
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
	return got.line, got.err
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
	return term.IsTerminal(int(f.Fd()))
}
