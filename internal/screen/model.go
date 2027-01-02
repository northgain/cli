package screen

import (
	"cmp"
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

type agentsMsg struct {
	agent.WatchUpdate
	at time.Time
}

type checkedMsg struct {
	setup.CheckUpdateResult
	err error
}

// lastLinesMsg answers the read with its number. It has no lines when the read failed.
type lastLinesMsg struct {
	read  int
	lines []string
}

// readAgainMsg asks for one more read after the change with its number, and is dropped once there is a newer change.
type readAgainMsg struct{ change int }

// readAgain is how long after a change was read the session is read once more: an agent can say it is blocked before it draws its question.
const readAgain = 2 * time.Second

// pane is a list panel.
type pane int

// key jumps to the panel, and numbers it in its title.
func (p pane) key() string { return strconv.Itoa(int(p)) }

func (p pane) name() string {
	return [panes]string{orchestratorsPane: "Orchestrators", workersPane: "Workers", othersPane: "Other agents"}[p]
}

const (
	orchestratorsPane pane = iota
	workersPane
	othersPane
	panes
)

// note is what the bottom bar says until the next key, or until its agent changes unless it stays.
type note struct {
	text  string
	stays bool
}

// model is all the screen shows. Nothing in it waits: what is slow runs in a command and comes back as a message.
type model struct {
	theme theme
	// background is the terminal's own, and nil until it says. shown is a colour as the terminal shows it.
	background color.Color
	shown      func(color.Color) color.Color
	wiring
	width, height int
	seen          bool
	at            time.Time
	problem       *ng.Diagnostic
	// waking is whether a message wakes the agents, as the last list said.
	waking ng.WakingReport
	// workerCap is nil while ng cannot tell how many workers run or their limit.
	workerCap *ng.WorkerCap
	// workers is whose each worker is, and workersKnown whether the hub says it.
	workers      []ng.HubWorker
	workersKnown bool
	approvals    []ng.Approval
	// listed is every agent Docker listed, and rows them with each agent being started that it does not list yet, as they are drawn.
	listed []ng.ListedAgent
	rows   []ng.ListedAgent
	// selected is the target of the selected agent, and index the row it was on when it was last listed, or past the list while it is not in it.
	selected     string
	index        int
	lastSelected [panes]string
	// awaited is the agent the user had selected when Docker listed none. It takes the selection back once listed, while selected follows the row shown in its place.
	// The user acting on the list drops it: a new selection or panel, a click on a row, enter, a stop or a removal.
	awaited awaiting
	// focus is the panel with the keys. While it has no agents nothing is selected, and selected keeps the agent to go back to.
	focus, cameFrom pane
	// lastLines is empty unless it is of the selected agent as it is now.
	lastLines []string
	// reads counts the reads of a session, and asked is the one still to answer, or 0. The answer to any other is dropped.
	reads, asked int
	// changes counts the events that call for a read, and followed is the last of them whose later read is scheduled.
	changes, followed int
	help              bool
	form              *startForm
	handing           *handing
	approving         *approving
	quitting          bool
	// asking is each question a use case waits on, in the order they came.
	// starts is each start the screen ran that has not ended well.
	asking []askMsg
	starts []start
	note   note
	// live is the session attached and showing, and nil while none is.
	// browsing means the keys are the list's while live shows beside it.
	live      *liveSession
	browsing  bool
	selection selection
	// dragging is a drag on a border, while the button is down.
	dragging dragging
	layouts  layouts
	// scrolls is where the wheel left each list, until the selection moves.
	scrolls [panes]listScroll
	// clicked is the row a click selected, while a second click on it would be a double-click.
	clicked clicked
	// leaving is each session left whose end has not come yet, to say after the screen what it did not send.
	leaving []*liveSession
	// typing means a session ended or a question opened by itself and the user may not have seen it, so keys are not the list's or the question's until they pause.
	// typed counts the keys since, to know the last.
	typing bool
	typed  int
	// newer is empty until a check finds a newer release.
	newer string
	// chosen is set once the user picks a row or a panel. Until then focus is only a default and nothing is selected, so no key acts on an agent they did not choose.
	chosen bool
}

// settledMsg says no key came for a while after the one numbered typed.
type settledMsg struct{ typed int }

// settles is longer than between two keys of someone typing.
const settles = 500 * time.Millisecond

// wiring is what a model is built from: how it reads and opens sessions, and runs the work its keys and drags ask for.
type wiring struct {
	readSession func(read int, of ng.Agent) tea.Cmd
	openSession func(of ng.Agent, size image.Point) (*liveSession, error)
	transfers   transfers
	controls    controls
	// opened is the panels' sizes the screen opens with, and saveSizes saves the sizes a drag picks.
	opened    ng.ScreenLayout
	saveSizes func(ng.ScreenLayout) tea.Cmd
}

func newModel(w wiring) model {
	return model{theme: newTheme(nil, everyColour), shown: everyColour, wiring: w, layouts: layouts{picked: w.opened, saved: w.opened}, focus: workersPane}
}

func everyColour(c color.Color) color.Color { return c }

func (m model) Init() tea.Cmd { return tea.RequestBackgroundColor }

// Update holds the keys back whenever another use case's question shows, since it opens by itself and a key meant for something else must not answer it.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.updated(msg)
	after, ok := next.(model)
	if !ok || after.questionShown() == nil || after.questionShown() == m.questionShown() {
		return next, cmd
	}
	after, settle := after.stillTyping()
	return after, tea.Batch(cmd, settle)
}

