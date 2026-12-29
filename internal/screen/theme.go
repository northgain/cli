package screen

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/ng"
)

// theme is the design's colours. Orange marks where the user is, and never a status.
type theme struct {
	background, tint, border  color.Color
	text, secondary, dim      color.Color
	orange                    color.Color
	blue, yellow, green, rose color.Color
}

func newTheme() theme {
	return theme{
		background: lipgloss.Color("#131417"), tint: lipgloss.Color("#24262D"), border: lipgloss.Color("#3F424A"),
		text: lipgloss.Color("#E6E6E3"), secondary: lipgloss.Color("#A0A3AB"), dim: lipgloss.Color("#868993"),
		orange: lipgloss.Color("#F45A16"),
		blue:   lipgloss.Color("#6CB6FF"), yellow: lipgloss.Color("#FFD23F"), green: lipgloss.Color("#5FD38D"), rose: lipgloss.Color("#FF6B7A"),
	}
}

func (t theme) behind() theme {
	return theme{
		background: t.background, tint: t.background, border: t.border,
		text: t.border, secondary: t.border, dim: t.border, orange: t.border,
		blue: t.border, yellow: t.border, green: t.border, rose: t.border,
	}
}

type span struct {
	text  string
	color color.Color
	bold  bool
	// fill is the span's own background, and nil leaves it the line's.
	fill color.Color
}

func (t theme) plain(text string) span  { return span{text: text, color: t.text} }
func (t theme) bold(text string) span   { return span{text: text, color: t.text, bold: true} }
func (t theme) faint(text string) span  { return span{text: text, color: t.dim} }
func (t theme) second(text string) span { return span{text: text, color: t.secondary} }

func (t theme) chip(text string, fill color.Color) span {
	return span{text: " " + text + " ", color: t.background, bold: true, fill: fill}
}

func (t theme) status(state ng.AgentState) span {
	symbol, in := "·", t.secondary
	switch state {
	case ng.AgentBlocked:
		symbol, in = "?", t.yellow
	case ng.AgentWorking:
		symbol, in = "●", t.blue
	case ng.AgentWaiting:
		symbol = "○"
	case ng.AgentDone:
		symbol, in = "✓", t.green
	case ng.AgentStopped:
		symbol, in = "■", t.dim
	case ng.AgentFailed:
		symbol, in = "✗", t.rose
	case ng.AgentRunning:
		symbol = "◇"
	case ng.AgentStarting:
		symbol = "◌"
	}
	return span{text: symbol, color: in}
}

// badge is a status as its row shows it. Only a blocked one is reversed, so it is seen first.
func (t theme) badge(state ng.AgentState) span {
	looks := t.status(state)
	if state == ng.AgentBlocked {
		return t.chip(looks.text, looks.color)
	}
	looks.text = " " + looks.text + " "
	return looks
}

func (t theme) line(width int, fill color.Color, left, right []span) string {
	room := width - widthOf(right)
	if len(right) > 0 {
		room--
	}
	var drawn strings.Builder
	for _, s := range left {
		s.text = cut(s.text, room)
		room -= lipgloss.Width(s.text)
		drawn.WriteString(s.render(fill))
	}
	gap := max(room, 0)
	if len(right) > 0 {
		gap++
	}
	drawn.WriteString(span{text: strings.Repeat(" ", gap)}.render(fill))
	for _, s := range right {
		drawn.WriteString(s.render(fill))
	}
	return drawn.String()
}

func (s span) render(fill color.Color) string {
	if s.text == "" {
		return ""
	}
	if s.fill != nil {
		fill = s.fill
	}
	style := lipgloss.NewStyle().Background(fill).Bold(s.bold)
	if s.color != nil {
		style = style.Foreground(s.color)
	}
	return style.Render(s.text)
}

func widthOf(spans []span) int {
	width := 0
	for _, s := range spans {
		width += lipgloss.Width(s.text)
	}
	return width
}

func cut(text string, width int) string {
	if lipgloss.Width(text) <= width {
		return text
	}
	if width <= 0 {
		return ""
	}
	runes := []rune(text)
	for len(runes) > 0 && lipgloss.Width(string(runes))+1 > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

func wrap(text string, width int) []string {
	return strings.Split(lipgloss.Wrap(text, max(width, 1), ""), "\n")
}

func clamp(lines []string, most int) []string {
	most = max(most, 1)
	if len(lines) <= most {
		return lines
	}
	if most == 1 {
		// The line fits, so it is made too long for cut to mark it.
		return []string{cut(lines[0]+"…", lipgloss.Width(lines[0]))}
	}
	return append(lines[:most-1], "…")
}

func wording(problem ng.Diagnostic) string { return problem.Summary + ": " + problem.Detail }

func wrapNames(says string, names []string, width int) []string {
	listed := slices.Clone(names)
	for i := range len(listed) - 1 {
		listed[i] += ","
	}
	return wrapWords(says, listed, width)
}

// wrapWords is first, then words, each whole on its line. wrap would break one at its dash.
func wrapWords(first string, words []string, width int) []string {
	lines, line := []string{}, first
	for _, word := range words {
		if lipgloss.Width(line+" "+word) > width {
			lines, line = append(lines, line), word
			continue
		}
		line += " " + word
	}
	return append(lines, line)
}

// oneLine is text for the one line of the bottom bar, without what the user's terminal would obey.
func oneLine(text string) string {
	return strings.ReplaceAll(ng.Printable(text), "\n", "; ")
}
