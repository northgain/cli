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

type runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// Binary is the ng program on this Mac, and runs a program staged beside it through runner.
type Binary struct {
	runner runner
}

// New is the ng program on this Mac.
func New(r runner) Binary {
	return Binary{runner: r}
}

// Path is the file of the ng that runs, with every link followed, so an update replaces the program and keeps a link to it.
func (Binary) Path(context.Context) (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("ask where this program runs from: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("follow links from %s: %w", path, err)
	}
	return resolved, nil
}

// Stage writes content as a program in the folder that holds path, so a rename can later put it in place in one step.
// It first removes what an earlier run staged and was killed before removing. A folder ng cannot write to fails with fs.ErrPermission.
// config's writeTemporary does the same for ~/.config/ng, and one adapter may not import another.
func (Binary) Stage(_ context.Context, path string, content []byte) (string, error) {
	dir, prefix := filepath.Dir(path), "."+filepath.Base(path)+".update-"
	if err := removeStaged(dir, prefix); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, prefix+"*")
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

func removeStaged(dir, prefix string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("look in %s: %w", dir, err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		staged := filepath.Join(dir, entry.Name())
		if err := os.Remove(staged); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", staged, err)
		}
	}
	return nil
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
