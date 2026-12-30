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
	// Even in the list, where clicks select: the terminal still selects text with its own modifier key, such as Option.
	v.MouseMode = tea.MouseModeCellMotion
	if m.live == nil {
		return v
	}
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
		middle = strings.Join(m.lists(), "\n")
	default:
		session := m.sessionPanel()
		middle = lipgloss.JoinHorizontal(lipgloss.Top,
			strings.Join(m.lists(), "\n"),
			strings.Join(m.session(session.Dx(), session.Dy()), "\n"))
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

func (m model) tintSelection(canvas *lipgloss.Canvas, in image.Rectangle) {
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			if cell := canvas.CellAt(x, y); cell != nil && m.selection.covers(image.Pt(x, y).Sub(in.Min)) {
				cell.Style.Bg = m.theme.tint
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

// sessionPanel is the cells of the session's panel beside the lists, and is empty when there is no room for it there.
func (m model) sessionPanel() image.Rectangle {
	if !m.beside() {
		return image.Rectangle{}
	}
	return image.Rect(sideWidth, 1, m.width, m.height-1)
}

// listsArea is the cells of the lists: beside the session's panel, or all between the bars unless a session fills them.
func (m model) listsArea() image.Rectangle {
	switch {
	case m.beside():
		return image.Rect(0, 1, sideWidth, m.height-1)
	case m.live != nil:
		return image.Rectangle{}
	}
	return image.Rect(0, 1, m.width, m.height-1)
}

// listPanel is one list's panel as it is drawn: its cells, its lines, and the first of them in view.
type listPanel struct {
	at    image.Rectangle
	block block
	top   int
}

// listPanels puts Workers above Other agents, which takes only the lines it needs, up to a third of the height.
func (m model) listPanels() [panes]listPanel {
	area := m.listsArea()
	width, height := area.Dx(), area.Dy()
	most := max(height/3, 3)
	others := m.block(othersPane, width-2, most-2)
	low := min(len(others.lines)+2, most)
	workers := m.block(workersPane, width-2, height-low-2)
	split := area.Max.Y - low
	return [panes]listPanel{
		workersPane: {at: image.Rect(area.Min.X, area.Min.Y, area.Max.X, split), block: workers, top: workers.top(height - low - 2)},
		othersPane:  {at: image.Rect(area.Min.X, split, area.Max.X, area.Max.Y), block: others, top: others.top(low - 2)},
	}
}

func (m model) opening(width int) []string {
	if m.live.hasDrawn {
		return nil
	}
	return []string{m.theme.line(width, m.theme.background, []span{m.theme.second(" Opening " + m.live.agent.Target + "…")}, nil)}
}

func (m model) askForRoom() string {
	t := m.theme
	lines := []string{
		t.line(m.width, t.background, []span{t.plain(fmt.Sprintf("Make the window at least %dx%d.", leastWidth, leastHeight))}, nil),
		t.line(m.width, t.background, []span{t.faint(fmt.Sprintf("It is %dx%d now.", m.width, m.height))}, nil),
	}
	return strings.Join(m.fill(m.width, m.height, lines), "\n")
}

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
	return t.line(m.width, t.background, []span{t.plain(" "), t.chip("ng", t.orange), t.bold(" Workers")}, right)
}

func (m model) bottomBar() string {
	t := m.theme
	if m.live != nil {
		return m.attachedBar()
	}
	if m.note.text != "" {
		return t.line(m.width, t.background, []span{t.plain(" " + m.note.text)}, nil)
	}
	if m.problem != nil && !m.noAgentsToShow() {
		return t.line(m.width, t.background, []span{{text: " " + wording(*m.problem), color: t.rose}}, nil)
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
	return t.line(m.width, t.background, left, m.refreshed())
}

func (m model) attachedBar() string {
	t := m.theme
	left := []span{t.plain(" "), t.chip("ATTACHED", t.orange), t.plain("  "), t.bold(ng.LeaveKey), t.faint(" back to the list  ")}
	switch {
	case m.problem != nil:
		return t.line(m.width, t.background, append(left, span{text: wording(*m.problem), color: t.rose}), nil)
	case m.live.copying != notCopying:
		return t.line(m.width, t.background, append(left, t.plain("Copying into "+m.live.agent.Target+". What you type follows it.")), nil)
	case m.note.text != "":
		return t.line(m.width, t.background, append(left, t.plain(m.note.text)), nil)
	}
	return t.line(m.width, t.background, append(left, t.plain("Keys go to "+m.live.agent.Target+".")), m.refreshed())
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
	in := func(text string) string { return span{text: text, color: edge}.render(t.background) }
	name.text = cut(name.text, b.width-4-lipgloss.Width(b.more))
	rule := strings.Repeat("─", b.width-3-lipgloss.Width(name.text)-lipgloss.Width(b.more))
	drawn := []string{in("╭") + name.render(t.background) + in(rule) + t.faint(b.more).render(t.background) + in("─╮")}
	for _, line := range m.fill(b.width-2, b.height-2, b.lines) {
		drawn = append(drawn, in("│")+line+in("│"))
	}
	return append(drawn, in("╰"+strings.Repeat("─", b.width-2)+"╯"))
}

func (m model) lists() []string {
	var lines []string
	for p, panel := range m.listPanels() {
		lines = append(lines, m.list(pane(p), panel)...)
	}
	return lines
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

func (m model) list(p pane, panel listPanel) []string {
	rows, _ := m.inPane(p)
	names := [panes]string{workersPane: "Workers", othersPane: "Other agents"}
	title := fmt.Sprintf("[%d] %s", p+1, names[p])
	if m.seen && !m.noAgentsToShow() {
		title += fmt.Sprintf(" (%d)", len(rows))
	}
	width, height := panel.at.Dx(), panel.at.Dy()
	more := outOfView(panel.top, len(panel.block.lines)-panel.top-(height-2))
	if more != "" {
		more += " "
	}
	return m.panel(box{width: width, height: height, title: title, more: more, focused: m.focused() == p && m.live == nil, lines: panel.block.lines[panel.top:]})
}

// block is a list's lines, with the row of the screen each line is part of, or noRow for one that is no agent's.
type block struct {
	lines                    []string
	rows                     []int
	selectedFrom, selectedTo int
}

const noRow = -1

// top is the first line in view in a panel of shown lines, so that the selected row is in view.
func (b block) top(shown int) int {
	return min(max(0, b.selectedTo-shown), b.selectedFrom)
}

func (b *block) add(row int, lines ...string) {
	b.lines = append(b.lines, lines...)
	for range lines {
		b.rows = append(b.rows, row)
	}
}

// block has no row of more than most lines, since the rest of one could not be scrolled to.
func (m model) block(p pane, width, most int) block {
	t := m.theme
	rows, first := m.inPane(p)
	var b block
	if len(rows) == 0 {
		b.add(noRow, m.empty(p, width)...)
		return b
	}
	for i, a := range rows {
		from := len(b.lines)
		if group := groupOf(a); p == workersPane && (i == 0 || groupOf(rows[i-1]).compare(group) != 0) {
			if i > 0 && m.beside() {
				b.add(noRow, t.line(width, t.background, nil, nil))
			}
			count := 0
			for _, other := range rows {
				if groupOf(other).compare(group) == 0 {
					count++
				}
			}
			b.add(noRow, t.line(width, t.background, []span{t.second(" " + group.heading())}, []span{t.faint(fmt.Sprintf("%d ", count))}))
		}
		selected := first+i == m.index
		b.add(first+i, m.row(a, selected, width, most-(len(b.lines)-from))...)
		if selected {
			// A group's heading comes into view with its first agent.
			b.selectedFrom, b.selectedTo = from, len(b.lines)
		}
	}
	return b
}

func (m model) row(a ng.ListedAgent, selected bool, width, most int) []string {
	t := m.theme
	fill, arrow := t.background, t.plain("   ")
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
		return t.line(width, t.background, []span{s}, nil)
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
			lines = append(lines, t.line(width, t.background, append([]span{t.plain(" ")}, l...), nil))
		}
		return lines
	case !m.seen || m.noAgentsToShow():
		return []string{say(t.plain(""))}
	case p == othersPane:
		return []string{say(t.faint("None yet."))}
	}
	return []string{say(t.second("No workers yet. Start one with:")), say(t.bold(startWorker("<ticket>")))}
}
