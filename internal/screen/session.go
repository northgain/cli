package screen

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/ng"
)

// session is the panel beside the lists: what the selected agent is doing, and what it needs.
func (m model) session(width, height int) []string {
	t := m.theme
	title, text := "[3] Session", m.welcome()
	at, found := m.current()
	switch {
	case !m.seen:
		text = nil
	case m.problem != nil:
		text = append([][]span{{{text: m.problem.Summary, color: t.rose, bold: true}}, nil}, m.trouble(width-8)...)
	case found:
		title = "[3] Session · " + at.Target + " · not attached"
		text = m.about(at, width-8)
	}
	text = text[:min(len(text), height-2)]
	widest := 0
	for _, line := range text {
		widest = max(widest, widthOf(line))
	}
	left := t.plain(strings.Repeat(" ", max((width-2-widest)/2, 0)))
	lines := m.fill(width-2, (height-2-len(text))/2, nil)
	for _, line := range text {
		lines = append(lines, t.line(width-2, t.background, append([]span{left}, line...), nil))
	}
	return m.panel(width, height, title, "", false, lines)
}

// about is one agent, in lines of at most width cells.
func (m model) about(a ng.ListedAgent, width int) [][]span {
	t := m.theme
	status := t.status(a.State)
	status.text, status.fill = strings.TrimSpace(status.text)+" "+string(a.State), nil
	where := a.Kind + " · "
	if repo := a.Checkout.Repo; repo.Name != "" {
		where += repoTitle(repo) + " · "
	}
	if a.State == ng.AgentBlocked {
		status.color = t.yellow
	}
	text := [][]span{{t.bold(a.Target)}, {t.second(where), status}, nil}
	switch {
	case a.State == ng.AgentBlocked:
		text = append(text, m.blocked(a, width)...)
	case a.State.Runs():
		text = append(text,
			[]span{t.plain("Not attached. Press "), t.bold(" enter "), t.plain(" to open this agent's live session.")},
			[]span{t.second("While attached, your keys go to the agent. "), t.bold(" ctrl-] "), t.second(" brings you back.")})
	default:
		text = append(text, []span{t.plain("It does not run. Start it again with: "), t.bold(a.StartCommand())})
	}
	if a.Unread != nil {
		text = append(text, nil)
		for _, line := range wrap(a.Unread.Summary+": "+a.Unread.Detail, width) {
			text = append(text, []span{t.second(line)})
		}
	}
	return append(text, m.needed(a.Target)...)
}

func (m model) blocked(a ng.ListedAgent, width int) [][]span {
	t := m.theme
	says, then := " "+a.Target+" cannot continue until you answer", [][]span{
		{t.plain("To answer, press "), t.bold("enter"), t.plain(". You attach with the cursor in the agent's prompt:")},
		{t.second("type your reply and send it, then "), t.bold("ctrl-]"), t.second(" brings you back here.")},
	}
	if a.BlockedOn == ng.BlockedOnError {
		says, then = " "+a.Target+" stopped on an error", [][]span{
			{t.plain("Press "), t.bold("enter"), t.plain(" to open the session and tell it to continue.")},
			{t.second("It stays blocked until someone steps in. "), t.bold("ctrl-]"), t.second(" brings you back here.")},
		}
	}
	text := [][]span{{t.chip("?", t.yellow), {text: says, color: t.yellow}}, nil}
	if a.Message != "" {
		text[0][1].text += ":"
		for _, line := range wrap(a.Message, width-2) {
			text = append(text, []span{t.bold("  " + line)})
		}
		text = append(text, nil)
	}
	if m.ends.target == a.Target && len(m.ends.lines) > 0 {
		text = append(text, []span{t.faint("Last lines from its session")})
		for _, line := range m.ends.lines {
			text = append(text, []span{{text: "│ ", color: t.border}, t.second(cut(line, width-2))})
		}
		text = append(text, nil)
	}
	return append(text, then...)
}

// needed names every other agent that is blocked.
func (m model) needed(but string) [][]span {
	t := m.theme
	var asking, broken []string
	for _, a := range m.rows {
		switch {
		case a.Target == but || a.State != ng.AgentBlocked:
		case a.BlockedOn == ng.BlockedOnError:
			broken = append(broken, a.Target)
		default:
			asking = append(asking, a.Target)
		}
	}
	var text [][]span
	say := func(targets []string, one, many string) {
		if len(targets) == 0 {
			return
		}
		words := " 1 agent " + one
		if len(targets) > 1 {
			words = fmt.Sprintf(" %d agents %s", len(targets), many)
		}
		text = append(text, nil, []span{t.chip("?", t.yellow), {text: words + ": " + strings.Join(targets, ", "), color: t.yellow}})
	}
	say(asking, "has a question for you", "have a question for you")
	say(broken, "stopped on an error", "stopped on an error")
	return text
}

// trouble is why Docker does not answer and what to do, under the problem's summary.
func (m model) trouble(width int) [][]span {
	t := m.theme
	var text [][]span
	for _, line := range wrap(m.problem.Detail, width) {
		text = append(text, []span{t.second(line)})
	}
	return append(text, nil,
		[]span{t.plain("Start it with: "), t.bold(m.problem.Fix)},
		[]span{t.second("The list comes back by itself.")})
}

func (m model) welcome() [][]span {
	t := m.theme
	return [][]span{
		{t.chip("ng", t.orange), t.plain(" runs several coding agents at once, each in its own Docker container.")},
		nil,
		{t.bold("No agents yet.")},
		nil,
		{t.bold("ng start worker <ticket>"), t.faint("   starts one on a ticket")},
		{t.bold("ng start worker <name>"), t.faint("     starts one on a name of your own")},
		nil,
		{t.bold("?"), t.second("  help   "), t.faint("every key")},
		{t.bold("q"), t.second("  quit")},
		nil,
		{t.faint("Agents appear on the left. Select one and it shows here.")},
	}
}

// helpOver is the keys and the statuses, over the dimmed screen.
func (m model) helpOver() string {
	t := m.theme
	const width = dialogWidth - 2
	var lines []string
	add := func(spans ...span) { lines = append(lines, t.line(width, t.background, spans, nil)) }
	for _, key := range [][2]string{
		{"↑ ↓ / j k", "Move the selection"},
		{"1 2", "Jump to a panel"},
		{"enter", "Attach, to answer an agent or tell it to continue"},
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
		{ng.AgentWaiting, "It waits for its first task"},
		{ng.AgentDone, "It finished"},
		{ng.AgentRunning, "It runs, and has not said what it is doing"},
		{ng.AgentStopped, "It is stopped, and keeps its conversation"},
		{ng.AgentFailed, "Its container ended with an error"},
	} {
		add(t.plain(" "), t.status(status.state), t.bold(fmt.Sprintf(" %-10s", status.state)), t.second(status.means))
	}
	dialog := m.panel(dialogWidth, len(lines)+2, "Help", "", true, lines)

	behind := m
	behind.help, behind.theme = false, t.behind()
	canvas := lipgloss.NewCanvas(m.width, m.height)
	canvas.Compose(lipgloss.NewLayer(behind.draw()))
	canvas.Compose(lipgloss.NewLayer(strings.Join(dialog, "\n")).X((m.width - dialogWidth) / 2).Y((m.height - len(dialog)) / 2))
	return canvas.Render()
}
