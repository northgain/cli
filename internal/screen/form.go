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
	harnessField
	modelField
)

const fieldCount = 4

// startForm is what the user asks a new agent to be. Its choices are nil until they are read.
type startForm struct {
	choices *agent.ChoicesResult
	// unread is why the choices could not be read, and problem why the form cannot start the agent as it is filled.
	unread, problem string
	field           field
	kind, harness   int
	target, model   string
}

// mostTyped is longer than any ticket, name or model, so a paste of something else stops there.
const mostTyped = 64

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
		form.kind = max(slices.Index(msg.result.Kinds, ng.WorkerKind), 0)
	}
	m.form = &form
	return m
}

func (m model) formDialog(form startForm) dialog {
	t := m.theme
	const label = 11
	row := func(f field, name string, value ...span) []span {
		arrow, named := t.plain("  "), t.second(name)
		if form.field == f {
			arrow, named = span{text: "▸ ", color: t.orange}, t.plain(name)
		}
		named.text = " " + named.text + strings.Repeat(" ", max(label-lipgloss.Width(name), 1))
		return append([]span{arrow, named}, value...)
	}
	under := func(text string, in span) []span {
		in.text = strings.Repeat(" ", label+3) + text
		return []span{in}
	}
	lines := [][]span{nil}
	switch {
	case form.unread != "":
		for _, line := range wrap(form.unread, dialogWidth-6) {
			lines = append(lines, []span{{text: "  " + line, color: t.rose}})
		}
		return dialog{title: "New agent", lines: lines, cancel: closeForm}
	case form.choices == nil:
		return dialog{title: "New agent", lines: append(lines, []span{t.second("  Reading the kinds and harnesses…")}), cancel: closeForm}
	}
	lines = append(lines,
		row(kindField, "Kind", m.picked(form.choices.Kinds, form.kind, form.field == kindField, "none")...),
		nil,
		row(targetField, "Ticket", m.typedValue(form.target, form.field == targetField)...),
		under("A ticket, such as ng-141, or a name of your own.", t.faint("")),
		nil,
		row(harnessField, "Harness", m.pickedHarness(form)...),
		row(modelField, "Model", m.typedValue(form.model, form.field == modelField)...),
		under("Empty for the harness's default model.", t.faint("")),
	)
	if refused := form.refused(); refused != nil {
		lines = append(lines, nil)
		for _, line := range wrap(refused.Summary+": "+refused.Detail+".", dialogWidth-6) {
			lines = append(lines, []span{{text: "  " + line, color: t.rose}})
		}
	} else if form.problem != "" {
		lines = append(lines, nil, []span{{text: "  " + form.problem, color: t.rose}})
	}
	return dialog{
		title: "New agent",
		lines: lines,
		keys: []dialogKey{
			{keys: []string{"tab", "down"}, words: "next field", act: moveField(1)},
			{keys: []string{"shift+tab", "up"}, act: moveField(fieldCount - 1)},
			{keys: []string{"left"}, act: pick(-1)},
			{keys: []string{"right"}, words: "choose", act: pick(1)},
			{keys: []string{"enter"}, words: "start", act: submit},
			{keys: []string{"backspace"}, act: erase},
		},
		typed:  typeInto,
		cancel: closeForm,
	}
}

func (m model) picked(choices []string, at int, focused bool, none string) []span {
	t := m.theme
	if len(choices) == 0 {
		return []span{t.faint(none)}
	}
	edge := t.faint
	if focused {
		edge = t.second
	}
	return []span{edge("‹ "), t.bold(choices[at]), edge(" ›")}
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
		form.field = (form.field + by) % fieldCount
		m.form = &form
		return m, nil
	}
}

func pick(by int) func(model) (model, tea.Cmd) {
	return func(m model) (model, tea.Cmd) {
		form := *m.form
		if form.choices == nil {
			return m, nil
		}
		turn := func(at *int, choices []string) {
			if len(choices) > 0 {
				*at = (*at + by + len(choices)) % len(choices)
			}
		}
		switch form.field {
		case kindField:
			turn(&form.kind, form.choices.Kinds)
		case harnessField:
			turn(&form.harness, form.choices.Harnesses)
		case targetField, modelField:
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
	case kindField, harnessField:
		return m, nil
	}
	form.problem = ""
	m.form = &form
	return m, nil
}

func (f startForm) request() ng.StartRequest {
	request := ng.StartRequest{Target: f.target, Model: f.model}
	if len(f.choices.Kinds) > 0 {
		request.Kind = f.choices.Kinds[f.kind]
	}
	// The default is left unnamed, as ng start leaves it without --harness, so a stopped agent on another harness still starts.
	if len(f.choices.Harnesses) > 0 && f.choices.Harnesses[f.harness] != f.choices.DefaultHarness {
		request.Harness = f.choices.Harnesses[f.harness]
	}
	return request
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
		return m.startNow(request)
	}
	m.form = &form
	return m, nil
}
