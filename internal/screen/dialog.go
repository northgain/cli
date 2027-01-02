package screen

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// dialog is a box drawn over the dimmed screen. While it is open it takes every key: its own, any other it takes as typed,
// and esc, which cancels it.
type dialog struct {
	title string
	lines [][]span
	keys  []dialogKey
	// typed takes the text of a key that is none of keys, or of a paste, and is nil for a dialog that takes no text.
	typed  func(m model, text string) (model, tea.Cmd)
	cancel func(m model) (model, tea.Cmd)
}

// dialogKey is what pressing any of keys does. A key with no words is not named under the dialog's lines.
type dialogKey struct {
	keys  []string
	words string
	act   func(m model) (model, tea.Cmd)
}

// dialog is the one open, if any. The questions use cases wait on come first, in the order they came, before the dialog the user opened,
// and none is open while the user types to a session, so a question waits until they leave it.
func (m model) dialog() (dialog, bool) {
	switch {
	case !m.keysToList():
		return dialog{}, false
	case len(m.asking) > 0 && m.asking[0].move != nil:
		return m.moveDialog(m.asking[0]), true
	case len(m.asking) > 0:
		return m.removeDialog(m.asking[0]), true
	case m.quitting:
		return m.quitDialog(), true
	case m.form != nil:
		return m.formDialog(*m.form), true
	case m.handing != nil:
		return m.handDialog(*m.handing), true
	case m.help:
		return m.helpDialog(), true
	}
	return dialog{}, false
}

func (d dialog) press(m model, press tea.KeyPressMsg) (model, tea.Cmd) {
	pressed := press.String()
	if pressed == "esc" {
		return d.cancel(m)
	}
	for _, k := range d.keys {
		if slices.Contains(k.keys, pressed) {
			return k.act(m)
		}
	}
	if d.typed != nil && press.Text != "" {
		return d.typed(m, press.Text)
	}
	return m, nil
}

func (d dialog) paste(m model, paste tea.PasteMsg) (model, tea.Cmd) {
	if d.typed == nil {
		return m, nil
	}
	return d.typed(m, paste.Content)
}

func (m model) over(d dialog) string {
	t := m.theme
	const width = dialogWidth - 2
	var lines []string
	for _, line := range d.lines {
		lines = append(lines, t.line(width, nil, line, nil))
	}
	if hints := d.hints(t); len(hints) > 0 {
		lines = append(lines, t.line(width, nil, nil, nil), t.line(width, nil, hints, nil))
	}
	box := m.panel(box{width: dialogWidth, height: len(lines) + 2, title: d.title, focused: true, lines: lines})

	behind := m
	behind.theme = t.behind()
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(behind.frame()),
		lipgloss.NewLayer(strings.Join(box, "\n")).X((m.width-dialogWidth)/2).Y((m.height-len(box))/2),
	).Render()
}

// indented is a dialog's plain lines, under a blank one.
func (t theme) indented(lines []string) [][]span {
	text := [][]span{nil}
	for _, line := range lines {
		text = append(text, []span{t.plain("  " + line)})
	}
	return text
}

func (d dialog) hints(t theme) []span {
	var hints []span
	for _, k := range d.keys {
		if k.words == "" {
			continue
		}
		if len(hints) == 0 {
			hints = append(hints, t.plain("  "))
		}
		hints = append(hints, t.bold(strings.Join(k.keys, "/")), t.faint(" "+k.words+"  "))
	}
	if len(hints) > 0 {
		hints = append(hints, t.bold("esc"), t.faint(" cancel"))
	}
	return hints
}

// problem is why a dialog cannot go on, wrapped and indented as its plain lines are, in the colour of a problem.
func (t theme) problem(text string) [][]span {
	var lines [][]span
	for _, line := range wrap(text, dialogWidth-6) {
		lines = append(lines, []span{{text: "  " + line, color: t.rose}})
	}
	return lines
}
