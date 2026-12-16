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

var errNotATerminal = errors.New("the input is not a terminal")

// askSecret shows label on out and reads one line from the terminal in without showing what is typed.
// Ctrl-C, and ctx ending, return context.Canceled. No other prompt may follow one that was cancelled.
func askSecret(ctx context.Context, in *os.File, out io.Writer, label string) (ng.Secret, error) {
	if err := ctx.Err(); err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", err)
	}
	line, err := readUnseen(ctx, in, out, label)
	if err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", err)
	}
	return ng.NewSecret(line), nil
}

func readUnseen(ctx context.Context, in *os.File, out io.Writer, label string) (string, error) {
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		return "", errNotATerminal
	}
	// The terminal is changed and put back here, never by the read, so a cancel cannot leave it changed.
	before, err := term.MakeRaw(fd)
	if err != nil {
		return "", fmt.Errorf("stop the terminal showing what is typed: %w", err)
	}

	type answer struct {
		line string
		err  error
	}
	// Buffered, and never waited for after a cancel: a read from a terminal cannot be interrupted, so it ends with ng.
	typed := make(chan answer, 1)
	screen := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{in, out}, "")
	go func() {
		line, err := screen.ReadPassword(label)
		typed <- answer{line: line, err: err}
	}()

	var got answer
	select {
	case got = <-typed:
		// A terminal that hands over every key reports Ctrl-C as the end of the input.
		if errors.Is(got.err, io.EOF) {
			got.err = context.Canceled
		}
	case <-ctx.Done():
		got.err = ctx.Err()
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
