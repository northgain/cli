// Package lock keeps one lock file for each agent, which the operating system releases when ng ends, however it ends.
package lock

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/northgain/cli/internal/ng"
)

// Dir is the directory the lock files are kept in.
type Dir struct {
	path string
}

// New returns the locks kept in path, which is made when the first lock is taken.
func New(path string) Dir {
	return Dir{path: path}
}

// Take locks the agent named target without waiting, and reports false when another process holds it.
// Closing what it returns releases the lock; so does the process ending, so a crash leaves nothing to clean up.
func (d Dir) Take(ctx context.Context, target string) (release io.Closer, taken bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, fmt.Errorf("lock %s: %w", target, err)
	}
	if !ng.IsAgentTarget(target) {
		return nil, false, fmt.Errorf("lock %s: it cannot name an agent", target)
	}
	if err := os.MkdirAll(d.path, 0o700); err != nil {
		return nil, false, fmt.Errorf("lock %s: %w", target, err)
	}
	file, err := os.OpenFile(filepath.Join(d.path, target+".lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("lock %s: %w", target, err)
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return file, true, nil
	}
	_ = file.Close() //nolint:errcheck // the file was only opened to be locked, and the lock was not taken
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("lock %s: %w", target, err)
}
