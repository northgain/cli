package screen

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/terminaltest"
)

// The numbers of some of the library's profiles, whose module ng does not import.
const (
	noColours = 2
	ansi256   = 4
	trueColor = 5
)

func TestNewTheme_EveryTextReadsWhateverTheTerminalsBackground(t *testing.T) {
	for _, terminal := range []struct {
		name, background string
		palette          palette
		ownBackground    bool
	}{
		{name: "black", background: "#000000", palette: darkPalette()},
		{name: "Solarized dark", background: "#002B36", palette: darkPalette()},
		{name: "Dracula", background: "#282A36", palette: darkPalette()},
		{name: "Nord", background: "#2E3440", palette: darkPalette()},
		{name: "white", background: "#FFFFFF", palette: lightPalette()},
		{name: "Solarized light", background: "#FDF6E3", palette: lightPalette()},
		{name: "Catppuccin Latte", background: "#EFF1F5", palette: lightPalette()},
		{name: "Tokyo Night Day", background: "#E1E2E7", palette: lightPalette()},
		{name: "Gruvbox light, soft", background: "#F2E5BC", palette: lightPalette()},
		{name: "mid grey", background: "#808080", ownBackground: true},
		{name: "green", background: "#13773D", ownBackground: true},
		{name: "blue", background: "#0000FF", ownBackground: true},
	} {
		for name, profile := range map[string]tea.ColorProfileMsg{"TrueColor": {Profile: trueColor}, "ANSI256": {Profile: ansi256}} {
			t.Run(terminal.name+" with "+name, func(t *testing.T) {
				if got := profile.String(); got != name {
					t.Fatalf("the profile is %s, want %s", got, name)
				}
				background := lipgloss.Color(terminal.background)
				theme := newTheme(background, profile.Convert)
				if own := theme.background != nil; own != terminal.ownBackground {
					t.Fatalf("ng draws its own background: %t, want %t", own, terminal.ownBackground)
				}
				if terminal.ownBackground {
					background = profile.Convert(theme.background)
				} else if theme.palette != terminal.palette {
					t.Fatal("it has the other palette")
				}
				for name, text := range map[string]color.Color{
					"text": theme.text, "secondary": theme.secondary, "dim": theme.dim,
					"blue": theme.blue, "yellow": theme.yellow, "green": theme.green, "rose": theme.rose,
				} {
					for on, fill := range map[string]color.Color{"the background": background, "the top bar": profile.Convert(theme.bar), "the selected row": profile.Convert(theme.tint)} {
						if got := contrast(profile.Convert(text), fill); got < leastContrast {
							t.Errorf("%s on %s has a contrast of %.1f, want at least %.1f", name, on, got, leastContrast)
						}
					}
				}
				for name, chip := range map[string]color.Color{"orange": theme.orange, "yellow": theme.yellow} {
					if got := contrast(profile.Convert(theme.ink), profile.Convert(chip)); got < leastContrast {
						t.Errorf("ink on %s has a contrast of %.1f, want at least %.1f", name, got, leastContrast)
					}
				}
			})
		}
	}
}

func TestDraw_ATerminalThatDoesNotAnswerIsFilledWithNgsOwnBackground(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})

	for i, line := range strings.Split(m.draw(), "\n") {
		if !strings.Contains(line, code(48, lipgloss.Color(darkBackground))) && i > 0 {
			t.Errorf("line %d is not filled: %q", i, line)
		}
	}
}

func TestDraw_OnlyTheTopBarTheSelectedRowAndChipsAreFilled(t *testing.T) {
	m := shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}), listed("bravo", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}))
	m, _ = update(t, m, tea.BackgroundColorMsg{Color: color.Black})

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
	m, _ = update(t, m, tea.BackgroundColorMsg{Color: color.Black})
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
	before, _ := update(t, shown(t, 140, 42), tea.BackgroundColorMsg{Color: color.White})

	after, _ := update(t, before, tea.BackgroundColorMsg{})

	if after.theme != before.theme {
		t.Error("the colours changed")
	}
}

func TestUpdate_TheColoursFitTheTerminalWhicheverOfItsAnswersComesFirst(t *testing.T) {
	solarized, few := tea.BackgroundColorMsg{Color: lipgloss.Color("#002B36")}, tea.ColorProfileMsg{Profile: ansi256}
	want := newTheme(solarized.Color, few.Convert)
	if want == newTheme(solarized.Color, everyColour) {
		t.Fatal("256 colours change nothing")
	}
	for name, answers := range map[string][]tea.Msg{"its background": {solarized, few}, "its number of colours": {few, solarized}} {
		t.Run(name, func(t *testing.T) {
			m := shown(t, 140, 42)

			for _, answer := range answers {
				m, _ = update(t, m, answer)
			}

			if m.theme != want {
				t.Error("the colours are not those for its background with 256 colours")
			}
		})
	}
}

func TestUpdate_ATerminalWithoutColoursIsStillDrawn(t *testing.T) {
	m, _ := update(t, shown(t, 140, 42), tea.ColorProfileMsg{Profile: noColours})

	m, _ = update(t, m, tea.BackgroundColorMsg{Color: color.White})

	if got := text(m); !strings.Contains(got, "Workers") {
		t.Errorf("the screen is %q", got)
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

func TestCut_LeavesNoBlankOrSeparatorHangingBeforeTheMark(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		width int
		want  string
	}{
		{name: "text that fits", text: "ng-125 · fix it", width: 15, want: "ng-125 · fix it"},
		{name: "a cut inside a word", text: "ng-125 · fix it", width: 12, want: "ng-125 · fi…"},
		{name: "a cut after a blank", text: "ng-125 · fix it", width: 14, want: "ng-125 · fix…"},
		{name: "a cut after a separator", text: "ng-125 · fix it", width: 10, want: "ng-125…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cut(tt.text, tt.width); got != tt.want {
				t.Errorf("cut(%q, %d) = %q, want %q", tt.text, tt.width, got, tt.want)
			}
		})
	}
}
