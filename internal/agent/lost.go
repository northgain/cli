package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// lostParts is how many parts each repo's share of mostPrinted is split into: files, stashes, commits, and room for the archive around them.
const lostParts = 4

// lost reads what removing the agent throws away in each repo it clones, without starting it, safe to show.
// What it cannot read it says so of, and it fails only when ctx ends, so no removal is held back for good.
func (r Reading) lost(ctx context.Context, agent ng.Agent, state ng.ContainerState) (ng.Lost, []ng.Diagnostic, error) {
	clones := agent.Clones()
	if len(clones) == 0 {
		return ng.LostOf(agent, nil), nil, nil
	}
	found, diagnostics, err := r.prepare(ctx, agent, state)
	refused, cannotRead := ng.StoppedBy(diagnostics)
	repos := make([]ng.RepoLost, 0, len(clones))
	switch {
	case err != nil:
		for _, clone := range clones {
			repos = append(repos, unreadRepo(clone, repoUnread(clone, err.Error())))
		}
	case cannotRead:
		diagnostics = nil
		for _, clone := range clones {
			repos = append(repos, unreadRepo(clone, refused))
		}
	default:
		for _, clone := range clones {
			repo, warnings := r.lostIn(ctx, found, clone, mostPrinted/len(clones)/lostParts)
			repos, diagnostics = append(repos, repo), append(diagnostics, warnings...)
		}
	}
	if ctx.Err() != nil {
		return ng.Lost{}, diagnostics, fmt.Errorf("check what %s holds: %w", agent.Named(), ctx.Err())
	}
	return ng.LostOf(agent, repos), diagnostics, nil
}

func (r Reading) lostIn(ctx context.Context, found readTarget, clone ng.Clone, share int) (ng.RepoLost, []ng.Diagnostic) {
	read := r.clone(ctx, found, clone, ng.LostRead(clone.Dir, share))
	if read.unread != nil {
		return unreadRepo(clone, *read.unread), read.warnings
	}
	lost, err := ng.ParseLost(read.printed, clone)
	if err != nil {
		return unreadRepo(clone, repoUnread(clone, ng.Redact(err.Error(), found.secrets))), read.warnings
	}
	if read.filesCut {
		lost = lost.WithoutFiles(notCopied)
	}
	return lost.Redacted(found.secrets), read.warnings
}

func unreadRepo(clone ng.Clone, why ng.Diagnostic) ng.RepoLost {
	return ng.RepoLost{Repo: clone.Repo.Name, Unread: why.Summary, Why: why.Detail}
}
