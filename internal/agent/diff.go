package agent

import (
	"context"
	"fmt"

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
	// For is the orchestrator's request to read its worker, and is nil for a read of the user's.
	For *ng.HubRequest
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
	result, err := d.read(ctx, in)
	if in.For == nil || err != nil || ng.Stopped(result.Diagnostics) {
		return result, err
	}
	refused, err := d.Reading.refuseReplaced(ctx, *in.For, result.Agent)
	if err != nil || refused != nil {
		return DiffResult{Diagnostics: listed(refused)}, err
	}
	return result, nil
}

func (d Diff) read(ctx context.Context, in DiffInput) (DiffResult, error) {
	found, diagnostics, err := d.Reading.find(ctx, in.Target, in.For)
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

func readRepo(ctx context.Context, r Reading, found readTarget, clone ng.Clone, share int) (*ng.RepoDiff, []ng.Diagnostic) {
	read := r.clone(ctx, found, clone, ng.DiffRead(clone.Dir, share))
	if read.unread != nil {
		return nil, append(read.warnings, *read.unread)
	}
	diff, err := ng.ParseDiff(read.printed, clone)
	if err != nil {
		return nil, append(read.warnings, repoUnread(clone, ng.Redact(err.Error(), found.secrets)))
	}
	diagnostics := read.warnings
	if read.filesCut {
		diff.Uncommitted, diff.Untracked = ng.DiffPart{Failed: notCopied}, ng.CloneList{Failed: notCopied}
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