// questionShown is where the answer to the use case's question that shows goes, and nil when none shows.
func (m model) questionShown() chan<- reply {
	if !m.keysToList() || len(m.asking) == 0 {
		return nil
	}
	return m.asking[0].answer
}

func (m model) updated(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		wasBeside := m.beside()
		m.width, m.height = msg.Width, msg.Height
		ended := m.browsing && !m.beside()
		if ended {
			m = m.leave()
		}
		m.fitSession()
		if wasBeside && !ended {
			return m, nil
		}
		return m.readChange()
	case tea.BackgroundColorMsg:
		// It is nil when the terminal's answer could not be read.
		if msg.Color != nil {
			m.background = msg.Color
			m.theme = newTheme(m.background, m.shown)
		}
	case tea.ColorProfileMsg:
		// Every colour is nil on a terminal that shows none, where any theme does.
		if msg.Convert(color.Black) != nil {
			m.shown = msg.Convert
			m.theme = newTheme(m.background, m.shown)
		}
	case tea.FocusMsg:
		// The terminal may have turned light or dark since.
		return m, tea.RequestBackgroundColor
	case checkedMsg:
		// A check that failed, or could not tell, says nothing: the notice is only a nudge, and ng update says why.
		if msg.err == nil && msg.Newer {
			m.newer = msg.Newest.String()
		}
		return m, nil
	case agentsMsg:
		before, _ := m.current()
		failedBefore := m.problem != nil
		m.seen, m.problem, m.listed, m.waking, m.workerCap = true, msg.Problem, msg.Agents, msg.Waking, msg.Cap
		m.workers, m.workersKnown = msg.Workers, msg.WorkersKnown
		// The hub is heard of when something changes, and time running out is no change.
		m.approvals = slices.DeleteFunc(slices.Clone(msg.Approvals), func(a ng.Approval) bool { return !msg.at.IsZero() && !a.Answerable(msg.at) })
		if m.problem == nil {
			m.at = msg.at
		}
		m = m.arrange()
		if at, _ := m.current(); at.Target != before.Target || !at.Created.Equal(before.Created) || at.Activity != before.Activity {
			m = m.forgetSession()
			if !m.note.stays {
				m.note = note{}
			}
		}
		// The note is drawn where the problem is said. One asked for since the problem was said stays.
		if m.problem != nil && !failedBefore {
			m.note = note{}
		}
		return m.readChange()
	case lastLinesMsg:
		if msg.read != m.asked {
			return m, nil
		}
		m.asked = 0
		if len(msg.lines) > 0 {
			m.lastLines = msg.lines
		}
		if m.followed == m.changes {
			return m, nil
		}
		m.followed = m.changes
		due := readAgainMsg{change: m.changes}
		return m, tea.Tick(readAgain, func(time.Time) tea.Msg { return due })
	case readAgainMsg:
		if msg.change == m.changes {
			return m.readLastLines()
		}
	case drawnMsg:
		msg.on.drawn()
	case pastedMsg:
		return m.pasted(msg)
	case screenshotMsg:
		return m.screenshotPasted(msg)
	case copiedMsg:
		return m.copied(msg), nil
	case endedMsg:
		if msg.on == m.live {
			ended := note{text: msg.why, stays: true}
			if msg.on != nil && msg.on.copying != notCopying {
				ended.text = strings.TrimSpace(msg.why + " " + unsentNote(msg.on).text)
			}
			hadKeys := m.takesInput()
			m.live, m.browsing, m.note, m.selection = nil, false, ended, selection{}
			var settle tea.Cmd
			if hadKeys {
				m, settle = m.stillTyping()
			}
			next, read := m.readChange()
			return next, tea.Batch(settle, read)
		}
		m.leaving = slices.DeleteFunc(slices.Clone(m.leaving), func(s *liveSession) bool { return s == msg.on })
		if unsaid, has := msg.on.unsaid(); has {
			m.note = unsaid
		}
	case choicesMsg:
		return m.choicesRead(msg), nil
	case kindReadMsg:
		return m.kindRead(msg), nil
	case startKindMsg:
		return m.moveToKind(msg), nil
	case stepMsg:
		return m.stepped(msg), nil
	case startedMsg:
		m = m.started(msg)
		// The question was only why quitting waits, so it goes once nothing is starting, and the user sees how the start ended.
		if m.quitting && len(m.runningStarts()) == 0 {
			m.quitting = false
		}
		return m, nil
	case endMsg:
		return m.ended(msg)
	case handedMsg:
		return m.handed(msg), nil
	case decidedMsg:
		return m.decided(msg), nil
	case askMsg:
		m.asking = append(slices.Clone(m.asking), msg)
	case savedLayoutMsg:
		return m.savedLayout(msg)
	case doubleClickOverMsg:
		if msg.number == m.clicked.number {
			m.clicked.open = false
		}
	case settledMsg:
		if msg.typed == m.typed {
			m.typing = false
		}
	case tea.PasteMsg:
		if open, ok := m.dialog(); ok {
			return open.paste(m, msg)
		}
		if m.takesInput() {
			return m.input(msg)
		}
	case tea.MouseMsg:
		return m.mouse(msg)
	case tea.KeyPressMsg:
		if m.keysToList() && m.typing {
			return m.stillTyping()
		}
		if m.keysToList() {
			return m.press(msg)
		}
		if !leavesSession(msg) {
			if !m.takesInput() {
				return m, nil
			}
			if !m.note.stays {
				m.note = note{}
			}
			return m.input(msg)
		}
		return m.toList()
	}
	return m, nil
}

