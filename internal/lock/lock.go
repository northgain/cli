// Package lock keeps one lock file for each agent and one for each repo's mirror, which the operating system releases when ng ends, however it ends.
package lock

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Dir is the directory the lock files are kept in.
type Dir struct {
	path string
	// pause waits before another try at a lock that is held, and fails when ctx ends. Tests replace it; it is pauseBriefly when nil.
	pause func(ctx context.Context) error
}

// New returns the locks kept in path, which is made when the first lock is taken.
func New(path string) Dir {
	return Dir{path: path}
}

// pauseBriefly waits a little, because flock cannot be interrupted by a context, so a wait tries again instead of blocking.
func pauseBriefly(ctx context.Context) error {
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("stopped: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

// Take locks the agent named target without waiting, and reports false when another process holds it.
// Closing what it returns releases the lock; so does the process ending, so a crash leaves nothing to clean up.
func (d Dir) Take(ctx context.Context, target string) (release io.Closer, taken bool, err error) {
	if !ng.IsAgentTarget(target) {
		return nil, false, fmt.Errorf("lock %s: it cannot name an agent", target)
	}
	release, taken, err = lock(ctx, filepath.Join(d.path, target+".lock"))
	if err != nil {
		return nil, false, fmt.Errorf("lock %s: %w", target, err)
	}
	return release, taken, nil
}

// TakeMirror locks the mirror of repo, waiting until the process holding it lets go or ctx ends.
// Closing what it returns releases the lock, as for Take.
func (d Dir) TakeMirror(ctx context.Context, repo ng.Repo) (io.Closer, error) {
	// ng.ParseRepo only lets a name through that stays in its folder; this stops one that was made another way.
	if !filepath.IsLocal(filepath.FromSlash(repo.Name)) {
		return nil, fmt.Errorf("lock the mirror of %s: it cannot name a repo", repo.Name)
	}
	path := repo.Mirror(filepath.Join(d.path, "mirrors")) + ".lock"
	for {
		release, taken, err := lock(ctx, path)
		switch {
		case err != nil:
			return nil, fmt.Errorf("lock the mirror of %s: %w", repo.Name, err)
		case taken:
			return release, nil
		}
		pause := d.pause
		if pause == nil {
			pause = pauseBriefly
		}
		if err := pause(ctx); err != nil {
			return nil, fmt.Errorf("lock the mirror of %s: %w", repo.Name, err)
		}
	}
}

func lock(ctx context.Context, path string) (release io.Closer, taken bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, fmt.Errorf("stopped: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, fmt.Errorf("make the folder: %w", err)
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("open the file: %w", err)
	}
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return file, true, nil
	}
	_ = file.Close() //nolint:errcheck // the file was only opened to be locked, and the lock was not taken
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("lock the file: %w", err)
}
