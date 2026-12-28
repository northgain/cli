package screen

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/ng"
)

func (m model) helpOver() string {
	t := m.theme
	const width = dialogWidth - 2
	var lines []string
	add := func(spans ...span) { lines = append(lines, t.line(width, t.background, spans, nil)) }
	for _, key := range [][2]string{
		{"↑ ↓ / j k", "Move the selection"},
		{"1 2", "Jump to a panel"},
		{"enter", "Type to an agent, or see how to start it"},
		{ng.LeaveKey, "Back to the list. Every other key goes to the agent"},
		{"drop files", "On a session: the agent gets a copy of them"},
		{"ctrl-v", "In a session: paste the screenshot you copied"},
		{"drag", "In a session: copy the text to your Mac"},
		{"? / esc", "Close this"},
		{"q", "Quit. Every agent keeps running"},
	} {
		add(t.bold(fmt.Sprintf("  %-12s", key[0])), t.second(key[1]))
	}
	add()
	for _, status := range []struct {
		state ng.AgentState
		means string
	}{
		{ng.AgentWorking, "It is at work"},
		{ng.AgentBlocked, "It has a question, or stopped on an error"},
		{ng.AgentWaiting, "It waits for a task, or its error was cleared"},
		{ng.AgentDone, "It finished"},
		{ng.AgentRunning, "It runs, and has not said what it is doing"},
		{ng.AgentStopped, "It is stopped, and keeps its conversation"},
		{ng.AgentFailed, "Its container ended with an error"},
		{"paused", "Its container is paused in Docker"},
	} {
		add(t.plain(" "), t.badge(status.state), t.bold(fmt.Sprintf(" %-10s", status.state)), t.second(status.means))
	}
	dialog := m.panel(box{width: dialogWidth, height: len(lines) + 2, title: "Help", focused: true, lines: lines})

	behind := m
	behind.help, behind.theme = false, t.behind()
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(behind.draw()),
		lipgloss.NewLayer(strings.Join(dialog, "\n")).X((m.width-dialogWidth)/2).Y((m.height-len(dialog))/2),
	).Render()
}
