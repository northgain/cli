package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Git is the git program, acting on the mirror of a repo the settings file lists.
type Git interface {
	// MirrorOrigin reports whether anything is at dir, and the address the mirror there came from, empty when it is no mirror.
	MirrorOrigin(ctx context.Context, dir string) (origin string, occupied bool, err error)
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
	Git Git
	// MirrorsDir holds the mirrors, and is empty when the home directory is not known.
	MirrorsDir string
	Files      TrackerFiles
	Trackers   Trackers
}

// find decides which file defines each prefix, and asks the tracker for target when it is a ticket,
// so a ticket the tracker cannot give is refused before anything is built.
func (t Tickets) find(ctx context.Context, target string, repos []ng.Repo) (ng.TrackerIndex, *ng.Diagnostic, error) {
	prefixes, refused, err := t.index(ctx, repos)
	if err != nil || refused != nil {
		return ng.TrackerIndex{}, refused, err
	}
	// A prefix two files define is the plan's to refuse.
	on, _ := prefixes.TicketOf(target)
	if on == nil {
		return prefixes, nil, nil
	}
	_, err = t.Trackers.Get(ctx, on.Tracker, on.Ticket)
	refused, err = trackerFailed(ctx, err, ng.Diagnostic{
		Severity: ng.SeverityError,
		Summary:  on.Tracker.Tracker + " could not get " + on.Ticket.String(),
		Fix:      "check " + on.Ticket.String() + " exists, and the settings in " + on.Tracker.Where(),
	})
	return prefixes, refused, err
}

// trackerFailed is failed, with the script's own words, when err is the tracker's, or err itself when the run was cancelled.
// The script's words may be what a ticket's author wrote, so none of them may drive the terminal.
func trackerFailed(ctx context.Context, err error, failed ng.Diagnostic) (*ng.Diagnostic, error) {
	switch {
	case err == nil:
		return nil, nil
	case ctx.Err() != nil:
		return nil, err
	}
	failed.Reason, failed.Detail = ng.ReasonCheckFailed, ng.Printable(err.Error())
	return &failed, nil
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

// repoFiles reads the repo's tracker files from its mirror, once it is known to be the repo's and is fetched.
func (t Tickets) repoFiles(ctx context.Context, repo ng.Repo) ([]ng.TrackerFile, *ng.Diagnostic, error) {
	var (
		origin   string
		occupied bool
		err      error
	)
	if t.MirrorsDir != "" {
		origin, occupied, err = t.Git.MirrorOrigin(ctx, repo.Mirror(t.MirrorsDir))
	}
	if ctx.Err() != nil {
		return nil, nil, fmt.Errorf("look at the mirror: %w", ctx.Err())
	}
	mirror := ng.FoundMirror(repo, t.MirrorsDir, origin, occupied, err)
	if refused := mirror.Unready(); refused != nil {
		return nil, refused, nil
	}
	unread := ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "The tracker files of " + ng.Printable(repo.Name) + " could not be read",
	}
	err = t.Git.Fetch(ctx, mirror.Mirror.Dir)
	var read []ng.RepoFile
	if err == nil {
		read, err = t.Git.ReadFiles(ctx, mirror.Mirror.Dir, ng.TrackerPathspec)
	}
	switch {
	case ctx.Err() != nil:
		return nil, nil, fmt.Errorf("read the tracker files of %s: %w", repo.Name, ctx.Err())
	case err != nil:
		unread.Detail = ng.Printable(err.Error())
		unread.Fix = "run this again; if it fails the same way, ng setup checks each repo's mirror"
		return nil, &unread, nil
	}
	found, err := t.Files.RepoTrackerFiles(repo, read)
	if err != nil {
		unread.Detail = ng.Printable(err.Error())
		return nil, &unread, nil
	}
	return found, nil, nil
}
