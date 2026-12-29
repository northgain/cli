// Package install replaces the ng program installed on this Mac.
package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/northgain/cli/internal/command"
)

// A program every user may run, as an installer leaves it.
const programMode = 0o755

// Runner starts a process.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// Binary is the ng program on this Mac, and runs a program staged beside it through runner.
type Binary struct {
	runner Runner
}

// New is the ng program on this Mac.
func New(runner Runner) Binary {
	return Binary{runner: runner}
}

// Stage writes content as a program in the folder that holds path, so a rename can later put it in place in one step.
// A folder ng cannot write to fails with fs.ErrPermission.
func (Binary) Stage(_ context.Context, path string, content []byte) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".update-*")
	if err != nil {
		return "", fmt.Errorf("stage beside %s: %w", path, err)
	}
	staged := file.Name()
	_, writeErr := file.Write(content)
	err = errors.Join(writeErr, file.Chmod(programMode), file.Close())
	if err != nil {
		return "", fmt.Errorf("stage %s: %w", staged, errors.Join(err, os.Remove(staged)))
	}
	return staged, nil
}

// Version is what the program at path prints for ng version.
func (b Binary) Version(ctx context.Context, path string) (string, error) {
	result, err := b.runner.Run(ctx, path, "version")
	if err != nil {
		return "", fmt.Errorf("run %s version: %w", path, result.Explain(err))
	}
	return strings.TrimSpace(result.Stdout), nil
}

// Replace moves staged over path. A rename in one folder is atomic, so path is always a whole program.
func (Binary) Replace(_ context.Context, staged, path string) error {
	if err := os.Rename(staged, path); err != nil {
		return fmt.Errorf("move %s over %s: %w", staged, path, err)
	}
	return nil
}

// Discard removes staged, and is done when it is already gone.
func (Binary) Discard(_ context.Context, staged string) error {
	if err := os.Remove(staged); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", staged, err)
	}
	return nil
}
