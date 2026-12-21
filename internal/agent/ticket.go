package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Mirrors is git, acting on the mirror of a repo the settings file lists.
type Mirrors interface {
	Fetch(ctx context.Context, dir string) error
	ReadFiles(ctx context.Context, dir, pathspec string) ([]ng.RepoFile, error)
}

// TrackerFiles reads the tracker settings files, from a repo's files or on this Mac, each with its prefix.
type TrackerFiles interface {
	TrackerFiles(ctx context.Context) ([]ng.TrackerFile, error)
	RepoTrackerFiles(repo ng.Repo, files []ng.RepoFile) ([]ng.TrackerFile, error)
}

// Trackers is the trackers' scripts on this Mac, each handed its settings file.
type Trackers interface {
	Get(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) (ng.TicketDetails, error)
	Start(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) error
}

// Tickets is what a start on a ticket works on: the repos' mirrors, the tracker files, and the trackers' scripts.
type Tickets struct {
	Mirrors Mirrors
	// MirrorsDir holds the mirrors, and is empty when the home directory is not known.
	MirrorsDir string
	Files      TrackerFiles
	Trackers   Trackers
}

// index decides which file defines each prefix, from every listed repo and this Mac.
// Each mirror is fetched first, so a prefix pushed a minute ago is known. A repo ng cannot read is refused,
// since the prefix may be its own.
func (t Tickets) index(ctx context.Context, repos []ng.Repo) (ng.TrackerIndex, *ng.Diagnostic, error) {
	var files []ng.TrackerFile
	for _, repo := range repos {
		found, refused, err := t.repoFiles(ctx, repo)
		if err != nil || refused != nil {
			return ng.TrackerIndex{}, refused, err
		}
		files = append(files, found...)
	}
	onMac, err := t.Files.TrackerFiles(ctx)
	if err != nil {
		return ng.TrackerIndex{}, nil, fmt.Errorf("read the tracker files: %w", err)
	}
	return ng.IndexTrackers(append(files, onMac...)), nil, nil
}

func (t Tickets) repoFiles(ctx context.Context, repo ng.Repo) ([]ng.TrackerFile, *ng.Diagnostic, error) {
	unread := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "The tracker files of " + ng.Printable(repo.Name) + " could not be read",
		Fix:      "ng setup",
	}
	if t.MirrorsDir == "" {
		unread.Detail = "the home directory is not known, so ng has no mirrors"
		return nil, &unread, nil
	}
	dir := repo.Mirror(t.MirrorsDir)
	err := t.Mirrors.Fetch(ctx, dir)
	var read []ng.RepoFile
	if err == nil {
		read, err = t.Mirrors.ReadFiles(ctx, dir, ng.TrackerPathspec)
	}
	switch {
	case ctx.Err() != nil:
		return nil, nil, fmt.Errorf("read the tracker files of %s: %w", repo.Name, ctx.Err())
	case err != nil:
		unread.Detail = ng.Printable(err.Error())
		return nil, &unread, nil
	}
	found, err := t.Files.RepoTrackerFiles(repo, read)
	if err != nil {
		// Only the repo can fix a file it holds, so ng setup would not help.
		unread.Detail, unread.Fix = ng.Printable(err.Error()), ""
		return nil, &unread, nil
	}
	return found, nil, nil
}
