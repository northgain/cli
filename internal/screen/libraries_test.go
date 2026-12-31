package screen

import (
	"bytes"
	"context"
	"image"
	"io"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/cvt"
	"charm.land/lipgloss/v2"
)

// TestLibraries_DrawASessionInsideABorder proves a wide character keeps its two cells and leaves the border whole.
func TestLibraries_DrawASessionInsideABorder(t *testing.T) {
	session := cvt.NewSafeEmulator(6, 2)
	if _, err := session.Write([]byte("日本 a\r\n✓ ok")); err != nil {
		t.Fatal(err)
	}
	canvas := lipgloss.NewCanvas(8, 4)
	canvas.Compose(lipgloss.NewLayer(lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(8).Height(4).Render("")))

	session.Draw(canvas, image.Rect(1, 1, 7, 3))

	want := "╭──────╮\n│日本 a│\n│✓ ok  │\n╰──────╯"
	if got := canvas.Render(); got != want {
		t.Errorf("screen =\n%s\nwant\n%s", got, want)
	}
}

// TestLibraries_ShiftEnterReachesTheSessionAsEnterUnlessAsked proves the screen must send its own bytes for shift+enter
// while the container's tmux asks for neither protocol that tells it from enter.
func TestLibraries_ShiftEnterReachesTheSessionAsEnterUnlessAsked(t *testing.T) {
	const shiftEnter = "\x1b[13;2u"
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	last, err := tea.NewProgram(firstKey{}, tea.WithContext(ctx), tea.WithInput(bytes.NewBufferString(shiftEnter)),
		tea.WithOutput(io.Discard), tea.WithoutSignals()).Run()
	if err != nil {
		t.Fatal(err)
	}
	key, ok := last.(firstKey)
	if !ok || tea.KeyPressMsg(key).String() != "shift+enter" {
		t.Fatalf("Bubble Tea read %+v, want shift+enter", last)
	}

	tests := []struct {
		name string
		asks string
		want string
	}{
		{name: "asked for neither", want: "\r"},
		{name: "asked for the kitty keyboard protocol", asks: "\x1b[>1u", want: shiftEnter},
		{name: "asked for modifyOtherKeys", asks: "\x1b[>4;2m", want: "\x1b[27;2;13~"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sentFor(ctx, t, tt.asks, tea.Key(key)); got != tt.want {
				t.Errorf("the session was sent %q, want %q", got, tt.want)
			}
		})
	}
}

// sentFor is what the emulator sends for key once the program in it has written asks.
func sentFor(ctx context.Context, t *testing.T, asks string, key tea.Key) string {
	t.Helper()
	session := cvt.NewSafeEmulator(6, 2)
	if _, err := session.Write([]byte(asks)); err != nil {
		t.Fatal(err)
	}
	stop := context.AfterFunc(ctx, func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	})
	defer stop()
	var sending sync.WaitGroup
	sending.Go(func() { session.SendKey(cvt.KeyPressEvent(key)) })
	sent := make([]byte, 16)
	n, err := session.Read(sent)
	sending.Wait()
	if err != nil {
		t.Fatal(err)
	}
	return string(sent[:n])
}

type firstKey tea.Key

func (firstKey) Init() tea.Cmd  { return nil }
func (firstKey) View() tea.View { return tea.NewView("") }

func (k firstKey) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if press, ok := msg.(tea.KeyPressMsg); ok {
		return firstKey(press), tea.Quit
	}
	return k, nil
}
