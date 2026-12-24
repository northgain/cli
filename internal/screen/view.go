package screen

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/ng"
)

const (
	leastWidth  = 80
	leastHeight = 24
	// sideWidth is the lists beside the session, and leastBeside the narrowest window they fit beside it in.
	sideWidth   = 39
	leastBeside = 110
	dialogWidth = 70
	// indent is the cells before a row's title: its arrow and its status.
	indent = 5
	// mostLastLines is how much of a blocked agent's session is shown.
	mostLastLines = 8
)

func (m model) View() tea.View {
	v := tea.NewView(m.draw())
	v.AltScreen = true
	v.WindowTitle = "ng"
	return v
}

func (m model) draw() string {
	switch {
	case m.width == 0:
		return ""
	case m.width < leastWidth || m.height < leastHeight:
		return m.tooSmall()
	case m.help:
		return m.helpOver()
	}
	middle := strings.Join(m.lists(m.width, m.height-2), "\n")
	if m.beside() {
		middle = lipgloss.JoinHorizontal(lipgloss.Top,
			strings.Join(m.lists(sideWidth, m.height-2), "\n"),
			strings.Join(m.session(m.width-sideWidth, m.height-2), "\n"))
	}
	return m.topBar() + "\n" + middle + "\n" + m.bottomBar()
}

func (m model) beside() bool { return m.width >= leastBeside }

func (m model) tooSmall() string {
	t := m.theme
	lines := []string{
		t.line(m.width, t.background, []span{t.plain(fmt.Sprintf("Make the window at least %dx%d.", leastWidth, leastHeight))}, nil),
		t.line(m.width, t.background, []span{t.faint(fmt.Sprintf("It is %dx%d now.", m.width, m.height))}, nil),
	}
	return strings.Join(m.fill(m.width, m.height, lines), "\n")
}

// fill is lines cut or padded to height lines of width cells.
func (m model) fill(width, height int, lines []string) []string {
	lines = lines[:min(len(lines), height)]
	for len(lines) < height {
		lines = append(lines, m.theme.line(width, m.theme.background, nil, nil))
	}
	return lines
}

func (m model) topBar() string {
	t := m.theme
	docker := span{text: "●", color: t.green}
	switch {
	case !m.seen:
		docker = t.second("○")
	case m.problem != nil:
		docker = span{text: "✗", color: t.rose}
	}
	return t.line(m.width, t.background,
		[]span{t.plain(" "), t.chip("ng", t.orange), t.bold(" Workers")},
		[]span{t.second("docker "), docker, t.plain(" ")})
}

func (m model) bottomBar() string {
	t := m.theme
	if m.note != "" {
		return t.line(m.width, t.background, []span{t.plain(" " + m.note)}, nil)
	}
	left := []span{t.plain(" ")}
	hint := func(key, does string) { left = append(left, t.bold(key), t.faint(" "+does+"  ")) }
	if at, found := m.current(); found {
		hint("↑↓/jk", "move")
		if m.beside() {
			hint("1-2", "panel")
		}
		if at.State == ng.AgentBlocked && at.BlockedOn == ng.BlockedOnQuestion {
			hint("enter", "answer")
		} else {
			hint("enter", "attach")
		}
	}
	hint("?", "help")
	hint("q", "quit")
	var right []span
	if m.seen && m.beside() {
		right = []span{t.faint("refreshed " + m.at.Format("15:04:05") + " ")}
	}
	return t.line(m.width, t.background, left, right)
}

// panel is a box of height lines with title in its top border, and more, when there is any, at the border's other end.
// Each of lines is two cells narrower than width.
func (m model) panel(width, height int, title, more string, focused bool, lines []string) []string {
	t := m.theme
	edge, name := t.border, t.second(" "+title+" ")
	if focused {
		edge, name = t.orange, t.bold(" "+title+" ")
	}
	in := func(text string) string { return span{text: text, color: edge}.render(t.background) }
	name.text = cut(name.text, width-4-lipgloss.Width(more))
	rule := strings.Repeat("─", width-3-lipgloss.Width(name.text)-lipgloss.Width(more))
	box := []string{in("╭") + name.render(t.background) + in(rule) + t.faint(more).render(t.background) + in("─╮")}
	for _, line := range m.fill(width-2, height-2, lines) {
		box = append(box, in("│")+line+in("│"))
	}
	return append(box, in("╰"+strings.Repeat("─", width-2)+"╯"))
}

