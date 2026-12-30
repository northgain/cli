package agent

import (
	"context"
	"fmt"
	"io"

	"github.com/northgain/cli/internal/ng"
)

// Git is the git program on this Mac, acting on the mirror of a repo the settings file lists, and its global config.
type Git interface {
	// MirrorOrigin reports whether anything is at dir, and the address the mirror there came from, empty when it is no mirror.
	MirrorOrigin(ctx context.Context, dir string) (origin string, occupied bool, err error)
	Fetch(ctx context.Context, dir string) error
	ReadFiles(ctx context.Context, dir string, pathspecs ...string) ([]ng.RepoFile, error)
	// ReadFolder reads every file under folder, each by its path there.
	ReadFolder(ctx context.Context, dir, folder string) (map[string]ng.ImageFile, error)
	// Identity is the name and email of the global config, either empty when it sets none.
	Identity(ctx context.Context) (ng.GitIdentity, error)
}

// MirrorLocks holds one lock for each repo's mirror, so only one ng fetches it at a time.
type MirrorLocks interface {
	// TakeMirror waits for the lock, and fails when the wait ends or the lock cannot be taken.
	TakeMirror(ctx context.Context, repo ng.Repo) (release io.Closer, err error)
}

// Mirrors is the mirrors on this Mac of the repos agents clone, git, which reads them, and the locks that keep a change to one at a time.
type Mirrors struct {
	Git   Git
	Locks MirrorLocks
	// Dir holds the mirrors, and is empty when the home directory is not known.
	Dir string
}

// freshen looks at the repo's mirror and fetches it. unready is why it cannot be read from.
// One that cannot be fetched, as offline, only warns that reads, such as "its files are", come from the last fetch.
func (m Mirrors) freshen(ctx context.Context, repo ng.Repo, reads string) (unready *ng.Diagnostic, warnings []ng.Diagnostic, err error) {
	var (
		origin   string
		occupied bool
		lookErr  error
	)
	if m.Dir != "" {
		origin, occupied, lookErr = m.Git.MirrorOrigin(ctx, repo.Mirror(m.Dir))
	}
	if ctx.Err() != nil {
		return nil, nil, fmt.Errorf("look at the mirror: %w", ctx.Err())
	}
	found := ng.FoundMirror(repo, m.Dir, origin, occupied, lookErr)
	if unready := found.Unready(); unready != nil {
		return unready, nil, nil
	}
	if err := m.fetch(ctx, repo, found.Mirror.Dir); err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("fetch the mirror of %s: %w", repo.Name, ctx.Err())
		}
		warnings = append(warnings, ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Reason:   ng.ReasonCheckFailed,
			Summary:  ng.Printable(repo.Name) + " could not be fetched, so " + reads + " read as last fetched",
			Detail:   ng.Printable(err.Error()),
		})
	}
	return nil, warnings, nil
}

// freshenAll readies the mirrors an agent on a name clones from, reporting every one that cannot be.
func (m Mirrors) freshenAll(ctx context.Context, repos []ng.Repo) ([]ng.Diagnostic, error) {
	var problems []ng.Diagnostic
	for _, repo := range repos {
		unready, warnings, err := m.freshen(ctx, repo, "its files are")
		if err != nil {
			return problems, err
		}
		problems = append(append(problems, warnings...), listed(unready)...)
	}
	return problems, nil
}

// fetch brings the repo's mirror up to date, holding its lock so no other ng fetches it at the same time.
func (m Mirrors) fetch(ctx context.Context, repo ng.Repo, dir string) (err error) {
	release, err := m.Locks.TakeMirror(ctx, repo)
	if err != nil {
		return err //nolint:wrapcheck // the lock names the repo
	}
	defer unlock(release, &err)
	return m.Git.Fetch(ctx, dir) //nolint:wrapcheck // the caller names the repo
}
