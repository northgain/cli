package screen

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

type field int

const (
	kindField field = iota
	targetField
	reposField
	mainField
	harnessField
	modelField
)

const fieldCount = 6

// startForm is what the user asks a new agent to be. Its choices are nil until they are read.
type startForm struct {
	choices *agent.ChoicesResult
	// unread is why the choices could not be read, and problem why the form cannot start the agent as it is filled.
	unread, problem string
	field           field
	// kindAt is the kind the user left picked, and pick where the kind stands when the start picks it from a ticket's children.
	kindAt, harness int
	pick            kindPick
	// ticked is whether each repo of choices is to be cloned, and repo the one the cursor is on.
	ticked        []bool
	repo          int
	target, model string
	// main is the main repo chosen among those ticked, and the zero Repo for none.
	main ng.Repo
}

// mostTyped is longer than any ticket, name or model, so a paste of something else stops there.
const mostTyped = 64

// labelWidth is the cells a field's name takes, with the space after it.
const labelWidth = 11

// mostRepos is how many repos the form lists at once, so it fits the smallest screen.
const mostRepos = 4

// valueWidth is the most cells a field's value takes on a line of the form, beside the dialog's edges, the arrow and the field's name.
const valueWidth = dialogWidth - labelWidth - 6

// pathWidth is the most cells a repo's path takes beside its mark.
const pathWidth = valueWidth - 2

// pickedEdges is the cells of the marks either side of a choice, "‹ " and " ›".
const pickedEdges = 4

func (m model) openForm() (model, tea.Cmd) {
	m.form = &startForm{field: targetField}
	return m, m.controls.readChoices()
}

func (m model) choicesRead(msg choicesMsg) model {
	if m.form == nil {
		return m
	}
	form := *m.form
	if msg.err != nil {
		form.unread = oneLine(msg.err.Error())
	} else {
		form.choices = &msg.result
		form.ticked = defaultTicks(msg.result)
	}
	m.form = &form
	return m
}

func (m model) formDialog(form startForm) dialog {
	t := m.theme
	row := func(f field, name string, value ...span) []span {
		return t.fieldRow(name, form.field == f, form.field == f, value...)
	}
	choose, ticks := "choose", ""
	if form.field == reposField {
		choose, ticks = "", "tick"
	}
	keys := []dialogKey{
		{keys: []string{"tab"}, words: "next field", act: moveField(1)},
		{keys: []string{"space"}, words: ticks, act: tick},
		{keys: []string{"shift+tab"}, act: moveField(fieldCount - 1)},
		{keys: []string{"down"}, act: moveDown},
		{keys: []string{"up"}, act: moveUp},
		{keys: []string{"left"}, act: pick(-1)},
		{keys: []string{"right"}, words: choose, act: pick(1)},
		{keys: []string{"enter"}, words: "start", act: submit},
		{keys: []string{"backspace"}, act: erase},
	}
	lines := [][]span{nil}
	switch {
	case form.unread != "":
		lines = append(lines, t.problem(form.unread)...)
		return dialog{title: "New agent", lines: lines, cancel: closeForm}
	case form.choices == nil:
		return dialog{title: "New agent", lines: append(lines, []span{t.second("  Reading the kinds, harnesses and repos…")}), cancel: closeForm}
	}
	lines = append(lines, row(kindField, "Kind", m.pickedAmong(form.choices.Kinds, form.shownKind(), form.field == kindField, "none")...))
	if words, problem := form.kindWords(); problem {
		lines = append(lines, t.problem(words)...)
	} else if words != "" {
		lines = append(lines, t.fieldRow("", false, false, t.faint(words)))
	}
	lines = append(lines,
		nil,
		row(targetField, "Ticket", m.typedValue(form.target, form.field == targetField)...),
		t.fieldRow("", false, false, t.faint("A ticket, such as ng-141, or a name of your own.")),
		nil,
	)
	lines = append(lines, m.repoRows(form)...)
	if form.offersMain() {
		choices, at := form.mainChoices()
		labels := []string{"none"}
		for _, repo := range choices[1:] {
			labels = append(labels, cut(repo.Path(), pathWidth-pickedEdges))
		}
		lines = append(lines, row(mainField, "Main repo", m.picked(labels, at, form.field == mainField, "")...))
	}
	lines = append(lines,
		nil,
		row(harnessField, "Harness", m.pickedHarness(form)...),
		row(modelField, "Model", m.typedValue(form.model, form.field == modelField)...),
		t.fieldRow("", false, false, t.faint("Empty for the harness's default model.")),
	)
	if refused := form.refused(); refused != nil {
		lines = append(append(lines, nil), t.problem(wording(*refused)+".")...)
	} else if form.problem != "" {
		lines = append(append(lines, nil), t.problem(form.problem)...)
	}
	return dialog{
		title:  "New agent",
		lines:  lines,
		keys:   keys,
		typed:  typeInto,
		cancel: closeForm,
	}
}

