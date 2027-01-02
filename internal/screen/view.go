package screen

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/ng"
)

const (
	leastWidth  = 80
	leastHeight = 24
	// leastListsWidth is the lists beside the session, unless the user drags them wider, and leastSession the session beside them.
	// leastBeside is the narrowest window both fit in.
	leastListsWidth = 39
	leastSession    = 71
	leastBeside     = leastListsWidth + leastSession
	// leastListHeight is a list panel's border and one line inside it.
	leastListHeight = 3
	dialogWidth     = 70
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
	// Even in the list, where clicks select: the terminal still selects text with its own modifier key, such as Option.
	v.MouseMode = tea.MouseModeCellMotion
	if m.keysToList() {
		return v
	}
	// A keyboard of another script has ctrl-] and ctrl-c only by the Latin keys in their place.
	v.KeyboardEnhancements.ReportAlternateKeys = true
	if at, shown := m.live.cursor(); shown && !m.tooSmall() && at.In(image.Rectangle{Max: m.sessionArea().Size()}) {
		at = at.Add(m.sessionArea().Min)
		v.Cursor = tea.NewCursor(at.X, at.Y)
		v.Cursor.Color = m.theme.session.text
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
	switch session := m.sessionPanel(); {
	case m.listsArea().Empty():
		middle = strings.Join(m.fill(m.width, m.middle().Dy(), m.opening(m.width)), "\n")
	case session.Empty():
		middle = strings.Join(m.lists(), "\n")
	default:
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
	m.drawSession(canvas, area)
	m.finishCells(canvas, area)
	return canvas.Render()
}

// drawSession draws the live session in area. While a drag resizes its panel the session keeps the size it had until the drag ends,
// since the harness redraws only for a new size and the emulator drops what a smaller one cuts, so it is drawn cut to area.
func (m model) drawSession(canvas *lipgloss.Canvas, area image.Rectangle) {
	shown := m.live.shown
	if shown.Width() == area.Dx() && shown.Height() == area.Dy() {
		shown.Draw(canvas, area)
		return
	}
	whole := lipgloss.NewCanvas(shown.Width(), shown.Height())
	shown.Draw(whole, whole.Bounds())
	for y := range min(area.Dy(), shown.Height()) {
		for x := range min(area.Dx(), shown.Width()) {
			canvas.SetCell(area.Min.X+x, area.Min.Y+y, whole.CellAt(x, y))
		}
	}
}

// finishCells guards the redraw: an agent can pile marks on one character until it takes seconds,
// and the emulator keeps some characters as text that the user's terminal would obey.
func (m model) finishCells(canvas *lipgloss.Canvas, in image.Rectangle) {
	session := m.theme.session
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			cell := canvas.CellAt(x, y)
			if cell == nil {
				continue
			}
			switch {
			case cell.Content == "":
			case cell.Width == 0:
				// Drawn as it is, the line would be a cell short.
				cell.Content, cell.Width = " ", 1
			default:
				cell.Content = readable(cell.Content, cell.Width)
			}
			if cell.Style.Bg == nil {
				cell.Style.Bg = session.background
			}
			if cell.Style.Fg == nil {
				cell.Style.Fg = session.text
			}
			if m.selection.covers(image.Pt(x, y).Sub(in.Min)) {
				cell.Style.Bg = m.theme.selected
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

func (m model) beside() bool { return m.width >= leastBeside }

func (m model) tooSmall() bool { return m.width < leastWidth || m.height < leastHeight }

func (m model) middle() image.Rectangle { return image.Rect(0, 1, m.width, m.height-1) }

// sessionArea is the cells a live session is drawn in: inside its panel, or all between the bars when there is no room for the lists beside it.
func (m model) sessionArea() image.Rectangle {
	panel := m.sessionPanel()
	if panel.Empty() {
		return m.middle()
	}
	// Inside the panel's border, with a blank cell on each side.
	return image.Rect(panel.Min.X+2, panel.Min.Y+1, panel.Max.X-2, panel.Max.Y-1)
}

// sessionPanel is empty when there is no room for it beside the lists.
func (m model) sessionPanel() image.Rectangle {
	if !m.beside() {
		return image.Rectangle{}
	}
	panel := m.middle()
	panel.Min.X = m.listsWidth()
	return panel
}

// listsWidth is the width the user picked for the lists beside the session, or the least, kept within the window.
func (m model) listsWidth() int {
	return m.fitListsWidth(cmp.Or(m.layouts.picked.ListsWidth, leastListsWidth))
}

// fitListsWidth keeps a width of the lists from the least to what leaves the session its least.
func (m model) fitListsWidth(width int) int {
	return clampSize(width, leastListsWidth, m.width-leastSession)
}

// clampSize keeps size from least to most, and at least when most is smaller.
func clampSize(size, least, most int) int { return max(least, min(size, most)) }

// listsArea is empty while a live session fills a window too narrow for both.
func (m model) listsArea() image.Rectangle {
	area := m.middle()
	switch {
	case m.beside():
		area.Max.X = m.listsWidth()
	case m.live != nil:
		return image.Rectangle{}
	}
	return area
}

type listPanel struct {
	at    image.Rectangle
	block block
	top   int
}

func (p listPanel) inside() image.Rectangle { return p.at.Inset(1) }

func (p listPanel) lastTop() int { return max(0, len(p.block.lines)-p.inside().Dy()) }

// listPanels gives Orchestrators and Other agents the heights the user picked, kept so every list panel has a line.
// Until then each gets only the lines it needs, up to a third of the height, so that Workers has the most room.
func (m model) listPanels() [panes]listPanel {
	area := m.listsArea()
	if area.Empty() {
		return [panes]listPanel{}
	}
	width := area.Inset(1).Dx()
	heights, blocks := m.listHeights(area, width)
	var at [panes]image.Rectangle
	for p := range at {
		at[p] = area
	}
	at[orchestratorsPane].Max.Y = area.Min.Y + heights[orchestratorsPane]
	at[othersPane].Min.Y = area.Max.Y - heights[othersPane]
	at[workersPane].Min.Y, at[workersPane].Max.Y = at[orchestratorsPane].Max.Y, at[othersPane].Min.Y
	var panels [panes]listPanel
	for p := range panels {
		b := blocks[p]
		if b.lines == nil {
			b = m.block(pane(p), width, at[p].Inset(1).Dy())
		}
		panels[p] = listPanel{at: at[p], block: b}
		panels[p].top = b.top(panels[p].inside().Dy())
		if scroll := m.scrolls[p]; scroll.wheeled {
			panels[p].top = min(scroll.top, panels[p].lastTop())
		}
	}
	return panels
}

// listHeights is the heights of Orchestrators and Other agents in area, and the block of each that took only the lines it needs,
// which fits the height it was given.
func (m model) listHeights(area image.Rectangle, width int) (heights [panes]int, blocks [panes]block) {
	most := max(area.Dy()/3, leastListHeight)
	for _, p := range []pane{orchestratorsPane, othersPane} {
		heights[p] = *m.layouts.height(p)
		if heights[p] == 0 {
			blocks[p] = m.block(p, width, most-2)
			heights[p] = min(len(blocks[p].lines)+2, most)
		}
		fitted := fitListHeight(p, heights[p], area.Dy(), heights[orchestratorsPane])
		if fitted != heights[p] {
			blocks[p] = block{}
		}
		heights[p] = fitted
	}
	return heights, blocks
}

// fitListHeight keeps the height of the panel above or under Workers from the least to what leaves Workers its least.
// Orchestrators are kept first, so Other agents give way to them: drawn and dragged alike.
func fitListHeight(p pane, height, listsHeight, orchestrators int) int {
	facing := leastListHeight
	if p == othersPane {
		facing = orchestrators
	}
	return clampSize(height, leastListHeight, listsHeight-leastListHeight-facing)
}

// listScroll is where the wheel left a list, which keeps it there rather than where the selection is.
type listScroll struct {
	top     int
	wheeled bool
}

func (m model) scroll(p pane, by int) model {
	panel := m.listPanels()[p]
	m.scrolls[p] = listScroll{top: clampSize(panel.top+by, 0, panel.lastTop()), wheeled: true}
	return m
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
	right := []span{t.second("docker "), docker, t.plain("  "), t.second("hub "), m.hubLight(), t.plain("  "), t.second("run "), m.runLight()}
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
	if waits := len(m.approvals); waits > 0 {
		right = append([]span{{text: fmt.Sprintf("%d to answer   ", waits), color: t.yellow}}, right...)
	}
	name := t.bold(" Workers")
	// The session fills a narrow window, so the bar names it in place of the lists it hides.
	if m.listsArea().Empty() && m.live.agent.TicketTitle != "" {
		name.text = " " + titled(m.live.agent)
	}
	left := []span{t.plain(" "), t.chip("ng", t.orange), name}
	if notice := m.wakingNotice(); notice != "" && !m.listsArea().Empty() {
		left = append(left, t.plain("   "), span{text: notice, color: t.yellow})
	}
	end := []span{t.plain(" ")}
	if m.workerCap != nil {
		capSpans := []span{t.plain("  "), t.second("cap "), t.plain(fmt.Sprintf("%d/%d", m.workerCap.Running, m.workerCap.Limit))}
		if counted := slices.Concat(capSpans, end); fits(m.width, left, slices.Concat(right, counted)) {
			end = counted
		}
	}
	return t.line(m.width, t.bar, left, slices.Concat(right, end))
}

// wakingNotice is why the selected agent is not woken for its message, or what keeps every agent from being woken, its fix first, since a narrow window cuts the end.
func (m model) wakingNotice() string {
	if at, found := m.current(); found {
		if held, ok := m.waking.Held[at.Target]; ok {
			return held.Detail
		}
	}
	if len(m.waking.Problems) == 0 {
		return ""
	}
	problem := m.waking.Problems[0]
	if problem.Fix == "" {
		return problem.Summary
	}
	return "Run " + problem.Fix + ": " + problem.Summary
}

// hubLight is green when the hub answers as this ng's, red when it does not answer and ng will not fix it, yellow while the next start or Docker brings it up,
// and grey until Docker says. Green, red and yellow each have their own symbol, so a problem reads without telling colours apart.
func (m model) hubLight() span {
	t := m.theme
	if !m.seen || (m.problem != nil && m.problem.Reason != ng.ReasonListFailed) {
		return t.second("○")
	}
	switch m.waking.Hub {
	case ng.HubAnswering:
		return span{text: "●", color: t.green}
	case ng.HubNotAnswering, ng.HubUnusable:
		return span{text: "✗", color: t.rose}
	case ng.HubMissing, ng.HubStopped, ng.HubStarting, ng.HubRestarting, ng.HubOtherVersion:
		return span{text: "○", color: t.yellow}
	case ng.HubUnknown:
		return t.second("○")
	}
	return t.second("○")
}

// runLight is green while ng run runs, yellow while it does not, and grey until ng could tell.
func (m model) runLight() span {
	t := m.theme
	switch m.waking.Runner {
	case ng.RunnerRunning:
		return span{text: "●", color: t.green}
	case ng.RunnerMissing:
		return span{text: "○", color: t.yellow}
	case ng.RunnerUnknown:
		return t.second("○")
	}
	return t.second("○")
}

// moveKeys move the selection, and make the first choice while nothing is selected.
const moveKeys = "↑↓/jk"

func (m model) bottomBar() string {
	t := m.theme
	if !m.keysToList() {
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
		hint(moveKeys, "move")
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
		if m.handingOf(at.Agent).offers() {
			hint("H", "hand")
		}
		if len(ng.ApprovalsOf(at.Agent, m.approvals)) > 0 {
			hint("A", "answer")
		}
	} else if m.unpicked() {
		hint(moveKeys, "select")
	}
	if m.beside() && len(m.rows) > 0 || m.emptyFocus() {
		hint(orchestratorsPane.key()+"-"+(panes-1).key(), "panel")
	}
	hint("N", "new")
	hint("?", "help")
	hint("q", "quit")
	return t.line(m.width, nil, left, m.barEnd(left))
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
	left = append(left, t.plain("Keys go to "+m.live.agent.Target+"."))
	return t.line(m.width, nil, left, m.barEnd(left))
}

// barEnd leaves out the refresh time, then the newer release, where they would cut what left, the bar's own words, says.
func (m model) barEnd(left []span) []span {
	if !m.beside() {
		return nil
	}
	var refreshed []span
	if !m.at.IsZero() {
		refreshed = []span{m.theme.faint("refreshed " + m.at.Format("15:04:05") + " ")}
	}
	if m.newer == "" {
		return refreshed
	}
	newer := []span{m.theme.second("↑ " + m.newer + " is out: "), m.theme.bold("ng update")}
	for _, end := range [][]span{slices.Concat(newer, []span{m.theme.plain("   ")}, refreshed), slices.Concat(newer, []span{m.theme.plain(" ")})} {
		if fits(m.width, left, end) {
			return end
		}
	}
	return refreshed
}

type box struct {
	width, height int
	title         string
	// kept ends the title, and is never cut to fit it.
	kept string
	// more says what is out of view, at the other end of the title's border.
	more    string
	focused bool
	// lines are each two cells narrower than width.
	lines []string
}

func (m model) panel(b box) []string {
	t := m.theme
	text := cut(" "+b.title, b.width-5-lipgloss.Width(b.more)-lipgloss.Width(b.kept)) + b.kept + " "
	edge, name := t.border, t.second(text)
	if b.focused {
		edge, name = t.orange, t.bold(text)
	}
	in := func(text string) string { return span{text: text, color: edge}.render(t.background) }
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
	title := "[" + p.key() + "] " + p.name()
	if m.seen && !m.noAgentsToShow() {
		title += fmt.Sprintf(" (%d)", len(rows))
	}
	more := outOfView(panel.top, len(panel.block.lines)-panel.top-panel.inside().Dy())
	if more != "" {
		more += " "
	}
	focus, has := m.focused()
	return m.panel(box{width: panel.at.Dx(), height: panel.at.Dy(), title: title, more: more, focused: has && focus == p && m.keysToList(), lines: panel.block.lines[panel.top:]})
}

type block struct {
	lines []string
	// rows holds, for each line, the row of the screen it is part of, or noRow for a heading or a blank.
	rows                     []int
	selectedFrom, selectedTo int
}

const noRow = -1

// top keeps the selected row in view.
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
	_, shown := m.current()
	for i, a := range rows {
		from := len(b.lines)
		if group := groupOf(a); p == workersPane && (i == 0 || groupOf(rows[i-1]).compare(group) != 0) {
			if i > 0 && m.beside() {
				b.add(noRow, t.line(width, nil, nil, nil))
			}
			count := 0
			for _, other := range rows {
				if groupOf(other).compare(group) == 0 {
					count++
				}
			}
			b.add(noRow, t.line(width, nil, []span{t.second(" " + group.heading())}, []span{t.faint(fmt.Sprintf("%d ", count))}))
		}
		// A selection kept out of sight still holds its list's place, so the list does not jump while an empty panel has the focus.
		kept := first+i == m.index
		b.add(first+i, m.row(a, kept && shown, width, most-(len(b.lines)-from))...)
		if kept {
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
	named, second := a.Target, ""
	switch {
	case paneOf(a) == orchestratorsPane:
		// Its second line is for its workers, so its ticket shares the first.
		named = titled(a.Agent)
		if m.workersKnown {
			second = ng.CountTeam(ng.TeamOf(a.Target, m.workers, m.listed)).Words()
		}
	case a.TicketTitle != "":
		named, second = a.TicketTitle, a.Target
	}
	title, kind := t.plain(named), t.faint(cut(a.Kind, width/3)+" ")
	// One cell more, where a blocked agent's name starts.
	const left = indent + 1
	starts := indent
	switch a.State {
	case ng.AgentBlocked:
		title = span{text: " " + named, color: t.yellow, bold: true}
		starts = left
	case ng.AgentStopped:
		title.color = t.secondary
	}
	if selected {
		fill, arrow = t.tint, span{text: " ▸ ", color: t.orange}
		if !m.keysToList() {
			arrow.color = t.dim
		}
		title.bold, kind.color = true, t.secondary
	}
	var right []span
	if paneOf(a) == othersPane {
		right = []span{kind}
	}
	lines := []string{t.line(width, fill, []span{arrow, t.badge(a.State), title}, right)}
	if second != "" {
		under := t.faint(strings.Repeat(" ", starts) + second)
		if selected {
			under.color = t.secondary
		}
		lines = append(lines, t.line(width, fill, []span{under}, nil))
	}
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
	under := func(text string, in color.Color, upTo int) {
		upTo = min(upTo, most-len(lines))
		if text == "" || upTo <= 0 {
			return
		}
		for _, line := range clamp(wrap(text, width-left-1), upTo, "…") {
			lines = append(lines, t.line(width, fill, []span{{text: strings.Repeat(" ", left) + line, color: in}}, nil))
		}
	}
	if waiting := ng.ApprovalsOf(a.Agent, m.approvals); len(waiting) > 0 {
		asks := "Asks to " + waiting[0].Asked()
		if len(waiting) > 1 {
			asks = fmt.Sprintf("Asks you for %d things", len(waiting))
		}
		under(asks, t.yellow, 1)
	}
	room := most - len(lines)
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
	say := func(spans ...span) string {
		return t.line(width, nil, append([]span{t.plain(" ")}, spans...), nil)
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
	case p == orchestratorsPane:
		return []string{say(t.faint("None yet. Press "), t.bold("N"), t.faint(" to start one."))}
	}
	return []string{say(t.second("No workers yet. Start one with:")), say(t.bold(startWorker("<ticket>")))}
}
