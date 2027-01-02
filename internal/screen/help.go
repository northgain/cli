package screen

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/ng"
)

func (m model) helpDialog() dialog {
	t := m.theme
	var lines [][]span
	var panels []string
	for p := range panes {
		panels = append(panels, p.key())
	}
	for _, key := range [][2]string{
		{"↑ ↓ / j k", "Move the selection"},
		{strings.Join(panels, " "), "Jump to a panel"},
		{"enter", "Type to an agent, or start a stopped one again"},
		{ng.LeaveKey, "Back to the list. Every other key goes to the agent"},
		{"N", "Start a new agent"},
		{"S", "Stop the agent, keeping its conversation"},
		{"X", "Remove the agent, or clear a start that failed"},
		{"H / A", "Hand a worker over, or answer an orchestrator's request"},
		{"drop/ctrl-v", "On a session: give it files, or a copied screenshot"},
		{"drag", "In a session: copy the text to your Mac"},
		{"? / esc", "Close this"},
		{"q", "Quit. Every agent keeps running"},
	} {
		lines = append(lines, []span{t.bold(fmt.Sprintf("  %-12s", key[0])), t.second(key[1])})
	}
	lines = append(lines, nil)
	for _, status := range []struct {
		state ng.AgentState
		means string
	}{
		{ng.AgentStarting, "It is being started from this screen"},
		{ng.AgentWorking, "It is at work"},
		{ng.AgentBlocked, "It has a question, or stopped on an error"},
		{ng.AgentWaiting, "It waits for a task, or its error was cleared"},
		{ng.AgentDone, "It finished"},
		{ng.AgentRunning, "It runs, and has not said what it is doing"},
		{ng.AgentStopped, "It is stopped, and keeps its conversation"},
		{ng.AgentFailed, "Its container, or its start, ended with an error"},
		{"paused", "Its container is paused in Docker"},
	} {
		lines = append(lines, []span{t.plain(" "), t.badge(status.state), t.bold(fmt.Sprintf(" %-10s", status.state)), t.second(status.means)})
	}
	closeHelp := func(m model) (model, tea.Cmd) {
		m.help = false
		return m, nil
	}
	return dialog{title: "Help", lines: lines, keys: []dialogKey{{keys: []string{"?"}, act: closeHelp}}, cancel: closeHelp}
}
