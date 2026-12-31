package agent

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Logs reads the conversation an agent's harness saved, and what its screen shows now, without starting or waking it.
type Logs struct {
	Kinds      Kinds
	Containers Containers
	Readers    Readers
	ReaderList ReaderList
	Secrets    Secrets
	Screens    Screens
	// Harnesses is every harness ng supports.
	Harnesses []ng.Harness
	Now       func() time.Time
}

// LogsInput is the agent to read, and how many of its newest entries to keep.
type LogsInput struct {
	Target string
	// Last is the most entries kept, the newest; 0 keeps them all, as Go's zero limits do.
	Last int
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
	r := reading{Kinds: l.Kinds, Containers: l.Containers, Readers: l.Readers, ReaderList: l.ReaderList, Secrets: l.Secrets, Harnesses: l.Harnesses, Now: l.Now}
	found, refused, err := r.find(ctx, in.Target)
	if err != nil || refused != nil {
		return LogsResult{Diagnostics: listed(refused)}, err
	}
	result := LogsResult{Agent: found.agent}
	harness, supported := ng.FindHarness(l.Harnesses, found.agent.Harness)
	if !supported {
		result.Diagnostics = append(result.Diagnostics, unsupportedHarness(found.agent))
		return result, nil
	}
	conversation := harness.Conversation(found.agent.Dir())
	read := ng.ReadSpec{
		Container: found.agent.Container(),
		Dir:       found.agent.Dir(),
		Command:   append(append([]string(nil), conversation.Read...), strconv.Itoa(mostPrinted)),
	}
	printed, left, diagnostics, err := r.run(ctx, found, read, copied{folder: conversation.Folder, keep: conversation.Keep})
	result.Diagnostics = append(result.Diagnostics, diagnostics...)
	switch cannot := lacksProgram(found.agent, "conversation", err); {
	case cannot != nil:
		result.Diagnostics = append(result.Diagnostics, *cannot)
		return result, nil
	case err != nil:
		return result, err
	case left.CutAt != "":
		result.Diagnostics = append(result.Diagnostics, tooLargeStopped(found.agent, "saved conversation"))
		return result, nil
	}
	if err := l.entries(printed, conversation, in.Last, found.secrets, &result); err != nil {
		return result, err
	}
	if found.route == ng.ReadInReader {
		result.Diagnostics = append(result.Diagnostics, noScreen(found.agent))
		return result, nil
	}
	reading, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	lines, err := lastLines(reading, l.Screens, found.agent.Container(), screenLines)
	if err != nil {
		return result, err
	}
	for _, line := range lines {
		result.Screen = append(result.Screen, ng.Redact(line, found.secrets))
	}
	return result, nil
}

// entries reads what the harness's read printed into the result: what it left out, then the last entries, redacted.
func (Logs) entries(printed string, conversation ng.Conversation, last int, secrets []ng.Secret, result *LogsResult) error {
	first, rest, _ := strings.Cut(printed, "\n")
	leftOut, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || leftOut < 0 {
		return fmt.Errorf("read the conversation of %s: its first line %q is not how many bytes were left out", result.Agent.Named(), ng.Printable(first))
	}
	turns, err := conversation.Turns([]byte(rest))
	if err != nil {
		return fmt.Errorf("read the conversation of %s: %w", result.Agent.Named(), err)
	}
	if last > 0 && len(turns) > last {
		turns = turns[len(turns)-last:]
	}
	result.LeftOut = leftOut
	result.Entries = redactEntries(ng.LogEntries(turns), secrets)
	return nil
}

func redactEntries(entries []ng.LogEntry, secrets []ng.Secret) []ng.LogEntry {
	for i, entry := range entries {
		switch {
		case entry.Words != nil:
			words := *entry.Words
			words.Text = ng.Redact(words.Text, secrets)
			entries[i].Words = &words
		case entry.Tool != nil:
			tool := *entry.Tool
			tool.Name = ng.Redact(tool.Name, secrets)
			tool.Input = ng.Redact(tool.Input, secrets)
			tool.Output = make([]string, 0, len(entry.Tool.Output))
			for _, line := range entry.Tool.Output {
				tool.Output = append(tool.Output, ng.Redact(line, secrets))
			}
			entries[i].Tool = &tool
		}
	}
	return entries
}

func unsupportedHarness(agent ng.Agent) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  agent.Named() + " runs on " + agent.Harness + ", a harness this ng does not support",
		Detail:   "only a harness ng supports says where its conversation is saved",
	}
}

func tooLargeStopped(agent ng.Agent, what string) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  "The " + what + " of " + agent.Named() + " is too large to read while it is stopped",
		Detail:   copyLimit(),
		Fix:      agent.StartCommand() + ", then run this again",
	}
}

func noScreen(agent ng.Agent) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonNotRunning,
		Summary:  agent.Named() + " is stopped, so its screen shows nothing",
		Detail:   "what it saved of its conversation is above",
	}
}
