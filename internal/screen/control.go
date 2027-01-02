package screen

import (
	"context"
	"fmt"
	"slices"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// controls start, stop and remove agents, each through the use case its command runs.
type controls struct {
	choices agent.Choices
	// pickKind picks the kind of a new agent on a ticket from its children, for the form to show before the start picks it again.
	pickKind agent.PickKind
	start    agent.Start
	stop     agent.Stop
	remove   agent.Remove
	hand     agent.Hand
	decide   agent.Decide
	// inBackground runs a use case where the screen does not wait for it.
	inBackground func(func(context.Context) tea.Msg) tea.Cmd
	// send hands the screen what a use case says while it runs: a start's steps, and the question before a removal or before a worker is taken from its orchestrator.
	send func(tea.Msg)
	// left is nil in a test that quits no start.
	left *leftBehind
}

// leftBehind is what the starts, stops and removals the screen cancelled as it quit left undone, which no one sees until the screen is gone.
type leftBehind struct {
	mu       sync.Mutex
	problems []ng.Diagnostic
}

func (l *leftBehind) add(problems []ng.Diagnostic) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, problem := range problems {
		if problem.Severity == ng.SeverityError {
			l.problems = append(l.problems, problem)
		}
	}
}

func (l *leftBehind) all() []ng.Diagnostic {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.problems)
}

type choicesMsg struct {
	result agent.ChoicesResult
	err    error
}

// stepMsg says a start began the step with the number, counted from 1, of steps.
type stepMsg struct {
	target     string
	number, of int
	step       ng.StartStep
}

type startedMsg struct {
	target string
	result agent.StartResult
	err    error
}

// endMsg is how a stop or a removal ended, as its ending says. stopInstead means the user declined the removal to stop the agent.
type endMsg struct {
	target      string
	ending      ng.EndAction
	stopInstead bool
	result      agent.EndResult
	err         error
}

// askMsg is a question a use case waits on, as the dialog that asks it, and where its answer goes.
type askMsg struct {
	dialog askDialog
	answer chan<- reply
}

type askDialog func(model, askMsg) dialog

func (q askMsg) say(said reply) func(model) (model, tea.Cmd) {
	return func(m model) (model, tea.Cmd) {
		q.answer <- said
		m.asking = slices.Clone(m.asking[1:])
		return m, nil
	}
}

// reply is what the user said to a question. Only a removal's offers stopInstead.
type reply int

const (
	keepIt reply = iota
	goAhead
	stopInstead
)

func (c controls) readChoices() tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		result, err := c.choices.Run(ctx, agent.ChoicesInput{})
		return choicesMsg{result: result, err: err}
	})
}

func (c controls) startAgent(request ng.StartRequest) tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		result, err := c.start.Run(ctx, agent.StartInput{Request: request, Progress: &stepSender{target: request.Target, send: c.send}})
		if ctx.Err() != nil && c.left != nil {
			c.left.add(result.Diagnostics)
		}
		return startedMsg{target: request.Target, result: result, err: err}
	})
}

// cancelled records as problem what the screen cancelled as it ended, which the screen can no longer say.
func (c controls) cancelled(ctx context.Context, err error, problem ng.Diagnostic) {
	if err != nil && ctx.Err() != nil && c.left != nil {
		c.left.add([]ng.Diagnostic{problem})
	}
}

func (c controls) stopAgent(a ng.Agent) tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		result, err := c.stop.Run(ctx, agent.StopInput{Target: a.Target})
		c.cancelled(ctx, err, a.EndCancelled(ng.StopContainer))
		return endMsg{target: a.Target, ending: ng.StopContainer, result: result, err: err}
	})
}

func (c controls) removeAgent(a ng.Agent) tea.Cmd {
	return c.inBackground(func(ctx context.Context) tea.Msg {
		said := keepIt
		result, err := c.remove.Run(ctx, agent.RemoveInput{Target: a.Target, Ask: asker{send: c.send, said: &said}})
		// A removal no one said yes to was never wanted, so its cancelling leaves nothing to finish.
		if said == goAhead {
			c.cancelled(ctx, err, a.EndCancelled(ng.RemoveContainer))
		}
		return endMsg{target: a.Target, ending: ng.RemoveContainer, stopInstead: said == stopInstead, result: result.EndResult, err: err}
	})
}

// stepSender tells the screen each step of one start. A start calls it from one goroutine only.
type stepSender struct {
	target string
	send   func(tea.Msg)
	steps  ng.StartSteps
	step   int
}

func (s *stepSender) Picked(pick ng.KindPick) {
	s.send(startKindMsg{target: s.target, kind: pick.Kind})
}

func (s *stepSender) Planned(plan ng.StartPlan) { s.steps = plan.Steps() }

func (s *stepSender) Began(action ng.StartAction) {
	number, step, found := s.steps.Of(action)
	if !found || number == s.step {
		return
	}
	s.step = number
	s.send(stepMsg{target: s.target, number: number, of: len(s.steps), step: step})
}

func (*stepSender) Output(string) {}

func (*stepSender) Ended(ng.StartAction) {}

