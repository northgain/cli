package setup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/northgain/cli/internal/ng"
)

// Releases is where ng is released.
type Releases interface {
	// Latest is the tag of the newest release.
	Latest(ctx context.Context) (tag string, err error)
	// Download returns one file of the release tagged tag.
	Download(ctx context.Context, tag, file string) ([]byte, error)
}

// Binary is the ng program installed on this Mac.
type Binary interface {
	// Stage writes content as a program in the folder that holds path, and says where.
	// A folder ng cannot write to fails with fs.ErrPermission.
	Stage(ctx context.Context, path string, content []byte) (staged string, err error)
	// Version is what the program at path prints for ng version.
	Version(ctx context.Context, path string) (string, error)
	// Replace moves staged over path in one step, so path is always a whole program.
	Replace(ctx context.Context, staged, path string) error
	Discard(ctx context.Context, staged string) error
}

// Update installs the latest release of ng over the one that runs.
type Update struct {
	Releases Releases
	Binary   Binary
}

// UpdateInput is the version of the ng that runs, and the path of its program.
type UpdateInput struct {
	Version string
	Path    string
}

// UpdateResult is one run of update.
type UpdateResult struct {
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

// Run downloads the latest release when it is newer, checks its sum and that it runs, then moves it over in.Path.
// A problem it can explain is a diagnostic in the result, and every problem leaves the installed ng as it was.
func (u Update) Run(ctx context.Context, in UpdateInput) (UpdateResult, error) {
	result := UpdateResult{Path: in.Path, Before: in.Version, After: in.Version}
	running, refused := ng.RunningRelease(in.Version)
	if refused != nil {
		result.Diagnostics = []ng.Diagnostic{*refused}
		return result, nil
	}
	latest, err := u.Releases.Latest(ctx)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("find the latest release: %w", err)
	}
	install, refused := ng.PlanUpdate(running, latest)
	switch {
	case refused != nil:
		result.Diagnostics = []ng.Diagnostic{*refused}
		return result, nil
	case !install:
		return result, nil
	}
	refused, err = u.install(ctx, latest, in.Path)
	switch {
	case err != nil:
		return UpdateResult{}, err
	case refused != nil:
		result.Diagnostics = []ng.Diagnostic{*refused}
		return result, nil
	}
	result.After, result.Updated = latest, true
	return result, nil
}

// install puts the release tagged tag at path, and leaves nothing staged behind, however it ends.
func (u Update) install(ctx context.Context, tag, path string) (refused *ng.Diagnostic, err error) {
	checksums, err := u.Releases.Download(ctx, tag, ng.ReleaseChecksums)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", ng.ReleaseChecksums, err)
	}
	binary, err := u.Releases.Download(ctx, tag, ng.ReleaseBinary)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", ng.ReleaseBinary, err)
	}
	if refused := ng.CheckDownload(binary, string(checksums), tag); refused != nil {
		return refused, nil
	}
	staged, err := u.Binary.Stage(ctx, path, binary)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return cannotWrite(path, err), nil
	case err != nil:
		return nil, fmt.Errorf("stage ng %s: %w", tag, err)
	}
	moved := false
	defer func() {
		if moved {
			return
		}
		// A cancelled run still removes what it staged.
		if discardErr := u.Binary.Discard(context.WithoutCancel(ctx), staged); discardErr != nil {
			err = errors.Join(err, fmt.Errorf("remove %s: %w", staged, discardErr))
		}
	}()
	said, err := u.Binary.Version(ctx, staged)
	switch {
	case err != nil:
		return &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonUnusable,
			Summary:  "ng " + tag + " does not run on this Mac, so ng update leaves ng as it is",
			Detail:   err.Error(),
		}, nil
	case said != ng.VersionLine(tag):
		return &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonUnusable,
			Summary:  "The download of ng " + tag + " says it is another version, so ng update leaves ng as it is",
			Detail:   "ng version says " + ng.Printable(said) + ", not " + ng.VersionLine(tag),
		}, nil
	}
	err = u.Binary.Replace(ctx, staged, path)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return cannotWrite(path, err), nil
	case err != nil:
		return nil, fmt.Errorf("install ng %s: %w", tag, err)
	}
	moved = true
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
