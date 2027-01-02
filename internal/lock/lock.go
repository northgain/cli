// Package lock keeps one lock file for each agent, each service, each repo's mirror, each hub, each hub's runner, each LaunchAgent and each worker's start for an orchestrator, which the operating system releases when ng ends, however it ends.
package lock

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	lockSuffix = ".lock"
	// startsFolder holds a lock for each worker being started for an orchestrator.
	startsFolder = "worker-starts"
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
	release, taken, err = lock(ctx, filepath.Join(d.path, target+lockSuffix))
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
	release, err := d.wait(ctx, repo.Mirror(filepath.Join(d.path, "mirrors"))+lockSuffix)
	if err != nil {
		return nil, fmt.Errorf("lock the mirror of %s: %w", repo.Name, err)
	}
	return release, nil
}

// TakeHub locks the hub whose container is named container, waiting until the process holding it lets go or ctx ends.
// Closing what it returns releases the lock, as for Take.
func (d Dir) TakeHub(ctx context.Context, container string) (io.Closer, error) {
	if !ng.IsFileName(container) {
		return nil, fmt.Errorf("lock %s: it cannot name a hub", container)
	}
	release, err := d.wait(ctx, filepath.Join(d.path, "hubs", container+lockSuffix))
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", container, err)
	}
	return release, nil
}

// TakeLaunchAgent locks the LaunchAgent named label, waiting until the process holding it lets go or ctx ends.
// Closing what it returns releases the lock, as for Take.
func (d Dir) TakeLaunchAgent(ctx context.Context, label string) (io.Closer, error) {
	if !ng.IsLaunchAgentLabel(label) {
		return nil, fmt.Errorf("lock %s: it cannot name a LaunchAgent", label)
	}
	release, err := d.wait(ctx, filepath.Join(d.path, "launch-agents", label+lockSuffix))
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", label, err)
	}
	return release, nil
}

// TakeService locks service by its container's name, which is what two runs would both change, waiting until the process holding it lets go or ctx ends when wait is set,
// and otherwise reporting false at once when another process holds it. Closing what it returns releases the lock, as for Take.
func (d Dir) TakeService(ctx context.Context, service ng.Service, wait bool) (release io.Closer, taken bool, err error) {
	container := service.Container()
	if !ng.IsFileName(container) {
		return nil, false, fmt.Errorf("lock %s: it cannot name a service's container", container)
	}
	path := filepath.Join(d.path, "services", container+lockSuffix)
	if wait {
		release, err = d.wait(ctx, path)
		taken = err == nil
	} else {
		release, taken, err = lock(ctx, path)
	}
	if err != nil {
		return nil, false, fmt.Errorf("lock %s: %w", container, err)
	}
	return release, taken, nil
}

// wait takes the lock at path, trying again after each pause until it is free or ctx ends.
func (d Dir) wait(ctx context.Context, path string) (io.Closer, error) {
	release, _, err := d.try(ctx, path, 0)
	return release, err
}

// try is wait that gives up after so many tries, and reports false then. It never gives up when most is 0.
func (d Dir) try(ctx context.Context, path string, most int) (release io.Closer, taken bool, err error) {
	pause := d.pause
	if pause == nil {
		pause = pauseBriefly
	}
	for tries := 1; ; tries++ {
		release, taken, err := lock(ctx, path)
		if err != nil || taken || tries == most {
			return release, taken, err
		}
		if err := pause(ctx); err != nil {
			return nil, false, err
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

// probed is how many times TakeRunner tries, since a look by RunnerRuns holds the lock for a moment.
const probed = 5

// TakeRunner locks the runner of the hub whose container is named hub, and reports false when another process holds it.
// Closing what it returns releases the lock, as for Take.
func (d Dir) TakeRunner(ctx context.Context, hub string) (release io.Closer, taken bool, err error) {
	path, err := d.runner(hub)
	if err != nil {
		return nil, false, err
	}
	release, taken, err = d.try(ctx, path, probed)
	if err != nil {
		return nil, false, fmt.Errorf("lock the runner of %s: %w", hub, err)
	}
	return release, taken, nil
}

// RunnerRuns reports whether a process holds the runner of the hub whose container is named hub. It makes no file.
func (d Dir) RunnerRuns(ctx context.Context, hub string) (runs bool, err error) {
	path, err := d.runner(hub)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("look for the runner of %s: %w", hub, err)
	}
	runs, err = held(path)
	if err != nil {
		return false, fmt.Errorf("look for the runner of %s: %w", hub, err)
	}
	return runs, nil
}

// held reports whether a process holds the lock at path. It makes no file.
func held(path string) (taken bool, err error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err //nolint:wrapcheck // the caller says what it looked for
	}
	// Closing the file lets the lock go. A shared one lets two looks at once both see that it is free.
	defer func() { err = errors.Join(err, file.Close()) }()
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	return false, err //nolint:wrapcheck // the caller says what it looked for
}

func (d Dir) runner(hub string) (string, error) {
	if !ng.IsFileName(hub) {
		return "", fmt.Errorf("lock the runner of %s: it cannot name a hub", hub)
	}
	return filepath.Join(d.path, "runners", hub+lockSuffix), nil
}

// ReserveWorker holds the start of the worker target for an orchestrator until what it returns is closed, and hands count every worker whose start is held.
// Both happen under one lock for the whole Mac, so two starts at once never both miss the other. Nothing is held when count fails.
func (d Dir) ReserveWorker(ctx context.Context, target string, count func(starting []string) error) (reserved io.Closer, err error) {
	if !ng.IsAgentTarget(target) {
		return nil, fmt.Errorf("reserve a worker's start: %s cannot name an agent", target)
	}
	// An agent's own lock is beside these folders, so no name of one meets them.
	counting, err := d.wait(ctx, filepath.Join(d.path, "limits", "workers.lock"))
	if err != nil {
		return nil, fmt.Errorf("reserve the start of %s: %w", target, err)
	}
	defer func() {
		if closeErr := counting.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
			if reserved != nil {
				err = errors.Join(err, reserved.Close())
			}
		}
	}()
	starts := filepath.Join(d.path, startsFolder)
	starting, err := heldIn(starts)
	if err == nil {
		err = count(starting)
	}
	if err == nil {
		reserved, err = d.wait(ctx, filepath.Join(starts, target+lockSuffix))
	}
	if err != nil {
		return nil, fmt.Errorf("reserve the start of %s: %w", target, err)
	}
	return reserved, nil
}

// StartsHeld is every worker whose start ReserveWorker holds now.
func (d Dir) StartsHeld(_ context.Context) ([]string, error) {
	starting, err := heldIn(filepath.Join(d.path, startsFolder))
	if err != nil {
		return nil, fmt.Errorf("list the workers being started: %w", err)
	}
	return starting, nil
}

func heldIn(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err //nolint:wrapcheck // the caller says what it looked for
	}
	var names []string
	for _, entry := range entries {
		name, isLock := strings.CutSuffix(entry.Name(), lockSuffix)
		if !isLock {
			continue
		}
		taken, err := held(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		if taken {
			names = append(names, name)
		}
	}
	return names, nil
}