// asker keeps what the user said in said, which only the goroutine running the use case reads.
type asker struct {
	send func(tea.Msg)
	said *reply
}

func (a asker) ConfirmRemoveAgent(ctx context.Context, question agent.RemoveQuestion) (bool, error) {
	return a.ask(ctx, removeDialog(question))
}

// ask shows question and waits for its answer. Until it has one, the user said yes to nothing.
func (a asker) ask(ctx context.Context, question askDialog) (bool, error) {
	*a.said = keepIt
	answered := make(chan reply, 1)
	a.send(askMsg{dialog: question, answer: answered})
	select {
	case *a.said = <-answered:
		return *a.said == goAhead, nil
	case <-ctx.Done():
		return false, fmt.Errorf("wait for an answer: %w", ctx.Err())
	}
}

// start is a start the screen runs. It is shown on its agent's row until it ends, or, when it failed, until the user clears it.
type start struct {
	agent ng.Agent
	// request is what was asked for, so enter on a start that failed asks for it again.
	request ng.StartRequest
	// step is the step running, as its row says it, and problems why the start failed.
	step     string
	failed   bool
	problems []ng.Diagnostic
}

// here is the problem of a start that stopped as the screen says it: a fix that only starts the agent again, or that says the next start does it,
// is what enter does, so it is not said as a command.
func (s start) here(problem ng.Diagnostic) ng.Diagnostic {
	if s.agent.SaysToStart(problem) || s.agent.SaysToTellAgain(problem) {
		problem.Fix = ""
	}
	return problem
}

// startedWith is a warning of a start that ended running, as the screen says it: enter now attaches, so a fix that the next start does it says the start command.
func (s start) startedWith(warning ng.Diagnostic) ng.Diagnostic {
	if s.agent.SaysToTellAgain(warning) {
		warning.Fix = s.agent.StartCommand()
	}
	return warning
}

// startNow starts the agent request asks for, unless the screen is starting it already. Its row shows kind until the start says which it picked.
func (m model) startNow(request ng.StartRequest, kind string) (model, tea.Cmd) {
	if m.starting(request.Target) {
		m.note = note{text: request.Target + " is already starting."}
		return m, nil
	}
	m = m.withStart(start{agent: ng.Agent{Kind: kind, Target: request.Target}, request: request, step: "Starting…"})
	return m, m.controls.startAgent(request)
}

// requestFor asks for the agent again as it was started: a start that failed as it was asked for, any other agent as ng start <kind> <target> asks.
func (m model) requestFor(a ng.Agent) ng.StartRequest {
	if s, has := m.startOf(a.Target); has {
		return s.request
	}
	return ng.StartRequest{Kind: a.Kind, Target: a.Target}
}

func (m model) startOf(target string) (start, bool) {
	at := slices.IndexFunc(m.starts, func(s start) bool { return s.agent.Target == target })
	if at < 0 {
		return start{}, false
	}
	return m.starts[at], true
}

func (m model) starting(target string) bool {
	s, has := m.startOf(target)
	return has && !s.failed
}

// clearable is a failed start whose agent Docker does not list, so x has no container to remove and clears the row.
func (m model) clearable(target string) bool {
	s, has := m.startOf(target)
	return has && s.failed && !m.listedAgent(target)
}

// withStart replaces the start of its agent, or adds it. The list is copied first, since an older model may still hold it.
func (m model) withStart(s start) model {
	m.starts = slices.DeleteFunc(slices.Clone(m.starts), func(old start) bool { return old.agent.Target == s.agent.Target })
	m.starts = append(m.starts, s)
	return m.arrange()
}

func (m model) withoutStart(target string) model {
	m.starts = slices.DeleteFunc(slices.Clone(m.starts), func(s start) bool { return s.agent.Target == target })
	return m.arrange()
}

func (m model) runningStarts() []string {
	var targets []string
	for _, s := range m.starts {
		if !s.failed {
			targets = append(targets, s.agent.Target)
		}
	}
	return targets
}

// arrange lists every agent Docker listed, and one for each start whose agent it does not list yet, keeping the selection.
func (m model) arrange() model {
	rows := slices.Clone(m.listed)
	for i, row := range rows {
		// An agent being started is not the user's until its start ends, whatever Docker says of its container meanwhile.
		if m.starting(row.Target) {
			rows[i].Activity = ng.Activity{State: ng.AgentStarting}
		}
	}
	for _, s := range m.starts {
		if m.listedAgent(s.agent.Target) {
			continue
		}
		state := ng.AgentStarting
		if s.failed {
			state = ng.AgentFailed
		}
		rows = append(rows, ng.ListedAgent{Agent: s.agent, Activity: ng.Activity{State: state}})
	}
	was := m
	m.rows = arrange(rows)
	return m.reselect(was)
}

func (m model) listedAgent(target string) bool {
	return slices.ContainsFunc(m.listed, func(a ng.ListedAgent) bool { return a.Target == target })
}

func (m model) stepped(msg stepMsg) model {
	if !m.starting(msg.target) {
		return m
	}
	s, _ := m.startOf(msg.target)
	s.step = fmt.Sprintf("[%d/%d] %s…", msg.number, msg.of, msg.step.Name)
	return m.withStart(s)
}