// lists is the two panels of agents, one above the other. Other agents takes what its rows need, up to a third, and Workers the rest.
func (m model) lists(width, height int) []string {
	others := m.block(othersPane, width-2)
	low := min(len(others.lines)+2, max(height/3, 3))
	return append(m.list(workersPane, width, height-low, m.block(workersPane, width-2)), m.list(othersPane, width, low, others)...)
}

func (m model) list(p pane, width, height int, b block) []string {
	rows, _ := m.inPane(p)
	names := [panes]string{workersPane: "Workers", othersPane: "Other agents"}
	title := fmt.Sprintf("[%d] %s", p+1, names[p])
	if m.seen && m.problem == nil {
		title += fmt.Sprintf(" (%d)", len(rows))
	}
	shown := height - 2
	top := min(max(0, b.to-shown), b.from)
	below := len(b.lines) - top - shown
	more := ""
	if below > 0 {
		more = fmt.Sprintf(" ↓ %d more ", below)
	}
	return m.panel(width, height, title, more, m.focused() == p, b.lines[top:])
}

// block is what a panel holds, and which of its lines are the selected agent's.
type block struct {
	lines    []string
	from, to int
}

func (m model) block(p pane, width int) block {
	t := m.theme
	rows, first := m.inPane(p)
	if len(rows) == 0 {
		return block{lines: m.empty(p, width)}
	}
	var b block
	for i, a := range rows {
		from := len(b.lines)
		if repo := a.Checkout.Repo; repo.Name != "" && (i == 0 || rows[i-1].Checkout.Repo.Name != repo.Name) {
			if i > 0 && m.beside() {
				b.lines = append(b.lines, t.line(width, t.background, nil, nil))
			}
			count := 0
			for _, other := range rows {
				if other.Checkout.Repo.Name == repo.Name {
					count++
				}
			}
			b.lines = append(b.lines, t.line(width, t.background, []span{t.second(" " + repoTitle(repo))}, []span{t.faint(fmt.Sprintf("%d ", count))}))
		}
		selected := first+i == m.index
		b.lines = append(b.lines, m.row(a, selected, width)...)
		if selected {
			// A repo's heading comes into view with its first agent.
			b.from, b.to = from, len(b.lines)
		}
	}
	return b
}

// row is an agent, and under a blocked one its question or its error, whole.
func (m model) row(a ng.ListedAgent, selected bool, width int) []string {
	t := m.theme
	fill, arrow := t.background, t.plain("   ")
	title, kind := t.plain(a.Target), t.faint(a.Kind+" ")
	switch a.State {
	case ng.AgentBlocked:
		title = span{text: " " + a.Target, color: t.yellow, bold: true}
	case ng.AgentStopped:
		title.color = t.secondary
	}
	if selected {
		fill, arrow = t.tint, span{text: " ▸ ", color: t.orange}
		title.bold, kind.color = true, t.secondary
	}
	var right []span
	if paneOf(a) == othersPane {
		right = []span{kind}
	}
	lines := []string{t.line(width, fill, []span{arrow, t.status(a.State), title}, right)}
	if a.Message == "" {
		return lines
	}
	const under = 1 + indent + 1
	for _, text := range wrap(a.Message, width-under-1) {
		lines = append(lines, t.line(width, fill, []span{{text: strings.Repeat(" ", under) + text, color: t.yellow}}, nil))
	}
	return lines
}

func (m model) empty(p pane, width int) []string {
	t := m.theme
	say := func(s span) string {
		s.text = " " + s.text
		return t.line(width, t.background, []span{s}, nil)
	}
	switch {
	case !m.seen && p == workersPane:
		return []string{say(t.second("Looking for agents…"))}
	case m.problem != nil && p == workersPane:
		lines := []string{say(span{text: m.problem.Summary, color: t.rose, bold: true})}
		if m.beside() {
			return lines
		}
		for _, l := range m.trouble(width - 2) {
			lines = append(lines, t.line(width, t.background, append([]span{t.plain(" ")}, l...), nil))
		}
		return lines
	case !m.seen || m.problem != nil:
		return []string{say(t.plain(""))}
	case p == othersPane:
		return []string{say(t.faint("None yet."))}
	}
	return []string{say(t.second("No workers yet. Start one with:")), say(t.bold("ng start worker <ticket>"))}
}

// repoTitle is the repo without its host.
func repoTitle(repo ng.Repo) string {
	_, name, _ := strings.Cut(repo.Name, "/")
	return name
}
