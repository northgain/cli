package screen

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/terminaltest"
)

func TestNewTheme_EveryTextReadsOnCommonTerminals(t *testing.T) {
	// The least contrast WCAG asks of text.
	const least = 4.5
	for _, terminal := range []struct {
		name, background string
		dark             bool
	}{
		{name: "black", background: "#000000", dark: true},
		{name: "Solarized dark", background: "#002B36", dark: true},
		{name: "Dracula", background: "#282A36", dark: true},
		{name: "Nord", background: "#2E3440", dark: true},
		{name: "white", background: "#FFFFFF"},
		{name: "Solarized light", background: "#FDF6E3"},
		{name: "Catppuccin Latte", background: "#EFF1F5"},
	} {
		t.Run(terminal.name, func(t *testing.T) {
			background := lipgloss.Color(terminal.background)
			theme := newTheme(background)
			if dark := theme.palette == darkPalette(); dark != terminal.dark {
				t.Fatalf("it has the dark palette: %t, want %t", dark, terminal.dark)
			}
			texts := map[string]color.Color{
				"text": theme.text, "secondary": theme.secondary, "dim": theme.dim,
				"blue": theme.blue, "yellow": theme.yellow, "green": theme.green, "rose": theme.rose,
			}
			for name, text := range texts {
				for on, fill := range map[string]color.Color{"the background": background, "the top bar": theme.bar, "the selected row": theme.tint} {
					if got := contrast(text, fill); got < least {
						t.Errorf("%s on %s has a contrast of %.1f, want at least %.1f", name, on, got, least)
					}
				}
			}
			for name, chip := range map[string]color.Color{"orange": theme.orange, "yellow": theme.yellow} {
				if got := contrast(theme.ink, chip); got < least {
					t.Errorf("ink on %s has a contrast of %.1f, want at least %.1f", name, got, least)
				}
			}
		})
	}
}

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

func TestDraw_OnlyTheTopBarTheSelectedRowAndChipsAreFilled(t *testing.T) {
	m := shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}), listed("bravo", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}))

	var filled []string
	for _, line := range strings.Split(m.draw(), "\n") {
		if strings.Contains(line, "48;2;") {
			filled = append(filled, line)
		}
	}

	if len(filled) != 2 || !strings.Contains(filled[0], "docker") || !strings.Contains(filled[1], "alpha") {
		t.Errorf("%d lines have a background, want the top bar and alpha's row:\n%s", len(filled), strings.Join(filled, "\n"))
	}
}

func TestDraw_ALiveSessionIsDarkOnALightTerminalAndTheTerminalsOwnOnADarkOne(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	sessionLine := func(m model) string { return strings.Split(m.draw(), "\n")[m.sessionArea().Min.Y] }

	if got := sessionLine(m); strings.Contains(got, "48;2;") {
		t.Errorf("the session is filled on a dark terminal: %q", got)
	}
	m, _ = update(t, m, tea.BackgroundColorMsg{Color: color.White})

	if got := m.View().Cursor; got == nil || got.Color != lightPalette().session.text {
		t.Errorf("the cursor is %+v, want it in the session's text colour", got)
	}
	if got := sessionLine(m); !strings.Contains(got, code(48, lightPalette().session.background)) || !strings.Contains(got, code(38, lightPalette().session.text)) {
		t.Errorf("the session is not in its own colours on a light terminal: %q", got)
	}
}

func TestUpdate_ABackgroundThatCannotBeReadChangesNothing(t *testing.T) {
	before := shown(t, 140, 42)

	after, _ := update(t, before, tea.BackgroundColorMsg{})

	if after.theme != before.theme {
		t.Error("the colours changed")
	}
}

func TestRun_TheScreenFollowsTheTerminalsBackground(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("NO_COLOR", "")
	const asks = "\x1b]11;?"
	terminal := terminaltest.Open(t, 140, 42)
	s := runningScreen{Terminal: terminal, ended: make(chan error, 1)}
	go func() {
		_, err := screenOn(terminal, &heldDocker{held: make(chan struct{})}).Run(t.Context())
		s.ended <- err
	}()

	terminal.WaitUntil(t, "ng to ask for the background", s.ended, terminal.Shows(asks))
	terminal.Press(t, "\x1b]11;rgb:ffff/ffff/ffff\x1b\\")
	terminal.WaitUntil(t, "the light colours", s.ended, terminal.Shows(code(48, lightPalette().orange)))
	terminal.Forget()
	terminal.Press(t, "\x1b[I")
	terminal.WaitUntil(t, "ng to ask again on focus", s.ended, terminal.Shows(asks))
	terminal.Press(t, "\x1b]11;rgb:0000/0000/0000\x1b\\")
	terminal.WaitUntil(t, "the dark colours", s.ended, terminal.Shows(code(48, darkPalette().orange)))
	s.quit(t)
}

// code is the part of an escape sequence that draws in c: as text for 38, and behind it for 48.
func code(where int, c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("%d;2;%d;%d;%d", where, r>>8, g>>8, b>>8)
}
