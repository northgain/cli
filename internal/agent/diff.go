package agent

import (
	"context"
	"strings"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// diffParts is how many parts each repo's share of mostPrinted is split into: commits, uncommitted changes, untracked files.
const diffParts = 3

// Diff reads, for each repo an agent clones, its commits not on the default branch and its changes not committed,
// without starting or waking it.
type Diff struct {
	Kinds      Kinds
	Containers Containers
	Readers    Readers
	ReaderList ReaderList
	Secrets    Secrets
	// Harnesses is every harness ng supports, each of whose logins is redacted.
	Harnesses []ng.Harness
	Now       func() time.Time
}

// DiffInput is the agent to read.
type DiffInput struct {
	Target string
}

// DiffResult is what each repo of the agent holds that its default branch does not, in the agent's order, safe to print.
type DiffResult struct {
	Agent ng.Agent
	Repos []ng.RepoDiff
	// Diagnostics is why the agent could not be read, or a warning naming a repo, or a part of one, that could not be.
	Diagnostics []ng.Diagnostic
}

// Run reads each repo in turn, each within its own time and an even share of the size limit, so one repo never crowds out the rest.
func (d Diff) Run(ctx context.Context, in DiffInput) (DiffResult, error) {
	r := reading(d)
	found, refused, err := r.find(ctx, in.Target)
	if err != nil || refused != nil {
		return DiffResult{Diagnostics: listed(refused)}, err
	}
	result := DiffResult{Agent: found.agent}
	clones := found.agent.Clones()
	if len(clones) == 0 {
		result.Diagnostics = append(result.Diagnostics, noRepos(found.agent))
		return result, nil
	}
	part := mostPrinted / len(clones) / diffParts
	for _, clone := range clones {
		repo, diagnostics, err := d.repo(ctx, r, found, clone, part)
		result.Diagnostics = append(result.Diagnostics, diagnostics...)
		if ctx.Err() != nil {
			return result, err
		}
		if repo != nil {
			result.Repos = append(result.Repos, *repo)
		}
	}
	return result, nil
}

// repo reads one clone's changes, or says why they could not be read. Only a cancelled run is an error.
func (d Diff) repo(ctx context.Context, r reading, found readable, clone ng.Clone, part int) (*ng.RepoDiff, []ng.Diagnostic, error) {
	read := ng.ReadSpec{Container: found.agent.Container(), Dir: clone.Dir, Command: ng.DiffRead([]ng.Clone{clone}, part)}
	folder := copied{folder: strings.TrimPrefix(clone.Dir, ng.AgentHome+"/")}
	printed, left, diagnostics, err := r.run(ctx, found, read, folder)
	switch cannot := lacksProgram(found.agent, "repos", err); {
	case cannot != nil:
		return nil, append(diagnostics, *cannot), nil
	case err != nil:
		return nil, append(diagnostics, repoUnread(clone, err.Error())), err
	case ng.InGit(left.CutAt):
		return nil, append(diagnostics, tooLargeStopped(found.agent, "history of "+clone.Repo.Name)), nil
	}
	diffs, err := ng.ParseDiffs(printed, []ng.Clone{clone})
	if err != nil {
		return nil, append(diagnostics, repoUnread(clone, err.Error())), nil
	}
	diff := diffs[0]
	if left.CutAt != "" {
		// Files past the copy's limit are missing from the reader, so git would count them as deleted.
		diff.Uncommitted, diff.Untracked = ng.DiffPart{}, ng.DiffPart{}
		diagnostics = append(diagnostics, treeTooLarge(found.agent, clone))
	}
	for _, part := range []*ng.DiffPart{&diff.Commits, &diff.Uncommitted, &diff.Untracked} {
		part.Failed = ng.Redact(part.Failed, found.secrets)
	}
	diff.Commits.Text = ng.Redact(diff.Commits.Text, found.secrets)
	diff.Uncommitted.Text = ng.Redact(diff.Uncommitted.Text, found.secrets)
	// Each name is redacted on its own, because redacting drops the NUL that ends it.
	names := strings.Split(diff.Untracked.Text, "\x00")
	for i, name := range names {
		names[i] = ng.Redact(name, found.secrets)
	}
	diff.Untracked.Text = strings.Join(names, "\x00")
	diff.Default = ng.Redact(diff.Default, found.secrets)
	return &diff, diagnostics, nil
}

func noRepos(agent ng.Agent) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonNotFound,
		Summary:  agent.Named() + " clones no repo, so it has no changes to show",
	}
}

func repoUnread(clone ng.Clone, detail string) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "ng could not read the changes in " + clone.Repo.Name,
		Detail:   detail,
	}
}

func treeTooLarge(agent ng.Agent, clone ng.Clone) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonUnusable,
		Summary:  "The files of " + clone.Repo.Name + " are too large to read while " + agent.Named() + " is stopped, so only its commits are shown",
		Detail:   copyLimit(),
		Fix:      agent.StartCommand() + ", then run this again",
	}
}