// fieldRow is a line of the form: the arrow when the cursor is on it, the field's name, empty on any line but its first, and value.
func (t theme) fieldRow(name string, focused, cursor bool, value ...span) []span {
	arrow, named := t.plain("  "), t.second(name)
	if cursor {
		arrow = span{text: "▸ ", color: t.orange}
	}
	if focused {
		named = t.plain(name)
	}
	named.text = " " + named.text + strings.Repeat(" ", labelWidth-lipgloss.Width(name))
	return append([]span{arrow, named}, value...)
}

// repoRows lists the repos around the cursor, each ticked or not. The arrow marks the repo the cursor is on, not only the field.
func (m model) repoRows(form startForm) [][]span {
	t := m.theme
	repos, focused := form.choices.Repos, form.field == reposField
	if len(repos) == 0 {
		return append([][]span{t.fieldRow("Repos", focused, focused, t.faint("none, add one with ng repo add <url>"))}, m.badDefaults(form)...)
	}
	from := max(form.repo-mostRepos+1, 0)
	to := min(from+mostRepos, len(repos))
	var rows [][]span
	name := "Repos"
	for i := from; i < to; i++ {
		path := cut(repos[i].Path(), pathWidth)
		mark, shown := t.faint("○ "), t.faint(path)
		if form.ticked[i] {
			mark, shown = t.plain("● "), t.bold(path)
		}
		rows = append(rows, t.fieldRow(name, focused, focused && i == form.repo, mark, shown))
		name = ""
	}
	rows = append(rows, t.fieldRow("", false, false, t.faint("A ticket's own repo is always loaded."+outOfView(from, len(repos)-to))))
	return append(rows, m.badDefaults(form)...)
}

// badDefaults warns, while the repos are left unsaid, that the start will be refused for a default_repos ng cannot use.
func (m model) badDefaults(form startForm) [][]span {
	refused := form.choices.DefaultsRefused
	if refused == nil || form.repoChoice().Pick != ng.ReposUnsaid {
		return nil
	}
	warning := refused.Summary + "."
	if len(form.choices.Repos) > 0 {
		warning += " Tick a repo to start a new agent."
	}
	return m.theme.problem(warning)
}

// offersMain is whether the user may choose the repo the harness starts in: only an agent on a name that clones several has none of its own.
// A target shaped as a ticket is taken for one, as the form cannot tell which prefixes the trackers define.
func (f startForm) offersMain() bool {
	_, ticket := ng.ParseTicket(f.target)
	return f.choices != nil && !ticket && len(f.tickedRepos()) > 1
}

func (f startForm) tickedRepos() []ng.Repo {
	var ticked []ng.Repo
	for i, repo := range f.choices.Repos {
		if f.ticked[i] {
			ticked = append(ticked, repo)
		}
	}
	return ticked
}

// mainChoices is what the Main repo field offers, none first as the zero Repo, then each repo ticked, and where the one chosen is among them.
func (f startForm) mainChoices() (choices []ng.Repo, at int) {
	choices = append([]ng.Repo{{}}, f.tickedRepos()...)
	return choices, max(slices.IndexFunc(choices, f.main.Is), 0)
}

func (m model) picked(choices []string, at int, focused bool, none string) []span {
	t := m.theme
	if len(choices) == 0 {
		return []span{t.faint(none)}
	}
	edge := t.unpicked(focused)
	return []span{edge("‹ "), t.bold(choices[at]), edge(" ›")}
}

