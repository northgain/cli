package screen

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/ng"
)

const dot = " · "

func (m model) session(width, height int) []string {
	t := m.theme
	if m.live != nil {
		return m.panel(box{width: width, height: height, title: "[3] " + titled(m.live.agent), kept: dot + "attached", focused: !m.browsing, lines: m.opening(width - 2)})
	}
	title, inside, textWidth := "[3] Session", height-2, width-8
	var text [][]span
	at, found := m.current()
	switch {
	case !m.seen:
	case m.noAgentsToShow():
		text = append([][]span{{{text: m.problem.Summary, color: t.rose, bold: true}}, nil}, m.trouble(textWidth)...)
	case found:
		title += dot + titled(at.Agent)
		text = m.about(at, textWidth, inside)
	case m.emptyFocus():
		text = m.emptyPanel()
	case m.unpicked():
		text = [][]span{{t.faint("Select an agent and it shows here.")}}
	default:
		text = m.welcome(textWidth)
	}
	text = text[:min(len(text), inside)]
	widest := 0
	for _, line := range text {
		widest = max(widest, widthOf(line))
	}
	left := t.plain(strings.Repeat(" ", max((width-2-widest)/2, 0)))
	lines := m.fill(width-2, (inside-len(text))/2, nil)
	for _, line := range text {
		lines = append(lines, t.line(width-2, nil, append([]span{left}, line...), nil))
	}
	return m.panel(box{width: width, height: height, title: title, lines: lines})
}

// titled names an agent in a title: its target, then its ticket's title, so that cutting the end leaves the target whole.
func titled(a ng.Agent) string {
	if a.TicketTitle == "" {
		return a.Target
	}
	return a.Target + dot + a.TicketTitle
}

func (m model) about(a ng.ListedAgent, width, height int) [][]span {
	t := m.theme
	status := t.status(a.State)
	status.text += " " + string(a.State)
	where := a.Kind
	if a.HasRepo() {
		paths := make([]string, 0, len(a.Repos))
		for _, repo := range a.Repos {
			paths = append(paths, repo.Path())
		}
		where += dot + strings.Join(paths, ", ")
	}
	text := [][]span{{t.bold(a.Target)}, {t.second(cut(where, width-lipgloss.Width(dot+status.text)) + dot), status}, nil}
	after := m.needed(a.Target, width)
	for _, problem := range []*ng.Diagnostic{a.Unread, m.problem} {
		if problem == nil {
			continue
		}
		const most = 4 // so a long one leaves room for a question
		after = append(after, nil)
		for _, line := range clamp(wrap(wording(*problem), width), most, "…") {
			after = append(after, []span{t.second(line)})
		}
	}
	switch s, has := m.startOf(a.Target); {
	case has:
		text = append(text, m.startText(s, width)...)
	case a.State == ng.AgentBlocked:
		text = append(text, m.blocked(a, width, height-len(text)-len(after))...)
	default:
		text = append(text, t.step(enterOn(a), width)...)
	}
	return append(text, after...)
}

// startText is the step a start is on, or every problem that stopped it, each with its fix.
func (m model) startText(s start, width int) [][]span {
	t := m.theme
	if !s.failed {
		return [][]span{{t.second(cut(s.step, width))}}
	}
	var text [][]span
	for _, problem := range s.problems {
		problem = s.here(problem)
		in := t.yellow
		if problem.Severity == ng.SeverityError {
			in = t.rose
		}
		for _, line := range wrap(problem.Summary, width) {
			text = append(text, []span{{text: line, color: in, bold: true}})
		}
		text = append(text, m.explained(problem, width)...)
	}
	if m.clearable(s.agent.Target) {
		return append(text, []span{t.second("Press "), t.bold("enter"), t.second(" to start it again, or "), t.bold("X"), t.second(" to clear this.")})
	}
	return append(text, []span{t.second("Press "), t.bold("enter"), t.second(" to start it again.")})
}

// explained is what went wrong, then its fix, each followed by a blank line.
func (m model) explained(problem ng.Diagnostic, width int) [][]span {
	t := m.theme
	var text [][]span
	for _, line := range wrap(problem.Detail, width) {
		text = append(text, []span{t.second(line)})
	}
	text = append(text, nil)
	if problem.Fix != "" {
		text = append(text, []span{t.plain("Run: "), t.bold(cut(problem.Fix, width-5))}, nil)
	}
	return text
}

