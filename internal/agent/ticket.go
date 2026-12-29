package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"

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

// Tickets is what a start on a ticket works on: the repos' mirrors, the tracker files, the trackers' scripts, the token the agent fetches with,
// and, through Git, the name and email of this Mac's global git config, which the agent commits with.
type Tickets struct {
	Git   Git
	Locks MirrorLocks
	// MirrorsDir holds the mirrors, and is empty when the home directory is not known.
	MirrorsDir string
	Files      TrackerFiles
	Trackers   Trackers
	Tokens     Tokens
}

// find decides which file defines each prefix, and asks the tracker for target when it is a ticket and read wants its details,
// so a ticket the tracker cannot give is refused before anything is built.
func (t Tickets) find(ctx context.Context, target string, repos []ng.Repo, read ng.TicketRead) (ng.TicketLookup, []ng.Diagnostic, error) {
	prefixes, problems, err := t.index(ctx, target, repos)
	if err != nil || ng.Stopped(problems) {
		return ng.TicketLookup{}, problems, err
	}
	// A prefix two files define is the plan's to refuse.
	on, _ := prefixes.TicketOf(target)
	if on == nil || read != ng.ReadTicketDetails {
		return ng.TicketLookup{Prefixes: prefixes}, problems, nil
	}
	details, err := t.Trackers.Get(ctx, on.Tracker, on.Ticket)
	failed := ng.Diagnostic{
		Severity: ng.SeverityError,
		Summary:  on.Tracker.Tracker + " could not get " + on.Ticket.String(),
		Fix:      "check " + on.Ticket.String() + " exists, and the settings in " + on.Tracker.Where(),
	}
	if errors.Is(err, ng.ErrTrackerNotInstalled) {
		failed = ng.TrackerNotInstalled(on.Tracker.Tracker)
	}
	refused, err := failedWith(ctx, err, failed)
	if refused != nil {
		problems = append(problems, *refused)
	}
	return ng.TicketLookup{Prefixes: prefixes, Ticket: &details}, problems, err
}

// token is the user's gh token for repo's host, which the agent fetches and pushes with.
// One gh cannot give refuses the start before anything is made, as a missing login does.
func (t Tickets) token(ctx context.Context, repo ng.Repo) (ng.Secret, *ng.Diagnostic, error) {
	token, err := t.Tokens.Token(ctx, repo.Host())
	refused, err := failedWith(ctx, err, ng.NoGitToken(repo))
	return token, refused, err
}

// failedWith is failed, with the program's own words, when err is the program's, or err itself when the run was cancelled.
// failed's Reason is CheckFailed when it names none. The words may be what a ticket's author wrote, so none of them may drive the terminal.
func failedWith(ctx context.Context, err error, failed ng.Diagnostic) (*ng.Diagnostic, error) {
	switch {
	case err == nil:
		return nil, nil
	case ctx.Err() != nil:
		return nil, err
	}
	if failed.Reason == "" {
		failed.Reason = ng.ReasonCheckFailed
	}
	failed.Detail = ng.Printable(err.Error())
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
	if err := t.fetch(ctx, repo, mirror.Mirror.Dir); err != nil {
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

// readKindFiles reads the files names of the agent's kind in one read, so they are all from one commit of the mirror the start fetched as it looked the ticket up.
// A mirror that cannot be read refuses the start, since its agent would quietly work from another file.
func (t Tickets) readKindFiles(ctx context.Context, plan ng.StartPlan, names []string) ([]ng.RepoFile, *ng.Diagnostic, error) {
	if len(plan.KindDirs) == 0 {
		return nil, nil, nil
	}
	pathspecs := make([]string, 0, len(plan.KindDirs)*len(names))
	for _, dir := range plan.KindDirs {
		for _, name := range names {
			pathspecs = append(pathspecs, ng.LiteralPathspec(dir.Path+name))
		}
	}
	repo := plan.Agent.Checkout.Repo
	read, err := t.Git.ReadFiles(ctx, repo.Mirror(t.MirrorsDir), pathspecs...)
	refused, err := failedWith(ctx, err, ng.Diagnostic{
		Severity: ng.SeverityError,
		Summary:  "ng could not read the files of the kind " + plan.Agent.Kind + " from " + ng.Printable(repo.Name),
	})
	return read, refused, err
}

// readKindFolder reads the folder dockerfile was found in, from the mirror of its repo.
func (t Tickets) readKindFolder(ctx context.Context, dockerfile ng.KindFile) (map[string]ng.ImageFile, error) {
	return t.Git.ReadFolder(ctx, dockerfile.Repo.Mirror(t.MirrorsDir), path.Dir(dockerfile.Path)+"/") //nolint:wrapcheck // kindImage says what was being read
}

// fetch brings the repo's mirror up to date, holding its lock so no other ng fetches it at the same time.
func (t Tickets) fetch(ctx context.Context, repo ng.Repo, dir string) (err error) {
	release, err := t.Locks.TakeMirror(ctx, repo)
	if err != nil {
		return err //nolint:wrapcheck // the lock names the repo
	}
	defer unlock(release, &err)
	return t.Git.Fetch(ctx, dir) //nolint:wrapcheck // the caller names the repo
}
