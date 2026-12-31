package agent

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// TrackerFiles reads the tracker settings files, from a repo's files or on this Mac, each with its prefix.
type TrackerFiles interface {
	TrackerFiles(ctx context.Context) ([]ng.TrackerFile, error)
	RepoTrackerFiles(repo ng.Repo, files []ng.RepoFile) ([]ng.TrackerFile, error)
}

// Trackers is the trackers' scripts on this Mac, each handed its settings file.
type Trackers interface {
	Get(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) (ng.TicketDetails, error)
	Start(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) error
	Children(ctx context.Context, file ng.TrackerFile, ticket ng.Ticket) ([]ng.TicketChild, error)
}

// Shipped is the files of the trackers ng ships, and how each stands on this Mac.
type Shipped interface {
	Find(ctx context.Context) ([]ng.ShippedFile, error)
}

// Tokens is the user's git token for each host, as gh holds it.
type Tokens interface {
	Token(ctx context.Context, host string) (ng.Secret, error)
}

// Tickets is what a start of an agent that clones a repo works on: the repos' mirrors, the tracker files, the trackers' scripts and how those ng ships stand,
// the token the agent fetches with, and, through Git, the name and email of this Mac's global git config, which the agent commits with.
type Tickets struct {
	Mirrors
	Files    TrackerFiles
	Trackers Trackers
	Seeds    Shipped
	Tokens   Tokens
}

// find decides which file defines each prefix, and asks the tracker for target when it is a ticket and read wants its details,
// so a ticket the tracker cannot give is refused before anything is built.
// Running an outdated tracker's script warns even when it fails, since an outdated script may be why.
func (t Tickets) find(ctx context.Context, target string, repos []ng.Repo, read ng.TicketRead) (ng.TicketLookup, []ng.Diagnostic, error) {
	prefixes, problems, err := t.index(ctx, target, repos)
	if err != nil || ng.Stopped(problems) {
		return ng.TicketLookup{}, problems, err
	}
	// A prefix two files define is the plan's to refuse.
	on, _ := prefixes.TicketOf(target)
	if on == nil {
		return ng.TicketLookup{Prefixes: prefixes}, problems, nil
	}
	seed, unchecked, err := t.seed(ctx, on.Tracker.Tracker)
	if err != nil {
		return ng.TicketLookup{}, problems, err
	}
	if unchecked != nil {
		problems = append(problems, *unchecked)
	}
	lookup := ng.TicketLookup{Prefixes: prefixes, Seed: seed}
	if read != ng.ReadTicketDetails {
		return lookup, problems, nil
	}
	details, err := t.Trackers.Get(ctx, on.Tracker, on.Ticket)
	if outdated := ng.TrackerOutdated(seed); outdated != nil {
		problems = append(problems, *outdated)
	}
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
	lookup.Ticket = &details
	return lookup, problems, err
}

// seed is how the tracker named tracker, as ng ships it, stands on this Mac, and nil when ng ships no such tracker.
// Not being able to look only warns: the script runs all the same.
func (t Tickets) seed(ctx context.Context, tracker string) (*ng.TrackerSeed, *ng.Diagnostic, error) {
	files, err := t.Seeds.Find(ctx)
	unchecked, err := failedWith(ctx, err, ng.Diagnostic{Severity: ng.SeverityWarning, Summary: "ng could not check whether the trackers it ships are outdated on this Mac"})
	if unchecked != nil || err != nil {
		return nil, unchecked, err
	}
	seed, shipped := ng.FindSeed(ng.TrackerSeeds(files), tracker)
	if !shipped {
		return nil, nil, nil
	}
	return &seed, nil, nil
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
	unready, problems, err := t.freshen(ctx, repo, "its tracker files are")
	switch {
	case err != nil:
		return nil, nil, err
	case unready != nil:
		return nil, []ng.Diagnostic{ng.UnknownTarget(target, repo, unready.Summary+": "+unready.Detail, unready.Fix)}, nil
	}
	read, err := t.Git.ReadFiles(ctx, repo.Mirror(t.Dir), ng.TrackerPathspec)
	switch {
	case ctx.Err() != nil:
		return nil, nil, fmt.Errorf("read the tracker files of %s: %w", repo.Name, ctx.Err())
	case err != nil:
		return nil, append(problems, ng.UnknownTarget(target, repo, err.Error(), "ng setup")), nil
	case len(read.TooLarge) > 0:
		// Only the repo can mend a file it holds.
		for _, path := range read.TooLarge {
			problems = append(problems, ng.UnknownTarget(target, repo, ng.FileTooLarge(path, ng.MostRepoTOML).Error(), ""))
		}
		return nil, problems, nil
	}
	found, err := t.Files.RepoTrackerFiles(repo, read.Files)
	if err != nil {
		// Only the repo can mend a file it holds.
		return nil, append(problems, ng.UnknownTarget(target, repo, err.Error(), "")), nil
	}
	return found, problems, nil
}

// readKindFiles reads the files names of the agent's kind in one read, so they are all from one commit of the mirror the start fetched before it.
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
	repo, _ := plan.Agent.MainRepo()
	read, err := t.Git.ReadFiles(ctx, repo.Mirror(t.Dir), pathspecs...)
	if err == nil {
		err = unreadKindFiles(read, pathspecs)
	}
	refused, err := failedWith(ctx, err, ng.Diagnostic{
		Severity: ng.SeverityError,
		Summary:  "ng could not read the files of the kind " + plan.Agent.Kind + " from " + ng.Printable(repo.Name),
	})
	return read.Files, refused, err
}

// unreadKindFiles refuses each file pathspecs name that was not read, since the start would take it for missing.
// A pathspec also matches what is in a folder of its name, which is no file of the kind.
func unreadKindFiles(read ng.FilesRead, pathspecs []string) error {
	var why []string
	for _, file := range read.Unread(ng.MostRepoFile) {
		if slices.Contains(pathspecs, ng.LiteralPathspec(file.Path)) {
			why = append(why, file.Why.Error())
		}
	}
	if len(why) == 0 {
		return nil
	}
	return errors.New(strings.Join(why, "; "))
}

// readKindFolder reads the folder dockerfile was found in, from the mirror of its repo.
func (t Tickets) readKindFolder(ctx context.Context, dockerfile ng.KindFile) (map[string]ng.ImageFile, error) {
	return t.Git.ReadFolder(ctx, dockerfile.Repo.Mirror(t.Dir), path.Dir(dockerfile.Path)+"/") //nolint:wrapcheck // kindImage says what was being read
}

// children asks the tracker of on for every ticket under it, so the kind can be picked. seed is how that tracker, as ng ships it, stands on this Mac.
// Children that cannot be read stop the start, since a wrong kind would set a worker on a whole feature.
func (t Tickets) children(ctx context.Context, on ng.TicketOn, seed *ng.TrackerSeed) ([]ng.TicketChild, *ng.Diagnostic, error) {
	children, err := t.Trackers.Children(ctx, on.Tracker, on.Ticket)
	failed := ng.ChildrenUnread(on, seed)
	if errors.Is(err, ng.ErrTrackerNotInstalled) {
		failed = ng.TrackerNotInstalled(on.Tracker.Tracker)
	}
	refused, err := failedWith(ctx, err, failed)
	return children, refused, err
}