func (m model) started(msg startedMsg) model {
	s, found := m.startOf(msg.target)
	if !found {
		return m
	}
	problems := slices.Clone(msg.result.Diagnostics)
	if msg.err != nil {
		problems = append(problems, ng.Diagnostic{Severity: ng.SeverityError, Summary: "ng could not start " + s.agent.Named(), Detail: ng.Printable(msg.err.Error())})
	}
	if !ng.Stopped(problems) {
		said := s.agent.Started(msg.result.Actions)
		// The bottom bar is one line, so it has room for the first warning alone.
		if len(problems) > 0 {
			said += " " + oneLine(withFix(s.startedWith(problems[0])))
		}
		m.note = note{text: said, stays: true}
		return m.withoutStart(msg.target)
	}
	if msg.result.Agent.Target != "" {
		s.agent = msg.result.Agent
	}
	s.failed, s.step, s.problems = true, "", problems
	return m.withStart(s)
}

// outcome is the note of a run that ended: why it failed or was refused, or said, which is what it did, with its first warning, since the bottom bar is one line.
func outcome(err error, problems []ng.Diagnostic, said string) note {
	stopped, refused := ng.StoppedBy(problems)
	switch {
	case err != nil:
		said = oneLine(err.Error())
	case refused:
		said = oneLine(withFix(stopped))
	case len(problems) > 0:
		said += " " + oneLine(withFix(problems[0]))
	}
	return note{text: said, stays: true}
}

func (m model) ended(msg endMsg) (model, tea.Cmd) {
	result := msg.result
	if result.Agent.Target == "" {
		result.Agent.Target = msg.target
	}
	switch {
	case msg.err != nil || ng.Stopped(result.Diagnostics):
		m.note = outcome(msg.err, result.Diagnostics, "")
	case result.Declined && msg.stopInstead:
		// The removal has let go of the agent's lock only now, so the stop it was declined for cannot be refused by it.
		return m.stopping(result.Agent)
	case result.Declined:
		m.note = note{text: "Nothing removed.", stays: true}
	default:
		m.note = outcome(nil, result.Diagnostics, result.Agent.Ended(msg.ending, result.Found, result.Actions))
	}
	if msg.ending == ng.RemoveContainer && len(result.Actions) > 0 {
		return m.withoutStart(msg.target), nil
	}
	return m, nil
}

func (m model) stopping(a ng.Agent) (model, tea.Cmd) {
	m.note = note{text: "Stopping " + a.Named() + "…", stays: true}
	return m, m.controls.stopAgent(a)
}

func (m model) stopSelected() (model, tea.Cmd) {
	at, found := m.current()
	if !found {
		return m, nil
	}
	m.awaited = awaiting{}
	return m.stopping(at.Agent)
}

func (m model) removeSelected() (model, tea.Cmd) {
	at, found := m.current()
	if !found {
		return m, nil
	}
	m.awaited = awaiting{}
	if m.clearable(at.Target) {
		return m.withoutStart(at.Target), nil
	}
	// A stopped agent is read from a copy, which takes a while.
	m.note = note{text: "Checking what removing " + at.Named() + " would lose…", stays: true}
	return m, m.controls.removeAgent(at.Agent)
}

// removeDialogRest is how many lines a removal's question takes beside the lost work: its border, its blank lines, its keys and the rest of its warning.
const removeDialogRest = 15

func removeDialog(question agent.RemoveQuestion) askDialog {
	return func(m model, asked askMsg) dialog {
		warning := question.Agent.RemoveWarning(question.Running, "press S to stop it", question.Lost, m.height-removeDialogRest)
		keys := []dialogKey{{keys: []string{"y"}, words: "remove", act: asked.say(goAhead)}, {keys: []string{"n"}, words: "keep it", act: asked.say(keepIt)}}
		if question.Running {
			keys = append(keys, dialogKey{keys: []string{"S"}, words: "stop instead", act: asked.say(stopInstead)})
		}
		return dialog{title: warning.Question, lines: m.theme.indented(warning.Lines), keys: keys, cancel: asked.say(keepIt)}
	}
}

func (m model) quit() (model, tea.Cmd) {
	if len(m.runningStarts()) == 0 {
		return m, tea.Quit
	}
	m.quitting = true
	return m, nil
}

func (m model) quitDialog() dialog {
	running := m.runningStarts()
	says := fmt.Sprintf("%d agents are still starting:", len(running))
	if len(running) == 1 {
		says = "1 agent is still starting:"
	}
	lines := append(wrapNames(says, running, dialogWidth-6), "Quitting cancels each start. An agent not yet ready is removed.")
	stay := func(m model) (model, tea.Cmd) {
		m.quitting = false
		return m, nil
	}
	quit := func(m model) (model, tea.Cmd) { return m, tea.Quit }
	return dialog{
		title:  "Quit ng?",
		lines:  m.theme.indented(lines),
		keys:   []dialogKey{{keys: []string{"y"}, words: "quit", act: quit}, {keys: []string{"n"}, words: "stay", act: stay}},
		cancel: stay,
	}
}
