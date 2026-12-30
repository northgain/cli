package screen

import (
	"fmt"
	"image"
	"image/color"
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
	// indent is the cells before a row's title: its arrow and its status, three each.
	indent = 6
	// mostLastLines is how much of a blocked agent's session is shown.
	mostLastLines = 8
	// mostInCell is more bytes than the longest emoji takes.
	mostInCell = 64
)

func (m model) View() tea.View {
	v := tea.NewView(m.draw())
	v.AltScreen = true
	v.WindowTitle = "ng"
	v.ReportFocus = true
	if m.live == nil {
		return v
	}
	// Only while attached, since a terminal that hands over its mouse no longer selects text by itself.
	v.MouseMode = tea.MouseModeCellMotion
	// A keyboard of another script has ctrl-] and ctrl-c only by the Latin keys in their place.
	v.KeyboardEnhancements.ReportAlternateKeys = true
	if at, shown := m.live.cursor(); shown && !m.tooSmall() {
		at = at.Add(m.sessionArea().Min)
		v.Cursor = tea.NewCursor(at.X, at.Y)
	}
	return v
}

func (m model) draw() string {
	switch {
	case m.width == 0:
		return ""
	case m.tooSmall():
		return m.askForRoom()
	}
	if open, has := m.dialog(); has {
		return m.over(open)
	}
	return m.frame()
}

// frame is the screen without a dialog over it.
func (m model) frame() string {
	var middle string
	switch {
	case !m.beside() && m.live != nil:
		middle = strings.Join(m.fill(m.width, m.height-2, m.opening(m.width)), "\n")
	case !m.beside():
		middle = strings.Join(m.lists(m.width, m.height-2), "\n")
	default:
		middle = lipgloss.JoinHorizontal(lipgloss.Top,
			strings.Join(m.lists(sideWidth, m.height-2), "\n"),
			strings.Join(m.session(m.width-sideWidth, m.height-2), "\n"))
	}
	frame := m.topBar() + "\n" + middle + "\n" + m.bottomBar()
	if m.live == nil || !m.live.hasDrawn {
		return frame
	}
	canvas := lipgloss.NewCanvas(m.width, m.height)
	canvas.Compose(lipgloss.NewLayer(frame))
	area := m.sessionArea()
	m.live.shown.Draw(canvas, area)
	cleanCells(canvas, area)
	m.theme.session.fill(canvas, area)
	m.tintSelection(canvas, area)
	return canvas.Render()
}

// cleanCells replaces what no one could read. An agent can pile marks on one character until a redraw takes seconds,
// and the emulator keeps some characters as text that the user's terminal would obey.
func cleanCells(canvas *lipgloss.Canvas, in image.Rectangle) {
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			cell := canvas.CellAt(x, y)
			switch {
			case cell == nil || cell.Content == "":
			case cell.Width == 0:
				// Drawn as it is, the line would be a cell short.
				cell.Content, cell.Width = " ", 1
			default:
				cell.Content = readable(cell.Content, cell.Width)
			}
		}
	}
}

func readable(content string, width int) string {
	if len(content) > mostInCell || ng.Printable(content) != content {
		return strings.Repeat("?", width)
	}
	return content
}

// fill gives the session's own colours to what its agent left in the terminal's.
func (c sessionColors) fill(canvas *lipgloss.Canvas, in image.Rectangle) {
	if c.background == nil {
		return
	}
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			cell := canvas.CellAt(x, y)
			if cell == nil {
				continue
			}
			if cell.Style.Bg == nil {
				cell.Style.Bg = c.background
			}
			if cell.Style.Fg == nil {
				cell.Style.Fg = c.text
			}
		}
	}
}

func (m model) tintSelection(canvas *lipgloss.Canvas, in image.Rectangle) {
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			if cell := canvas.CellAt(x, y); cell != nil && m.selection.covers(image.Pt(x, y).Sub(in.Min)) {
				cell.Style.Bg = m.theme.session.selected
			}
		}
	}
}

func (m model) beside() bool { return m.width >= leastBeside }

func (m model) tooSmall() bool { return m.width < leastWidth || m.height < leastHeight }

// sessionArea is the cells a live session is drawn in: inside its panel, or all between the bars when there is no room for the lists beside it.
func (m model) sessionArea() image.Rectangle {
	if !m.beside() {
		return image.Rect(0, 1, m.width, m.height-1)
	}
	// Inside the panel's border, with a blank cell on each side.
	return image.Rect(sideWidth+2, 2, m.width-2, m.height-2)
}

func (m model) opening(width int) []string {
	if m.live.hasDrawn {
		return nil
	}
	return []string{m.theme.line(width, nil, []span{m.theme.second(" Opening " + m.live.agent.Target + "…")}, nil)}
}

func (m model) askForRoom() string {
	t := m.theme
	lines := []string{
		t.line(m.width, nil, []span{t.plain(fmt.Sprintf("Make the window at least %dx%d.", leastWidth, leastHeight))}, nil),
		t.line(m.width, nil, []span{t.faint(fmt.Sprintf("It is %dx%d now.", m.width, m.height))}, nil),
	}
	return strings.Join(m.fill(m.width, m.height, lines), "\n")
}