// toList ends the attach in a window too narrow to show the session beside the list, since no one could see it.
func (m model) toList() (tea.Model, tea.Cmd) {
	if !m.beside() {
		return m.leave().readChange()
	}
	m.browsing, m.selection = true, selection{}
	return m, nil
}

func (m model) keysToList() bool { return m.live == nil || m.browsing }

func (m model) stillTyping() (model, tea.Cmd) {
	m.typing = true
	m.typed++
	last := settledMsg{typed: m.typed}
	return m, tea.Tick(settles, func(time.Time) tea.Msg { return last })
}

// takesInput is false in a window too small to show the session, where no one sees what they would answer.
func (m model) takesInput() bool { return m.showing() && !m.browsing }

func (m model) showing() bool { return m.live != nil && !m.tooSmall() }

// fitSession gives a session showing the cells its panel has now.
func (m model) fitSession() {
	if m.showing() {
		m.live.resize(m.sessionArea().Size())
	}
}

func (m model) press(press tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := press.String()
	m.note = note{}
	if key == "ctrl+c" {
		return m, tea.Interrupt
	}
	if open, has := m.dialog(); has {
		return open.press(m, press)
	}
	switch key {
	case "q":
		return m.quit()
	case "?":
		m.help = true
		return m, nil
	case "N":
		return m.openForm()
	}
	for p := range panes {
		if key == p.key() {
			return m.jump(p)
		}
	}
	by, moves := moveBy(key)
	if moves && m.unpicked() {
		return m.choose(0)
	}
	at, found := m.current()
	if !found {
		return m, nil
	}
	if moves {
		return m.choose(min(max(m.index+by, 0), len(m.rows)-1))
	}
	switch key {
	case "S":
		return m.stopSelected()
	case "X":
		return m.removeSelected()
	case "H":
		return m.handSelected()
	case "A":
		return m.approveSelected()
	case "enter":
		return m.enter(at)
	}
	return m, nil
}

