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

// Tokens is the user's git token for each host, as gh holds it.
type Tokens interface {
	Token(ctx context.Context, host string) (ng.Secret, error)
}

// Tickets is what a start on a ticket works on: the repos' mirrors, the tracker files, the trackers' scripts, and the token the agent fetches with.
type Tickets struct {
	Git Git
	// MirrorsDir holds the mirrors, and is empty when the home directory is not known.
	MirrorsDir string
	Files      TrackerFiles
	Trackers   Trackers
	Tokens     Tokens
}

// find decides which file defines each prefix, and asks the tracker for target when it is a ticket,
// so a ticket the tracker cannot give is refused before anything is built.
func (t Tickets) find(ctx context.Context, target string, repos []ng.Repo) (ng.TrackerIndex, ng.TicketDetails, []ng.Diagnostic, error) {
	prefixes, problems, err := t.index(ctx, target, repos)
	if err != nil || ng.Stopped(problems) {
		return ng.TrackerIndex{}, ng.TicketDetails{}, problems, err
	}
	// A prefix two files define is the plan's to refuse.
	on, _ := prefixes.TicketOf(target)
	if on == nil {
		return prefixes, ng.TicketDetails{}, problems, nil
	}
	details, err := t.Trackers.Get(ctx, on.Tracker, on.Ticket)
	refused, err := trackerFailed(ctx, err, ng.Diagnostic{
		Severity: ng.SeverityError,
		Summary:  on.Tracker.Tracker + " could not get " + on.Ticket.String(),
		Fix:      "check " + on.Ticket.String() + " exists, and the settings in " + on.Tracker.Where(),
	})
	if refused != nil {
		problems = append(problems, *refused)
	}
	return prefixes, details, problems, err
}

// token is the user's gh token for the checkout's host, which the agent fetches and pushes with.
// One gh cannot give refuses the start before anything is made, as a missing login does.
func (t Tickets) token(ctx context.Context, checkout ng.Checkout) (ng.Secret, *ng.Diagnostic, error) {
	host := checkout.Repo.Host()
	token, err := t.Tokens.Token(ctx, host)
	switch {
	case err == nil:
		return token, nil, nil
	case ctx.Err() != nil:
		return ng.Secret{}, nil, fmt.Errorf("read the gh token: %w", ctx.Err())
	}
	return ng.Secret{}, &ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotAuthenticated,
		Summary:  "gh has no token for " + host + ", which the agent needs to fetch " + checkout.Repo.Name,
		Detail:   ng.Printable(err.Error()),
		Fix:      "gh auth login --hostname " + host,
	}, nil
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
// A repo whose tracker files cannot be read refuses target, which may be its ticket.
func (t Tickets) index(ctx context.Context, target string, repos []ng.Repo) (ng.TrackerIndex, []ng.Diagnostic, error) {
	var (
		files    []ng.TrackerFile
		problems []ng.Diagnostic
	)
	for _, repo := range repos {
		found, problem, err := t.repoFiles(ctx, target, repo)
		if err != nil {
			return ng.TrackerIndex{}, nil, err
		}
		files, problems = append(files, found...), append(problems, problem...)
	}
	onMac, err := t.Files.TrackerFiles(ctx)
	if err != nil {
		return ng.TrackerIndex{}, nil, fmt.Errorf("read the tracker files: %w", err)
	}
	return ng.IndexTrackers(append(files, onMac...)), problems, nil
}

// repoFiles reads the repo's tracker files from its mirror, once it is known to be the repo's.
// The mirror is fetched first, so a prefix pushed a minute ago is known; one that cannot be fetched, as offline, is read as it was.
func (t Tickets) repoFiles(ctx context.Context, target string, repo ng.Repo) ([]ng.TrackerFile, []ng.Diagnostic, error) {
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
	if unready := mirror.Unready(); unready != nil {
		return nil, []ng.Diagnostic{ng.UnknownTarget(target, repo, unready.Summary+": "+unready.Detail, unready.Fix)}, nil
	}
	var problems []ng.Diagnostic
	if err := t.Git.Fetch(ctx, mirror.Mirror.Dir); err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("fetch the mirror of %s: %w", repo.Name, ctx.Err())
		}
		problems = append(problems, ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Reason:   ng.ReasonCheckFailed,
			Summary:  ng.Printable(repo.Name) + " could not be fetched, so its tracker files are read as last fetched",
			Detail:   ng.Printable(err.Error()),
		})
	}
	read, err := t.Git.ReadFiles(ctx, mirror.Mirror.Dir, ng.TrackerPathspec)
	switch {
	case ctx.Err() != nil:
		return nil, nil, fmt.Errorf("read the tracker files of %s: %w", repo.Name, ctx.Err())
	case err != nil:
		return nil, append(problems, ng.UnknownTarget(target, repo, err.Error(), "ng setup")), nil
	}
	found, err := t.Files.RepoTrackerFiles(repo, read)
	if err != nil {
		// Only the repo can mend a file it holds.
		return nil, append(problems, ng.UnknownTarget(target, repo, err.Error(), "")), nil
	}
	return found, problems, nil
}