func (m model) fill(width, height int, lines []string) []string {
	lines = lines[:min(len(lines), height)]
	for len(lines) < height {
		lines = append(lines, m.theme.line(width, nil, nil, nil))
	}
	return lines
}

func (m model) topBar() string {
	t := m.theme
	docker := span{text: "●", color: t.green}
	switch {
	case !m.seen:
		docker = t.second("○")
	case m.problem != nil && m.problem.Reason != ng.ReasonListFailed:
		docker = span{text: "✗", color: t.rose}
	}
	right := []span{t.second("docker "), docker, t.plain(" ")}
	blocked := 0
	for _, a := range m.rows {
		if a.State == ng.AgentBlocked {
			blocked++
		}
	}
	// Here, since a blocked agent's row can be out of view.
	if blocked > 0 {
		right = append([]span{t.badge(ng.AgentBlocked), {text: fmt.Sprintf(" %d blocked   ", blocked), color: t.yellow}}, right...)
	}
	return t.line(m.width, t.bar, []span{t.plain(" "), t.chip("ng", t.orange), t.bold(" Workers")}, right)
}

func (m model) bottomBar() string {
	t := m.theme
	if m.live != nil {
		return m.attachedBar()
	}
	if m.note.text != "" {
		return t.line(m.width, nil, []span{t.plain(" " + m.note.text)}, nil)
	}
	if m.problem != nil && !m.noAgentsToShow() {
		return t.line(m.width, nil, []span{{text: " " + wording(*m.problem), color: t.rose}}, nil)
	}
	left := []span{t.plain(" ")}
	hint := func(key, does string) { left = append(left, t.bold(key), t.faint(" "+does+"  ")) }
	if at, found := m.current(); found {
		hint("↑↓/jk", "move")
		if m.beside() {
			hint("1-2", "panel")
		}
		if does := enterOn(at).does.hint(); does != "" {
			hint("enter", does)
		}
		if at.State != ng.AgentStarting && enterOn(at).does != startIt {
			hint("S", "stop")
		}
		if m.clearable(at.Target) {
			hint("X", "clear")
		} else {
			hint("X", "remove")
		}
	}
	hint("N", "new")
	hint("?", "help")
	hint("q", "quit")
	return t.line(m.width, nil, left, m.refreshed())
}

func (m model) attachedBar() string {
	t := m.theme
	left := []span{t.plain(" "), t.chip("ATTACHED", t.orange), t.plain("  "), t.bold(ng.LeaveKey), t.faint(" back to the list  ")}
	switch {
	case m.problem != nil:
		return t.line(m.width, nil, append(left, span{text: wording(*m.problem), color: t.rose}), nil)
	case m.live.copying != notCopying:
		return t.line(m.width, nil, append(left, t.plain("Copying into "+m.live.agent.Target+". What you type follows it.")), nil)
	case m.note.text != "":
		return t.line(m.width, nil, append(left, t.plain(m.note.text)), nil)
	}
	return t.line(m.width, nil, append(left, t.plain("Keys go to "+m.live.agent.Target+".")), m.refreshed())
}

func (m model) refreshed() []span {
	if m.at.IsZero() || !m.beside() {
		return nil
	}
	return []span{m.theme.faint("refreshed " + m.at.Format("15:04:05") + " ")}
}

type box struct {
	width, height int
	title         string
	// more says what is out of view, at the other end of the title's border.
	more    string
	focused bool
	// lines are each two cells narrower than width.
	lines []string
}

func (m model) panel(b box) []string {
	t := m.theme
	edge, name := t.border, t.second(" "+b.title+" ")
	if b.focused {
		edge, name = t.orange, t.bold(" "+b.title+" ")
	}
	in := func(text string) string { return span{text: text, color: edge}.render(nil) }
	name.text = cut(name.text, b.width-4-lipgloss.Width(b.more))
	rule := strings.Repeat("─", b.width-3-lipgloss.Width(name.text)-lipgloss.Width(b.more))
	drawn := []string{in("╭") + name.render(nil) + in(rule) + t.faint(b.more).render(nil) + in("─╮")}
	for _, line := range m.fill(b.width-2, b.height-2, b.lines) {
		drawn = append(drawn, in("│")+line+in("│"))
	}
	return append(drawn, in("╰"+strings.Repeat("─", b.width-2)+"╯"))
}

func (m model) lists(width, height int) []string {
	most := max(height/3, 3)
	others := m.block(othersPane, width-2, most-2)
	low := min(len(others.lines)+2, most)
	return append(m.list(workersPane, width, height-low, m.block(workersPane, width-2, height-low-2)), m.list(othersPane, width, low, others)...)
}

// outOfView says how many lines a list has above and below those shown, and is empty when it shows them all.
func outOfView(above, below int) string {
	text := ""
	if above > 0 {
		text = fmt.Sprintf(" ↑ %d", above)
	}
	if below > 0 {
		text += fmt.Sprintf(" ↓ %d", below)
	}
	if text != "" {
		text += " more"
	}
	return text
}

