package screen

import (
	"image/color"
	"math"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/ng"
)

// theme is ng's colours on one terminal. Orange marks where the user is, and never a status.
type theme struct {
	palette
	// background is behind everything, and nil leaves the terminal's own.
	background        color.Color
	bar, tint, border color.Color
	// selected is behind what is selected in a live session.
	selected color.Color
}

// palette is the colours of text, and of the chips ink is written on.
type palette struct {
	ink, text, secondary, dim color.Color
	orange                    color.Color
	blue, yellow, green, rose color.Color
	session                   sessionColors
}

// sessionColors are what a session draws in where its agent picks no colour, and nil leaves the terminal's own.
type sessionColors struct {
	background, text color.Color
}

// ng's own dark background, for a terminal whose own it does not know or cannot use, and the text on it.
const darkBackground, darkText = "#131417", "#E6E6E3"

func darkPalette() palette {
	return palette{
		ink: lipgloss.Color(darkBackground), text: lipgloss.Color(darkText), secondary: lipgloss.Color("#C3C6CD"), dim: lipgloss.Color("#B0B3BC"),
		orange: lipgloss.Color("#FF6A26"),
		blue:   lipgloss.Color("#7ABDFF"), yellow: lipgloss.Color("#FFD23F"), green: lipgloss.Color("#5FD38D"), rose: lipgloss.Color("#FF9CA5"),
	}
}

func lightPalette() palette {
	return palette{
		ink: lipgloss.Color("#FFFFFF"), text: lipgloss.Color("#1F2126"), secondary: lipgloss.Color("#41454E"), dim: lipgloss.Color("#505560"),
		orange: lipgloss.Color("#C2410C"),
		blue:   lipgloss.Color("#1A56B0"), yellow: lipgloss.Color("#704300"), green: lipgloss.Color("#146437"), rose: lipgloss.Color("#AB1F2B"),
		// A harness already running stays in its dark colours, which do not read on a light background.
		session: sessionColors{background: lipgloss.Color(darkBackground), text: lipgloss.Color(darkText)},
	}
}

// newTheme is the palette that reads on the terminal's background, or on ng's own dark one when neither does or background is nil.
// shown is a colour as the terminal shows it, which is another when it has only 256.
func newTheme(background color.Color, shown func(color.Color) color.Color) theme {
	if background != nil {
		for _, p := range []palette{darkPalette(), lightPalette()} {
			if t := p.on(background, shown); t.reads(background, shown) {
				return t
			}
		}
	}
	own := lipgloss.Color(darkBackground)
	t := darkPalette().on(own, shown)
	t.background, t.session = own, sessionColors{background: own, text: t.text}
	return t
}

// on mixes the fills from the terminal's background, so they stand out from any by as much.
func (p palette) on(background color.Color, shown func(color.Color) color.Color) theme {
	const barPercent, tintPercent, borderPercent = 5, 9, 25
	if shown(background) != background {
		// The nearest of few colours to a mix can be a strong one. Ink is near black or white, so its mixes stay grey.
		background = p.ink
	}
	t := theme{palette: p, bar: mix(background, p.text, barPercent), tint: mix(background, p.text, tintPercent), border: mix(background, p.text, borderPercent)}
	t.selected = t.tint
	if p.session.background != nil {
		t.selected = mix(p.session.background, p.session.text, tintPercent)
	}
	return t
}

func (t theme) reads(background color.Color, shown func(color.Color) color.Color) bool {
	bar, tint := shown(t.bar), shown(t.tint)
	for _, text := range []color.Color{t.text, t.secondary, t.dim, t.blue, t.yellow, t.green, t.rose} {
		text = shown(text)
		if min(contrast(text, background), contrast(text, bar), contrast(text, tint)) < leastContrast {
			return false
		}
	}
	return true
}

// leastContrast is what WCAG asks of text.
const leastContrast = 4.5

// contrast is WCAG's contrast ratio, from 1 to 21.
func contrast(a, b color.Color) float64 {
	luminance := func(c color.Color) float64 {
		linear := func(channel uint32) float64 {
			v := float64(channel) / 0xffff
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		r, g, b, _ := c.RGBA()
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	lighter, darker := max(luminance(a), luminance(b)), min(luminance(a), luminance(b))
	return (lighter + 0.05) / (darker + 0.05)
}

func mix(from, to color.Color, percent uint32) color.Color {
	r, g, b, _ := from.RGBA()
	toR, toG, toB, _ := to.RGBA()
	channel := func(a, b uint32) uint8 { return uint8((a*(100-percent) + b*percent) / 100 >> 8) } //nolint:gosec // a channel has 16 bits
	return color.RGBA{R: channel(r, toR), G: channel(g, toG), B: channel(b, toB), A: 0xff}
}

func (t theme) behind() theme {
	return theme{
		palette: palette{
			ink: t.ink, text: t.border, secondary: t.border, dim: t.border, orange: t.border,
			blue: t.border, yellow: t.border, green: t.border, rose: t.border,
		},
		background: t.background, border: t.border,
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
	return span{text: " " + text + " ", color: t.ink, bold: true, fill: fill}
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
	if fill == nil {
		fill = t.background
	}
	room := roomLeft(width, right)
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

// fits reports whether line draws left whole beside right.
func fits(width int, left, right []span) bool {
	return widthOf(left) <= roomLeft(width, right)
}

// roomLeft is the cells line leaves for its left spans: one cell always parts them from any right ones.
func roomLeft(width int, right []span) int {
	if len(right) == 0 {
		return width
	}
	return width - widthOf(right) - 1
}

func (s span) render(fill color.Color) string {
	if s.text == "" {
		return ""
	}
	if s.fill != nil {
		fill = s.fill
	}
	style := lipgloss.NewStyle().Bold(s.bold)
	if fill != nil {
		style = style.Background(fill)
	}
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
	// A cut that ends between words, or after a separator, would leave it hanging before the mark.
	return strings.TrimSuffix(strings.TrimRight(string(runes), " "), strings.TrimRight(dot, " ")) + "…"
}

func wrap(text string, width int) []string {
	return strings.Split(lipgloss.Wrap(text, max(width, 1), ""), "\n")
}

// clamp keeps at most that many lines, and ends those it cuts with the mark.
func clamp(lines []string, most int, mark string) []string {
	most = max(most, 1)
	if len(lines) <= most {
		return lines
	}
	if most == 1 {
		// The line fits, so it is made too long for cut to mark it.
		return []string{cut(lines[0]+"…", lipgloss.Width(lines[0]))}
	}
	return append(lines[:most-1:most-1], mark)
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
