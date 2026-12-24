package screen

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

type agentsMsg struct {
	agent.WatchUpdate
	at time.Time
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

type pane int

const (
	workersPane pane = iota
	othersPane
	panes
)

// model is all the screen shows. Nothing in it waits: what is slow runs in a command and comes back as a message.
type model struct {
	theme         theme
	readSession   func(read int, of ng.Agent) tea.Cmd
	width, height int
	seen          bool
	at            time.Time
	problem       *ng.Diagnostic
	rows          []ng.ListedAgent
	// selected is the target of the selected agent, and index the row it was on when it was last listed.
	selected     string
	index        int
	lastSelected [panes]string
	// lastLines is empty unless it is of the selected agent as it is now.
	lastLines []string
	// reads counts the reads of a session, and asked is the one still to answer, or 0. The answer to any other is dropped.
	reads, asked int
	// changes counts the events that call for a read, and followed is the last of them whose later read is scheduled.
	changes, followed int
	help              bool
	note              string
}

func newModel(readSession func(read int, of ng.Agent) tea.Cmd) model {
	return model{theme: newTheme(), readSession: readSession}
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		wasBeside := m.beside()
		m.width, m.height = msg.Width, msg.Height
		if wasBeside {
			return m, nil
		}
		return m.readChange()
	case agentsMsg:
		before, _ := m.current()
		failedBefore := m.problem != nil
		m.seen, m.problem, m.rows = true, msg.Problem, arrange(msg.Agents)
		if m.problem == nil {
			m.at = msg.at
		}
		// While Docker does not answer the selection waits for its agent to come back.
		if !m.noAgentsToShow() {
			m = m.reselect()
		}
		if at, _ := m.current(); at.Target != before.Target || at.Activity != before.Activity {
			m = m.forgetSession()
			m.note = ""
		}
		// The note is drawn where the problem is said. One asked for since the problem was said stays.
		if m.problem != nil && !failedBefore {
			m.note = ""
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
	case tea.KeyPressMsg:
		return m.press(msg.String())
	}
	return m, nil
}

func (m model) press(key string) (tea.Model, tea.Cmd) {
	m.note = ""
	switch key {
	case "q":
		return m, tea.Quit
	case "ctrl+c":
		return m, tea.Interrupt
	case "?":
		m.help = !m.help
		return m, nil
	case "esc":
		m.help = false
		return m, nil
	}
	if m.help {
		return m, nil
	}
	at, found := m.current()
	if !found {
		return m, nil
	}
	switch key {
	case "down", "j":
		return m.choose(min(m.index+1, len(m.rows)-1))
	case "up", "k":
		return m.choose(max(m.index-1, 0))
	case "1":
		return m.jump(workersPane)
	case "2":
		return m.jump(othersPane)
	case "enter":
		m.note = enterOn(at).note()
	}
	return m, nil
}

func (m model) jump(to pane) (tea.Model, tea.Cmd) {
	in := func(a ng.ListedAgent) bool { return paneOf(a) == to }
	at := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return in(a) && a.Target == m.lastSelected[to] })
	if at < 0 {
		at = slices.IndexFunc(m.rows, in)
	}
	if at < 0 || paneOf(m.rows[m.index]) == to {
		return m, nil
	}
	return m.choose(at)
}

func (m model) choose(index int) (tea.Model, tea.Cmd) {
	if index == m.index {
		return m, nil
	}
	m.lastSelected[m.focused()] = m.selected
	m.index, m.selected = index, m.rows[index].Target
	m = m.forgetSession()
	return m.readChange()
}

func (m model) reselect() model {
	if len(m.rows) == 0 {
		m.selected, m.index = "", 0
		return m
	}
	at := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return a.Target == m.selected })
	if at < 0 {
		at = min(m.index, len(m.rows)-1)
	}
	m.index, m.selected = at, m.rows[at].Target
	return m
}

func (m model) current() (ng.ListedAgent, bool) {
	if m.index >= len(m.rows) {
		return ng.ListedAgent{}, false
	}
	return m.rows[m.index], true
}

func (m model) noAgentsToShow() bool { return m.problem != nil && len(m.rows) == 0 }

func (m model) focused() pane {
	at, found := m.current()
	if !found {
		return workersPane
	}
	return paneOf(at)
}

func (m model) forgetSession() model {
	m.lastLines, m.asked = nil, 0
	return m
}

func (m model) readChange() (tea.Model, tea.Cmd) {
	m.changes++
	return m.readLastLines()
}

// readLastLines reads the session of only a blocked agent, for whoever is about to answer it.
func (m model) readLastLines() (tea.Model, tea.Cmd) {
	at, found := m.current()
	if !found || at.State != ng.AgentBlocked || !m.beside() || m.asked != 0 {
		return m, nil
	}
	m.reads++
	m.asked = m.reads
	return m, m.readSession(m.asked, at.Agent)
}

// next is what the user can do about an agent with enter. Until a session opens on the screen, that is a command to run.
type next struct {
	does, command string
	// refused is why the agent cannot be attached to, and is empty when it can.
	refused string
}

func enterOn(a ng.ListedAgent) next {
	if refused := a.AttachRefused(a.State); refused != nil {
		if refused.Fix == "" {
			return next{refused: refused.Detail + ": " + refused.Summary}
		}
		return next{does: "start", command: refused.Fix, refused: refused.Summary}
	}
	if a.State == ng.AgentBlocked && a.BlockedOn == ng.BlockedOnQuestion {
		return next{does: "answer", command: a.AttachCommand()}
	}
	return next{does: "attach", command: a.AttachCommand()}
}

// note has the command near its start, since a narrow window cuts the end off.
func (n next) note() string {
	if n.command == "" {
		return n.refused
	}
	return "Run " + n.command + " in another terminal to " + n.does + "."
}

// arrange orders agents as they are drawn: workers by repo, those with none last, then the others. A status never decides, so no row moves with one.
func arrange(agents []ng.ListedAgent) []ng.ListedAgent {
	rows := slices.Clone(agents)
	slices.SortStableFunc(rows, func(a, b ng.ListedAgent) int {
		if paneOf(a) != paneOf(b) {
			return int(paneOf(a) - paneOf(b))
		}
		if paneOf(a) == othersPane {
			return 0
		}
		if a.HasRepo() != b.HasRepo() {
			if a.HasRepo() {
				return -1
			}
			return 1
		}
		// ng.Repo.Is ignores capitals, so one repo's agents stay together only when the order does too.
		return strings.Compare(strings.ToLower(a.Checkout.Repo.Name), strings.ToLower(b.Checkout.Repo.Name))
	})
	return rows
}

func paneOf(a ng.ListedAgent) pane {
	if a.Kind == ng.WorkerKind {
		return workersPane
	}
	return othersPane
}

func (m model) inPane(p pane) (rows []ng.ListedAgent, from int) {
	first := slices.IndexFunc(m.rows, func(a ng.ListedAgent) bool { return paneOf(a) == othersPane })
	if first < 0 {
		first = len(m.rows)
	}
	if p == workersPane {
		return m.rows[:first], 0
	}
	return m.rows[first:], first
}
