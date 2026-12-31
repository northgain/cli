package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// diffParts is how many parts each repo's share of mostPrinted is split into: commits, uncommitted changes, untracked files.
const diffParts = 3

// Diff reads, for each repo an agent clones, its commits not on the default branch and its changes not committed,
// without starting or waking it.
type Diff struct {
	Reading Reading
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
	found, diagnostics, err := d.Reading.find(ctx, in.Target)
	result := DiffResult{Agent: found.agent, Diagnostics: diagnostics}
	if err != nil || ng.Stopped(diagnostics) {
		return result, err
	}
	clones := found.agent.Clones()
	if len(clones) == 0 {
		result.Diagnostics = append(result.Diagnostics, noRepos(found.agent))
		return result, nil
	}
	share := mostPrinted / len(clones) / diffParts
	for _, clone := range clones {
		repo, diagnostics := readRepo(ctx, d.Reading, found, clone, share)
		result.Diagnostics = append(result.Diagnostics, diagnostics...)
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("read the changes of %s: %w", found.agent.Named(), err)
		}
		if repo != nil {
			result.Repos = append(result.Repos, *repo)
		}
	}
	return result, nil
}

// readRepo reads one clone's changes, or says why they could not be read.
func readRepo(ctx context.Context, r Reading, found readTarget, clone ng.Clone, share int) (*ng.RepoDiff, []ng.Diagnostic) {
	read := ng.ReadSpec{Container: found.agent.Container(), Dir: clone.Dir, Command: ng.DiffRead(clone.Dir, share)}
	history := "history of " + clone.Repo.Name
	copying := toCopy{folder: strings.TrimPrefix(clone.Dir, ng.AgentHome+"/"), mayCut: true, tooLarge: history}
	printed, cutAt, diagnostics, err := r.run(ctx, found, read, copying)
	switch cannot := lacksProgram(found.agent, "repos", err); {
	case cannot != nil:
		return nil, append(diagnostics, *cannot)
	case err != nil:
		return nil, append(diagnostics, repoUnread(clone, err.Error()))
	case ng.Stopped(diagnostics):
		return nil, diagnostics
	}
	diff, err := ng.ParseDiff(printed, clone)
	if err != nil {
		return nil, append(diagnostics, repoUnread(clone, ng.Redact(err.Error(), found.secrets)))
	}
	if cutAt != "" {
		// Docker may copy a folder past the limit before .git, which leaves git nothing to read.
		if diff.Commits.Failed != "" {
			return nil, append(diagnostics, tooLargeToCopy(found.agent, ng.SeverityError, "The "+history+" is too large to read while "+found.agent.Named()+" is stopped"))
		}
		// Files past the copy's limit are missing from the reader, so git would count them as deleted.
		diff.Uncommitted, diff.Untracked = ng.DiffPart{}, ng.Untracked{}
		diagnostics = append(diagnostics, tooLargeToCopy(found.agent, ng.SeverityWarning,
			"The files of "+clone.Repo.Name+" are too large to read while "+found.agent.Named()+" is stopped, so only its commits are shown"))
	}
	shown := diff.Redacted(found.secrets)
	return &shown, diagnostics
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