// The marks between the choices of a line, and either side of it for choices out of view.
const (
	choiceGap  = "  "
	moreBefore = "… "
	moreAfter  = " …"
)

// pickedAmong marks the choice at picked, and keeps it in view when the choices do not fit the line. An at of -1 marks none.
func (m model) pickedAmong(choices []string, at int, focused bool, none string) []span {
	t := m.theme
	if len(choices) == 0 {
		return []span{t.faint(none)}
	}
	label := func(i int) string {
		if i == at {
			return "[" + choices[i] + "]"
		}
		return choices[i]
	}
	shownWidth := func(from, to int) int {
		width := lipgloss.Width(choiceGap) * (to - from - 1)
		for i := from; i < to; i++ {
			width += lipgloss.Width(label(i))
		}
		if from > 0 {
			width += lipgloss.Width(moreBefore)
		}
		if to < len(choices) {
			width += lipgloss.Width(moreAfter)
		}
		return width
	}
	from := 0
	for from < at && shownWidth(from, at+1) > valueWidth {
		from++
	}
	to := at + 1
	for to < len(choices) && shownWidth(from, to+1) <= valueWidth {
		to++
	}
	other := t.unpicked(focused)
	var shown []span
	if from > 0 {
		shown = append(shown, t.faint(moreBefore))
	}
	for i := from; i < to; i++ {
		if i > from {
			shown = append(shown, t.plain(choiceGap))
		}
		if i == at {
			shown = append(shown, t.bold(label(i)))
		} else {
			shown = append(shown, other(label(i)))
		}
	}
	if to < len(choices) {
		shown = append(shown, t.faint(moreAfter))
	}
	return shown
}

// unpicked draws what stands beside a field's picked choice, brighter while the field is focused.
func (t theme) unpicked(focused bool) func(string) span {
	if focused {
		return t.second
	}
	return t.faint
}

// pickedHarness marks the default, which a start that names no harness runs on.
func (m model) pickedHarness(form startForm) []span {
	picked := m.picked(form.choices.Harnesses, form.harness, form.field == harnessField, "none added")
	if len(form.choices.Harnesses) > 0 && form.choices.Harnesses[form.harness] == form.choices.DefaultHarness {
		picked = append(picked, m.theme.faint("  default"))
	}
	return picked
}

func (m model) typedValue(text string, focused bool) []span {
	t := m.theme
	shown := t.bold(text)
	if !focused {
		return []span{shown}
	}
	return []span{shown, {text: " ", fill: t.text}}
}

func closeForm(m model) (model, tea.Cmd) {
	m.form = nil
	return m, nil
}

func moveField(by field) func(model) (model, tea.Cmd) {
	return func(m model) (model, tea.Cmd) {
		form := *m.form
		leaving := form.field == targetField
		form.field = (form.field + by) % fieldCount
		if form.field == mainField && !form.offersMain() {
			form.field = (form.field + by) % fieldCount
		}
		var read tea.Cmd
		if leaving && form.choices != nil {
			form, read = m.leftTarget(form)
		}
		m.form = &form
		return m, read
	}
}

func moveDown(m model) (model, tea.Cmd) {
	form := *m.form
	if form.field != reposField || form.repo+1 >= len(form.ticked) {
		return moveField(1)(m)
	}
	form.repo++
	m.form = &form
	return m, nil
}

func moveUp(m model) (model, tea.Cmd) {
	form := *m.form
	if form.field != reposField || form.repo == 0 {
		return moveField(fieldCount - 1)(m)
	}
	form.repo--
	m.form = &form
	return m, nil
}

func tick(m model) (model, tea.Cmd) {
	form := *m.form
	if form.field == reposField && len(form.ticked) > 0 {
		// An older model may still hold the list.
		form.ticked = slices.Clone(form.ticked)
		form.ticked[form.repo] = !form.ticked[form.repo]
		if !form.ticked[form.repo] && form.main.Is(form.choices.Repos[form.repo]) {
			form.main = ng.Repo{}
		}
		m.form = &form
	}
	return m, nil
}

