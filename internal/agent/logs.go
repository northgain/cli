package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Logs reads the conversation an agent's harness saved, and what its screen shows now, without starting or waking it.
type Logs struct {
	Reading Reading
	Screens Screens
}

// LogsInput is the agent to read, and how many of its newest entries to keep.
type LogsInput struct {
	Target string
	// Last is the most entries kept, the newest; 0 keeps them all, as Go's zero limits do.
	Last int
	// For is the orchestrator's request to read its worker, and is nil for a read of the user's.
	For *ng.HubRequest
	// WithoutScreen leaves out what the agent's screen shows, as an older page of its log does.
	WithoutScreen bool
}

// LogsResult is what the agent's log holds, oldest first, safe to print.
type LogsResult struct {
	Agent   ng.Agent
	Entries []ng.LogEntry
	// LeftOut is how many older bytes of the conversation were left out at the size limit.
	LeftOut int
	// Screen is the last lines of what the agent's screen shows now, and empty for an agent that is stopped.
	Screen []string
	// Diagnostics is why the agent could not be read, or a warning of what could not be.
	Diagnostics []ng.Diagnostic
}

// Run reads the agent once.
func (l Logs) Run(ctx context.Context, in LogsInput) (LogsResult, error) {
	result, err := l.read(ctx, in)
	if in.For == nil || err != nil || ng.Stopped(result.Diagnostics) {
		return result, err
	}
	refused, err := l.Reading.refuseReplaced(ctx, *in.For, result.Agent)
	if err != nil || refused != nil {
		return LogsResult{Diagnostics: listed(refused)}, err
	}
	return result, nil
}

func (l Logs) read(ctx context.Context, in LogsInput) (LogsResult, error) {
	found, diagnostics, err := l.Reading.find(ctx, in.Target, in.For)
	result := LogsResult{Agent: found.agent, Diagnostics: diagnostics}
	if err != nil || ng.Stopped(diagnostics) {
		return result, err
	}
	harness, supported := ng.FindHarness(l.Reading.Harnesses, found.agent.Harness)
	if !supported {
		result.Diagnostics = append(result.Diagnostics, unsupportedHarness(found.agent))
		return result, nil
	}
	conversation := harness.Conversation(found.agent.Dir())
	read := ng.ReadSpec{Container: found.agent.Container(), Dir: found.agent.Dir(), Command: conversation.Command(mostPrinted)}
	printed, _, ran, err := l.Reading.run(ctx, found, read, toCopy{folder: conversation.Folder, keep: conversation.Keep, tooLarge: "saved conversation"})
	result.Diagnostics = append(result.Diagnostics, ran...)
	if cannot := lacksProgram(found.agent, "conversation", err); cannot != nil {
		result.Diagnostics = append(result.Diagnostics, *cannot)
		return result, nil
	}
	if err != nil || ng.Stopped(result.Diagnostics) {
		return result, err
	}
	leftOut, turns, err := conversation.Parse(printed)
	if err != nil {
		return result, redacted(fmt.Errorf("read the conversation of %s: %w", found.agent.Named(), err), found.secrets)
	}
	if in.Last > 0 && len(turns) > in.Last {
		turns = turns[len(turns)-in.Last:]
	}
	result.LeftOut, result.Entries = leftOut, ng.LogEntries(turns, found.secrets)
	if in.WithoutScreen {
		return result, nil
	}
	if found.route == ng.ReadInReader {
		result.Diagnostics = append(result.Diagnostics, noScreen(found.agent))
		return result, nil
	}
	result.Screen, err = lastLines(ctx, l.Screens, screenRead{container: found.agent.Container(), most: screenLines, joined: true, secrets: found.secrets})
	if err != nil {
		// A running agent may have no harness on its screen yet, or none after a start that failed; its log is still read.
		result.Diagnostics = append(result.Diagnostics, ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Reason:   ng.ReasonCheckFailed,
			Summary:  "ng could not read what the screen of " + found.agent.Named() + " shows",
			Detail:   ng.Redact(err.Error(), found.secrets),
		})
	}
	return result, nil
}

func unsupportedHarness(agent ng.Agent) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  agent.Named() + " runs on " + agent.Harness + ", a harness this ng does not support",
		Detail:   "only a harness ng supports says where its conversation is saved",
	}
}

func noScreen(agent ng.Agent) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonNotRunning,
		Summary:  agent.Named() + " is stopped, so its screen shows nothing",
		Detail:   "the log holds only what it saved of its conversation",
	}
}