func (m model) list(p pane, width, height int, b block) []string {
	rows, _ := m.inPane(p)
	names := [panes]string{workersPane: "Workers", othersPane: "Other agents"}
	title := fmt.Sprintf("[%d] %s", p+1, names[p])
	if m.seen && !m.noAgentsToShow() {
		title += fmt.Sprintf(" (%d)", len(rows))
	}
	shown := height - 2
	top := min(max(0, b.selectedTo-shown), b.selectedFrom)
	more := outOfView(top, len(b.lines)-top-shown)
	if more != "" {
		more += " "
	}
	return m.panel(box{width: width, height: height, title: title, more: more, focused: m.focused() == p && m.live == nil, lines: b.lines[top:]})
}

type block struct {
	lines                    []string
	selectedFrom, selectedTo int
}

// block has no row of more than most lines, since the rest of one could not be scrolled to.
func (m model) block(p pane, width, most int) block {
	t := m.theme
	rows, first := m.inPane(p)
	if len(rows) == 0 {
		return block{lines: m.empty(p, width)}
	}
	var b block
	for i, a := range rows {
		from := len(b.lines)
		if group := groupOf(a); p == workersPane && (i == 0 || groupOf(rows[i-1]).compare(group) != 0) {
			if i > 0 && m.beside() {
				b.lines = append(b.lines, t.line(width, nil, nil, nil))
			}
			count := 0
			for _, other := range rows {
				if groupOf(other).compare(group) == 0 {
					count++
				}
			}
			b.lines = append(b.lines, t.line(width, nil, []span{t.second(" " + group.heading())}, []span{t.faint(fmt.Sprintf("%d ", count))}))
		}
		selected := first+i == m.index
		b.lines = append(b.lines, m.row(a, selected, width, most-(len(b.lines)-from))...)
		if selected {
			// A group's heading comes into view with its first agent.
			b.selectedFrom, b.selectedTo = from, len(b.lines)
		}
	}
	return b
}

func (m model) row(a ng.ListedAgent, selected bool, width, most int) []string {
	t := m.theme
	arrow := t.plain("   ")
	var fill color.Color
	title, kind := t.plain(a.Target), t.faint(cut(a.Kind, width/3)+" ")
	switch a.State {
	case ng.AgentBlocked:
		title = span{text: " " + a.Target, color: t.yellow, bold: true}
	case ng.AgentStopped:
		title.color = t.secondary
	}
	if selected {
		fill, arrow = t.tint, span{text: " ▸ ", color: t.orange}
		if m.live != nil {
			arrow.color = t.dim
		}
		title.bold, kind.color = true, t.secondary
	}
	var right []span
	if paneOf(a) == othersPane {
		right = []span{kind}
	}
	lines := []string{t.line(width, fill, []span{arrow, t.badge(a.State), title}, right)}
	// One cell more, where a blocked agent's name starts.
	const left = indent + 1
	why := ""
	switch refused := a.AttachRefused(a.State); {
	case a.Unread != nil:
		why = "status not read: " + a.Unread.Detail
	case refused != nil && refused.Fix == "":
		why = refused.Detail
	}
	whyIn := t.secondary
	if s, has := m.startOf(a.Target); has {
		why = s.step
		if stopped, failed := ng.StoppedBy(s.problems); failed {
			why, whyIn = withFix(s.here(stopped)), t.rose
		}
	}
	under := func(text string, in color.Color, most int) {
		if text == "" {
			return
		}
		for _, line := range clamp(wrap(text, width-left-1), most) {
			lines = append(lines, t.line(width, fill, []span{{text: strings.Repeat(" ", left) + line, color: in}}, nil))
		}
	}
	room := most - 1
	if a.Message != "" && why != "" {
		// One line is enough beside a question.
		under(a.Message, t.yellow, room-1)
		room, why = 1, cut(why, width-left-1)
	} else {
		under(a.Message, t.yellow, room)
	}
	under(why, whyIn, room)
	return lines
}

func (m model) empty(p pane, width int) []string {
	t := m.theme
	say := func(s span) string {
		s.text = " " + s.text
		return t.line(width, nil, []span{s}, nil)
	}
	switch {
	case !m.seen && p == workersPane:
		return []string{say(t.second("Looking for agents…"))}
	case m.noAgentsToShow() && p == workersPane:
		lines := []string{say(span{text: m.problem.Summary, color: t.rose, bold: true})}
		if m.beside() {
			return lines
		}
		for _, l := range m.trouble(width - 2) {
			lines = append(lines, t.line(width, nil, append([]span{t.plain(" ")}, l...), nil))
		}
		return lines
	case !m.seen || m.noAgentsToShow():
		return []string{say(t.plain(""))}
	case p == othersPane:
		return []string{say(t.faint("None yet."))}
	}
	return []string{say(t.second("No workers yet. Start one with:")), say(t.bold(startWorker("<ticket>")))}
}