func pick(by int) func(model) (model, tea.Cmd) {
	return func(m model) (model, tea.Cmd) {
		form := *m.form
		if form.choices == nil {
			return m, nil
		}
		turn := func(at *int, count int) {
			if count > 0 {
				*at = (*at + by + count) % count
			}
		}
		switch form.field {
		case kindField:
			// From no kind marked, the first press lands on the first kind, or going back on the last.
			if form.kindAt = form.shownKind(); form.kindAt < 0 && by < 0 {
				form.kindAt = 0
			}
			turn(&form.kindAt, len(form.choices.Kinds))
			form.pick = kindPick{state: kindChosen}
		case harnessField:
			turn(&form.harness, len(form.choices.Harnesses))
		case mainField:
			choices, at := form.mainChoices()
			turn(&at, len(choices))
			form.main = choices[at]
		case targetField, reposField, modelField:
		}
		m.form = &form
		return m, nil
	}
}

func typeInto(m model, typed string) (model, tea.Cmd) {
	return editField(m, func(text string) string {
		// What reaches a name or an argument is checked by the use case; here nothing may drive the terminal.
		runes := []rune(text + strings.TrimSpace(ng.Printable(typed)))
		return string(runes[:min(len(runes), mostTyped)])
	})
}

func erase(m model) (model, tea.Cmd) {
	return editField(m, func(text string) string {
		runes := []rune(text)
		return string(runes[:max(len(runes)-1, 0)])
	})
}

// editField changes the text of the field the cursor is on, if it is typed.
func editField(m model, edit func(text string) string) (model, tea.Cmd) {
	form := *m.form
	switch form.field {
	case targetField:
		form.target = edit(form.target)
	case modelField:
		form.model = edit(form.model)
	case kindField, reposField, mainField, harnessField:
		return m, nil
	}
	form.problem = ""
	m.form = &form
	return m, nil
}

func (f startForm) request() ng.StartRequest {
	request := ng.StartRequest{Target: f.target, Model: f.model}
	// Left unnamed, the start picks a ticket's kind from its children as they are then, and an agent the ticket has keeps its own.
	if len(f.choices.Kinds) > 0 && !f.picksKind() {
		request.Kind = f.choices.Kinds[f.kindAt]
	}
	// The default is left unnamed, as ng start leaves it without --harness, so a stopped agent on another harness still starts.
	if len(f.choices.Harnesses) > 0 && f.choices.Harnesses[f.harness] != f.choices.DefaultHarness {
		request.Harness = f.choices.Harnesses[f.harness]
	}
	request.Repos = f.repoChoice()
	if f.offersMain() {
		request.Main = f.main.Name
	}
	return request
}

// defaultTicks is whether each repo of choices starts ticked: the ones a start clones when its repos are left unsaid.
func defaultTicks(choices agent.ChoicesResult) []bool {
	ticks := make([]bool, len(choices.Repos))
	for i, repo := range choices.Repos {
		_, ticks[i] = ng.FindRepo(choices.DefaultRepos, repo)
	}
	return ticks
}

// repoChoice leaves the repos unsaid while they are ticked as they started, as ng start leaves them without a flag.
// A stopped agent with other repos then still starts.
func (f startForm) repoChoice() ng.RepoChoice {
	if slices.Equal(f.ticked, defaultTicks(*f.choices)) {
		return ng.RepoChoice{}
	}
	var only []string
	for _, repo := range f.tickedRepos() {
		only = append(only, repo.Name)
	}
	switch len(only) {
	case 0:
		return ng.RepoChoice{Pick: ng.ReposNone}
	case len(f.choices.Repos):
		return ng.RepoChoice{Pick: ng.ReposAll}
	}
	return ng.RepoChoice{Pick: ng.ReposNamed, Names: only}
}

// refused is why ng start would refuse what is typed so far, checked as it is typed, and nil before anything is.
func (f startForm) refused() *ng.Diagnostic {
	if f.choices == nil || f.target == "" {
		return nil
	}
	return f.request().Check()
}

func submit(m model) (model, tea.Cmd) {
	form := *m.form
	if form.choices == nil || form.refused() != nil {
		return m, nil
	}
	request := form.request()
	switch {
	case request.Target == "":
		form.problem = "Type a ticket or a name."
	case m.starting(request.Target):
		form.problem = request.Target + " is already starting."
	default:
		m.form = nil
		return m.startNow(request, form.rowKind())
	}
	m.form = &form
	return m, nil
}
