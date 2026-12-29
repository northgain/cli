package setup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Releases is where ng is released.
type Releases interface {
	// Latest is the tag of the newest release.
	Latest(ctx context.Context) (tag string, err error)
	// Download returns one file of the release of version.
	Download(ctx context.Context, version ng.Version, file string) ([]byte, error)
}

// Binary is the ng program installed on this Mac.
type Binary interface {
	// Path is the file of the ng that runs.
	Path(ctx context.Context) (string, error)
	// Stage writes content as a program in the folder that holds path, and says where.
	// A folder ng cannot write to fails with fs.ErrPermission.
	Stage(ctx context.Context, path string, content []byte) (staged string, err error)
	// Version is what the program at path prints for ng version.
	Version(ctx context.Context, path string) (string, error)
	// Replace moves staged over path in one step, so path is always a whole program.
	Replace(ctx context.Context, staged, path string) error
	// Discard removes staged, and is done when it is already gone.
	Discard(ctx context.Context, staged string) error
}

// A new program takes far less to print its version, even on a first run the Mac scans.
const versionTimeout = 30 * time.Second

// Update installs the latest release of ng over the one that runs.
// VersionTimeout is how long the new program may take to print its version, and is 30 seconds when zero.
type Update struct {
	Releases       Releases
	Binary         Binary
	VersionTimeout time.Duration
}

// UpdateInput is the version of the ng that runs.
type UpdateInput struct {
	Version string
}

// UpdateResult is one run of update.
type UpdateResult struct {
	// Path is the file of the ng that runs, which an update replaces.
	Path   string
	Before string
	// After is the version installed now, which is Before when nothing changed.
	After   string
	Updated bool
	// Diagnostics is why ng was left as it was.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the update.
func (r UpdateResult) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}

// Run downloads the latest release when it is newer, checks its sum and that it runs, then moves it over the ng that runs.
// A problem it can explain is a diagnostic in the result, and every problem leaves the installed ng as it was.
func (u Update) Run(ctx context.Context, in UpdateInput) (UpdateResult, error) {
	path, err := u.Binary.Path(ctx)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("find this program's file: %w", err)
	}
	result := UpdateResult{Path: path, Before: in.Version, After: in.Version}
	running, refused := ng.RunningRelease(in.Version)
	if refused != nil {
		result.Diagnostics = []ng.Diagnostic{*refused}
		return result, nil
	}
	latest, err := u.Releases.Latest(ctx)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("find the latest release: %w", err)
	}
	newest, install, refused := ng.PlanUpdate(running, latest)
	switch {
	case refused != nil:
		result.Diagnostics = []ng.Diagnostic{*refused}
		return result, nil
	case !install:
		return result, nil
	}
	binary, refused, err := u.download(ctx, newest)
	if err != nil {
		return UpdateResult{}, err
	}
	if refused == nil {
		refused, err = u.put(ctx, newest, binary, path)
	}
	if refused != nil {
		// put may also fail to remove what it staged, and that error must not hide why ng was left as it was.
		result.Diagnostics = []ng.Diagnostic{*refused}
		return result, err
	}
	if err != nil {
		return UpdateResult{}, err
	}
	result.After, result.Updated = newest.String(), true
	return result, nil
}

// download returns the binary of the release of version, once its sum is the one the release gives.
func (u Update) download(ctx context.Context, version ng.Version) (binary []byte, refused *ng.Diagnostic, err error) {
	checksums, err := u.Releases.Download(ctx, version, ng.ReleaseChecksums)
	if err != nil {
		return nil, nil, fmt.Errorf("download %s: %w", ng.ReleaseChecksums, err)
	}
	binary, err = u.Releases.Download(ctx, version, ng.ReleaseBinary)
	if err != nil {
		return nil, nil, fmt.Errorf("download %s: %w", ng.ReleaseBinary, err)
	}
	return binary, ng.CheckDownload(binary, string(checksums), version), nil
}

// put stages binary beside path, checks it runs as the release of version, and moves it over path.
// What it staged is gone however it ends, since Discard is done once a move took it.
func (u Update) put(ctx context.Context, version ng.Version, binary []byte, path string) (refused *ng.Diagnostic, err error) {
	staged, err := u.Binary.Stage(ctx, path, binary)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return cannotWrite(path, err), nil
	case err != nil:
		return nil, fmt.Errorf("stage ng %s: %w", version, err)
	}
	defer func() {
		// A cancelled run still removes what it staged.
		if discardErr := u.Binary.Discard(context.WithoutCancel(ctx), staged); discardErr != nil {
			err = errors.Join(err, fmt.Errorf("remove %s: %w", staged, discardErr))
		}
	}()
	wait := cmp.Or(u.VersionTimeout, versionTimeout)
	running, stop := context.WithTimeout(ctx, wait)
	said, err := u.Binary.Version(running, staged)
	timedOut := errors.Is(running.Err(), context.DeadlineExceeded)
	stop()
	switch {
	case ctx.Err() != nil:
		return nil, fmt.Errorf("run ng %s: %w", version, errors.Join(ctx.Err(), err))
	case timedOut:
		err = fmt.Errorf("it printed no version within %s", wait)
	}
	if err != nil {
		return &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonUnusable,
			Summary:  "ng " + version.String() + " does not run on this Mac, so ng update leaves ng as it is",
			Detail:   ng.Printable(err.Error()),
		}, nil
	}
	if refused := ng.CheckVersionSaid(said, version); refused != nil {
		return refused, nil
	}
	err = u.Binary.Replace(ctx, staged, path)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return cannotWrite(path, err), nil
	case err != nil:
		return nil, fmt.Errorf("install ng %s: %w", version, err)
	}
	return nil, nil
}

func cannotWrite(path string, err error) *ng.Diagnostic {
	return &ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  "ng cannot write to " + filepath.Dir(path) + ", where it is installed",
		Detail:   err.Error(),
		Fix:      "sudo " + ng.ShellWord(path) + " update",
	}
}