func (m model) enter(at ng.ListedAgent) (tea.Model, tea.Cmd) {
	m.clicked.open, m.awaited = false, awaiting{}
	if m.live != nil && m.live.agent.Target == at.Target {
		m.browsing = false
		return m, nil
	}
	enter := enterOn(at)
	if enter.does == startIt {
		return m.startNow(m.requestFor(at.Agent), at.Kind)
	}
	if !enter.does.attaches() {
		m.note = note{text: enter.refused}
		return m, nil
	}
	if !m.tooSmall() {
		return m.attach(at.Agent), nil
	}
	return m, nil
}

// leave says when a paste or a screenshot is dropped, so the user knows to send it again.
func (m model) leave() model {
	if m.live.copying != notCopying {
		m.note, m.live.lostPaste = unsentNote(m.live), true
	}
	m.live.leave()
	m.leaving = append(slices.Clone(m.leaving), m.live)
	m.live, m.browsing, m.selection = nil, false, selection{}
	return m
}

func (m model) attach(to ng.Agent) model {
	if m.live != nil {
		m = m.leave()
	}
	live, err := m.openSession(to, m.sessionArea().Size())
	if err != nil {
		// After what leaving dropped, if it dropped anything.
		m.note = note{text: strings.TrimSpace(m.note.text + " " + err.Error()), stays: true}
		return m
	}
	m.live = live
	return m
}

func (m model) jump(to pane) (tea.Model, tea.Cmd) {
	if focus, has := m.focused(); has && to == focus {
		return m, nil
	}
	rows, from := m.inPane(to)
	if len(rows) == 0 {
		return m.refocus(to).readChange()
	}
	// The selection kept out of sight while an empty panel had the focus is the latest in its panel.
	at := slices.IndexFunc(rows, func(a ng.ListedAgent) bool { return a.Target == m.selected })
	if at < 0 {
		at = slices.IndexFunc(rows, func(a ng.ListedAgent) bool { return a.Target == m.lastSelected[to] })
	}
	return m.choose(from + max(at, 0))
}

// emptyFocus means the user picked a panel with no agents while another has some.
func (m model) emptyFocus() bool {
	focus, has := m.focused()
	rows, _ := m.inPane(focus)
	return has && len(rows) == 0 && len(m.rows) > 0
}

// focused is the panel with the keys, which there is none of until the user picks a row or a panel.
func (m model) focused() (pane, bool) { return m.focus, m.chosen }

// unpicked means there are agents and the user has yet to pick one, which a first move does.
func (m model) unpicked() bool {
	_, has := m.focused()
	return !has && len(m.rows) > 0
}

// moveBy is how many rows key moves the selection, if it moves it.
func moveBy(key string) (by int, moves bool) {
	switch key {
	case "down", "j":
		return 1, true
	case "up", "k":
		return -1, true
	}
	return 0, false
}

