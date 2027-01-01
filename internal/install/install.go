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

// Running is the program this ng was started from, as its file stood then.
type Running struct {
	path string
	file fs.FileInfo
}

// Running is the program at Path as it is now, to tell later whether it was replaced.
func (b Binary) Running(ctx context.Context) (Running, error) {
	path, err := b.Path(ctx)
	if err != nil {
		return Running{}, err
	}
	return runningAt(path)
}

func runningAt(path string) (Running, error) {
	file, err := os.Stat(path)
	if err != nil {
		return Running{}, fmt.Errorf("look at this program: %w", err)
	}
	return Running{path: path, file: file}, nil
}

// Replaced reports whether another program is where this one was. One that is only gone is not replaced, since there is none to start.
func (r Running) Replaced(context.Context) (bool, error) {
	now, err := os.Stat(r.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("look at this program: %w", err)
	}
	return !os.SameFile(now, r.file) || now.Size() != r.file.Size() || !now.ModTime().Equal(r.file.ModTime()), nil
}

// Stage writes content as a program in the folder that holds path, so a rename can later put it in place in one step.
// A folder ng cannot write to fails with fs.ErrPermission.
func (Binary) Stage(_ context.Context, path string, content []byte) (string, error) {
	// config's writeTemporary does the same for ~/.config/ng, and one adapter may not import another.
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
