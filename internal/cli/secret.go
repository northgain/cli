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

// errNotATerminal says a secret was asked for where nobody can type it unseen.
var errNotATerminal = errors.New("the input is not a terminal")

// askSecret writes label to out, then reads one line from the terminal in without showing what is typed.
// When ctx ends first it puts the terminal back as it was and returns the context's error.
func askSecret(ctx context.Context, in *os.File, out io.Writer, label string) (ng.Secret, error) {
	fd := int(in.Fd())
	if !term.IsTerminal(fd) {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", errNotATerminal)
	}
	before, err := term.GetState(fd)
	if err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: read the terminal's state: %w", err)
	}
	if _, err := io.WriteString(out, label); err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", err)
	}

	type answer struct {
		line []byte
		err  error
	}
	// Buffered, and never waited for after a cancel: a read from a terminal cannot be interrupted, so it ends with ng.
	typed := make(chan answer, 1)
	go func() {
		line, err := term.ReadPassword(fd)
		typed <- answer{line: line, err: err}
	}()

	var got answer
	select {
	case got = <-typed:
	case <-ctx.Done():
		got.err = ctx.Err()
		if err := term.Restore(fd, before); err != nil {
			got.err = errors.Join(got.err, fmt.Errorf("put the terminal back: %w", err))
		}
	}
	// The Enter that ended the line was not shown either.
	if _, err := io.WriteString(out, "\n"); err != nil && got.err == nil {
		got.err = err
	}
	if got.err != nil {
		return ng.Secret{}, fmt.Errorf("ask for a secret: %w", got.err)
	}
	return ng.NewSecret(string(got.line)), nil
}