func (m model) choose(index int) (model, tea.Cmd) {
	if _, found := m.current(); found && index == m.index {
		return m, nil
	}
	return m.pick(index).readChange()
}

func (m model) pick(index int) model {
	m = m.refocus(paneOf(m.rows[index]))
	m.index, m.selected = index, m.rows[index].Target
	return m.followSelection()
}

// refocus gives p the focus, keeping the agent selected where the focus was to go back to.
func (m model) refocus(p pane) model {
	if _, found := m.current(); found {
		m.lastSelected[m.focus] = m.selected
	}
	if focus, has := m.focused(); !has {
		// A first pick came from no panel, so the key back from an empty one falls to the first with agents.
		m.cameFrom = p
	} else if p != focus {
		m.cameFrom = focus
	}
	m.focus, m.clicked.open, m.chosen, m.awaited = p, false, true, awaiting{}
	return m.forgetSession()
}

// followSelection drops the wheel's place in the selection's list once the selection is out of its view, so what enter acts on is in sight.
func (m model) followSelection() model {
	p := m.focus
	if !m.scrolls[p].wheeled {
		return m
	}
	panel := m.listPanels()[p]
	if panel.block.selectedFrom < panel.top || panel.block.selectedTo > panel.top+panel.inside().Dy() {
		m.scrolls[p] = listScroll{}
	}
	return m
}

// reselect finds the selection again in a new list, where was is the model before it.
func (m model) reselect(was model) model {
	if _, has := m.focused(); !has {
		return m
	}
	if shown, found := was.current(); found && len(m.listed) == 0 && !m.awaited.set() {
		_, from := was.inPane(was.focus)
		m.awaited = awaiting{target: shown.Target, row: was.index - from}
	}
	// While Docker lists nothing the selection waits for its agent to come back, even with the screen's own starts to show.
	if len(m.rows) == 0 || m.problem != nil && len(m.listed) == 0 {
		// The index points past the list while the selection is not in it, so no other agent is current.
		if m.index = slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return a.Target == m.selected }); m.index < 0 {
			m.index = len(m.rows)
		}
		return m
	}
	keepFocus := was.emptyFocus() || len(was.rows) == 0 || m.awaited.set()
	at := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return a.Target == m.awaited.target })
	if at >= 0 {
		m.awaited = awaiting{}
	} else {
		at = slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return a.Target == m.selected })
	}
	rows, from := m.inPane(m.focus)
	switch {
	case m.awaited.set() && len(rows) > 0 && (at < 0 || paneOf(m.rows[at]) != m.focus):
		at = from + min(m.awaited.row, len(rows)-1)
	case at < 0:
		at = min(m.index, len(m.rows)-1)
		if !keepFocus {
			m.focus = paneOf(m.rows[at])
		}
	}
	if rows, from := m.inPane(m.focus); len(rows) > 0 && paneOf(m.rows[at]) != m.focus {
		at = min(max(at, from), from+len(rows)-1)
	}
	moved := m.rows[at].Target != m.selected
	m.index, m.selected = at, m.rows[at].Target
	if moved {
		return m.followSelection()
	}
	return m
}

// awaiting is an agent to select again once it is listed, and its row in its panel, for the nearest row while it is not.
type awaiting struct {
	target string
	row    int
}

func (a awaiting) set() bool { return a.target != "" }

func (m model) current() (ng.ListedAgent, bool) {
	if focus, has := m.focused(); !has || m.index >= len(m.rows) || paneOf(m.rows[m.index]) != focus {
		return ng.ListedAgent{}, false
	}
	return m.rows[m.index], true
}

func (m model) noAgentsToShow() bool { return m.problem != nil && len(m.rows) == 0 }

func (m model) forgetSession() model {
	m.lastLines, m.asked = nil, 0
	return m
}

func (m model) readChange() (model, tea.Cmd) {
	m.changes++
	return m.readLastLines()
}