func (t theme) step(n next, width int) [][]span {
	if n.does.attaches() {
		does := " to open its live session."
		if n.does == answer {
			does = " to answer in its live session."
		}
		return [][]span{
			{t.plain("Press "), t.bold("enter"), t.plain(does)},
			{t.second("Your keys then go to the agent. "), t.bold(ng.LeaveKey), t.second(" brings you back.")},
		}
	}
	var text [][]span
	for _, line := range wrap(n.refused+".", width) {
		text = append(text, []span{t.plain(line)})
	}
	if n.does == startIt {
		text = append(text, []span{t.plain("Press "), t.bold("enter"), t.plain(" to start it again.")})
	}
	return text
}

// blocked is at most height lines. What does not fit is left out of the agent's own words, never of what to do about them.
func (m model) blocked(a ng.ListedAgent, width, height int) [][]span {
	t := m.theme
	says := " " + a.Target + " cannot continue until you answer"
	if a.BlockedOn == ng.BlockedOnError {
		says = " " + a.Target + " stopped on an error"
	}
	then := t.step(enterOn(a), width)
	text := [][]span{{t.badge(a.State), {text: says, color: t.yellow}}, nil}
	room := height - len(text) - len(then)
	if a.Message != "" {
		text[0][1].text += ":"
		message := clamp(wrap(a.Message, width-2), room-1, "…")
		for _, line := range message {
			text = append(text, []span{t.bold("  " + line)})
		}
		text = append(text, nil)
		room -= len(message) + 1
	}
	const around = 2 // the heading above the last lines, and the blank line below them
	if last := m.lastLines; len(last) > 0 && room > around {
		text = append(text, []span{t.faint("Last lines from its session")})
		for _, line := range last[max(0, len(last)-(room-around)):] {
			text = append(text, []span{{text: "│ ", color: t.border}, t.second(cut(line, width-2))})
		}
		text = append(text, nil)
	}
	return append(text, then...)
}

func (m model) needed(but string, width int) [][]span {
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
		const beforeNames, most = 4, 3
		text = append(text, nil)
		for i, line := range clamp(wrapNames(words+":", targets, width-beforeNames), most, "…") {
			mark := t.plain(strings.Repeat(" ", beforeNames))
			if i == 0 {
				mark = t.badge(ng.AgentBlocked)
			}
			text = append(text, []span{mark, {text: line, color: t.yellow}})
		}
	}
	say(asking, "has a question for you", "have a question for you")
	say(broken, "stopped on an error", "stopped on an error")
	return text
}

func (m model) trouble(width int) [][]span {
	t := m.theme
	return append(m.explained(*m.problem, width), []span{t.second("The list comes back by itself.")})
}

func (m model) emptyPanel() [][]span {
	t := m.theme
	back := m.back()
	return [][]span{{t.bold("No " + strings.ToLower(m.focus.name()) + ".")}, nil, {t.bold(back.key()), t.second("  " + back.name())}}
}

// back is the panel the focus came from, or the first with agents when that has none.
func (m model) back() pane {
	if rows, _ := m.inPane(m.cameFrom); len(rows) > 0 {
		return m.cameFrom
	}
	return paneOf(m.rows[0])
}

func (m model) welcome(width int) [][]span {
	t := m.theme
	name := t.chip("ng", t.orange)
	before := lipgloss.Width(name.text) + 1
	var text [][]span
	for i, line := range wrap("runs several coding agents at once, each in its own Docker container.", width-before) {
		if i == 0 {
			text = append(text, []span{name, t.plain(" " + line)})
			continue
		}
		text = append(text, []span{t.plain(strings.Repeat(" ", before) + line)})
	}
	return append(text, [][]span{
		nil,
		{t.bold("No agents yet.")},
		nil,
		{t.bold(startWorker("<ticket>")), t.faint("   starts one on a ticket")},
		{t.bold(startWorker("<name>")), t.faint("     starts one on a name of your own")},
		nil,
		{t.bold("?"), t.second("  help   "), t.faint("every key")},
		{t.bold("q"), t.second("  quit")},
		nil,
		{t.faint("Agents appear on the left. Select one and it shows here.")},
	}...)
}

func startWorker(on string) string { return ng.Agent{Kind: ng.WorkerKind, Target: on}.StartCommand() }