// readLastLines reads the session of only a blocked agent, for whoever is about to answer it.
func (m model) readLastLines() (model, tea.Cmd) {
	at, found := m.current()
	if !found || at.State != ng.AgentBlocked || !m.beside() || m.live != nil || m.asked != 0 {
		return m, nil
	}
	m.reads++
	m.asked = m.reads
	return m, m.readSession(m.asked, at.Agent)
}

// action is what enter does for an agent.
type action int

const (
	nothing action = iota
	// startIt starts the agent again, on the conversation it had.
	startIt
	attachTo
	answer
)

func (a action) attaches() bool { return a == attachTo || a == answer }

// hint is the action beside its key in the bottom bar.
func (a action) hint() string {
	switch a {
	case startIt:
		return "start"
	case attachTo:
		return "attach"
	case answer:
		return "answer"
	case nothing:
	}
	return ""
}

// next is what the user can do about an agent with enter.
type next struct {
	does action
	// refused is why the agent cannot be attached to.
	refused string
}

func enterOn(a ng.ListedAgent) next {
	refused := a.AttachRefused(a.State)
	switch {
	case refused != nil && refused.Reason == ng.ReasonNotRunning:
		return next{does: startIt, refused: refused.Summary}
	case refused != nil:
		return next{refused: refused.Detail + ": " + refused.Summary}
	case a.State == ng.AgentBlocked && a.BlockedOn == ng.BlockedOnQuestion:
		return next{does: answer}
	}
	return next{does: attachTo}
}

// runElsewhere is short before the command, since a narrow window cuts the end off.
func runElsewhere(command, then string) string {
	return "Run " + command + " in another terminal" + then
}

// withFix is what went wrong with a session, after what to do about it.
func withFix(problem ng.Diagnostic) string {
	if problem.Fix == "" {
		return wording(problem)
	}
	return runElsewhere(problem.Fix, ": ") + problem.Summary + "."
}

// arrange orders agents as they are drawn: orchestrators, then workers by group, then the others. A status never decides, so no row moves with one.
func arrange(agents []ng.ListedAgent) []ng.ListedAgent {
	rows := slices.Clone(agents)
	slices.SortStableFunc(rows, func(a, b ng.ListedAgent) int {
		if paneOf(a) != paneOf(b) {
			return int(paneOf(a) - paneOf(b))
		}
		if paneOf(a) != workersPane {
			return 0
		}
		return groupOf(a).compare(groupOf(b))
	})
	return rows
}

// group is the workers listed under one heading: those with one main repo, then those with several repos and no main one, then those with none.
type group struct {
	rank groupRank
	repo ng.Repo
}

type groupRank int

const (
	mainRepo groupRank = iota
	severalRepos
	noRepo
)

func groupOf(a ng.ListedAgent) group {
	if repo, has := a.MainRepo(); has {
		return group{rank: mainRepo, repo: repo}
	}
	if a.HasRepo() {
		return group{rank: severalRepos}
	}
	return group{rank: noRepo}
}

func (g group) compare(other group) int {
	return cmp.Or(cmp.Compare(g.rank, other.rank), g.repo.Compare(other.repo))
}

func (g group) heading() string {
	switch g.rank {
	case mainRepo:
		return g.repo.Path()
	case severalRepos:
		return "Several repos"
	case noRepo:
	}
	return "No repo"
}

func paneOf(a ng.ListedAgent) pane {
	switch a.Kind {
	case ng.OrchestratorKind:
		return orchestratorsPane
	case ng.WorkerKind:
		return workersPane
	}
	return othersPane
}

// inPane is the rows of p, which arrange keeps together, and the index of the first.
func (m model) inPane(p pane) (rows []ng.ListedAgent, from int) {
	for i, a := range m.rows {
		if paneOf(a) != p {
			continue
		}
		if rows == nil {
			from = i
		}
		rows = m.rows[from : i+1]
	}
	return rows, from
}
