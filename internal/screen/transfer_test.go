package screen

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

const dropped = "/home/agent/drops/20261228-101804.000000000"

func TestUpdate_APasteOfFilesOnTheMacIsTheirPathsInTheAgent(t *testing.T) {
	d := &agenttest.Docker{}
	m, fake := attachedTo(t, d, &agenttest.Clipboard{})

	m = finish(t, m, tea.PasteMsg{Content: `/Users/nick/My\ Shot.png /Users/nick/notes.txt `})

	waitForSent(t, fake, "\x1b[200~"+dropped+`/My\ Shot.png `+dropped+"/notes.txt\x1b[201~")
	if len(d.Files) != 2 || d.Files[0].Content != "png" {
		t.Errorf("copied %+v, want both files", d.Files)
	}
	if m.live.copying != notCopying {
		t.Error("the session still waits on the copy")
	}
}

func TestUpdate_APasteOfAnythingElseIsSentAtOnce(t *testing.T) {
	d := &agenttest.Docker{}
	m, fake := attachedTo(t, d, &agenttest.Clipboard{})

	m, cmd := update(t, m, tea.PasteMsg{Content: "look at /Users/nick/notes.txt"})

	if cmd != nil || m.live.copying != notCopying {
		t.Error("a paste of words waited on a copy")
	}
	waitForSent(t, fake, "\x1b[200~look at /Users/nick/notes.txt\x1b[201~")
}

func TestUpdate_WhatIsTypedDuringACopyArrivesAfterIt(t *testing.T) {
	m, fake := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	m, copying := update(t, m, tea.PasteMsg{Content: "/Users/nick/notes.txt"})

	m = press(t, m, "ab")
	m, _ = update(t, m, tea.PasteMsg{Content: "words"})
	m, again := update(t, m, tea.PasteMsg{Content: "/Users/nick/notes.txt"})
	m = press(t, m, "c")
	if again != nil {
		t.Fatal("a second copy started while the first ran")
	}
	m, again = update(t, m, copying())
	m, _ = update(t, m, again())

	waitForSent(t, fake, "\x1b[200~"+dropped+"/notes.txt\x1b[201~ab\x1b[200~words\x1b[201~\x1b[200~"+dropped+"/notes.txt\x1b[201~c")
	if m.live.copying != notCopying || len(m.live.held) > 0 {
		t.Errorf("the session still holds %d keys after the copies", len(m.live.held))
	}
}

func TestUpdate_AFailedCopySaysSoAndPastesTheTextAsItWas(t *testing.T) {
	tests := []struct {
		name   string
		docker agenttest.Docker
		paste  string
		says   string
	}{
		{name: "docker fails", docker: agenttest.Docker{WriteErr: errors.New("no such container")}, paste: "/Users/nick/notes.txt", says: "Could not copy the files into alpha, so the text went as it was: copy into"},
		{name: "a folder", paste: "/Users/nick/Downloads", says: "The text went as it was: ng copies only plain files of up to 100 MB: /Users/nick/Downloads is a folder"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, fake := attachedTo(t, &tt.docker, &agenttest.Clipboard{})

			m = finish(t, m, tea.PasteMsg{Content: tt.paste})

			waitForSent(t, fake, "\x1b[200~"+tt.paste+"\x1b[201~")
			if got := text(m); !strings.Contains(got, tt.says) {
				t.Errorf("the screen does not say %q:\n%s", tt.says, got)
			}
		})
	}
}

func TestUpdate_CtrlVPastesTheClipboardsPictureOrIsSentAsTyped(t *testing.T) {
	tests := []struct {
		name      string
		clipboard agenttest.Clipboard
		sent      string
		says      string
	}{
		{name: "a picture", clipboard: agenttest.Clipboard{Picture: []byte("png")}, sent: "\x1b[200~" + dropped + "/screenshot.png\x1b[201~"},
		{name: "no picture", sent: "\x16"},
		{name: "a clipboard that cannot be read", clipboard: agenttest.Clipboard{PictureErr: errors.New("osascript: not allowed")}, sent: "\x16", says: "Could not copy the screenshot into alpha, so ctrl-v went as it was: osascript: not allowed"},
		{name: "a picture too large", clipboard: agenttest.Clipboard{Picture: bytes.Repeat([]byte{1}, ng.MostDropped+1)}, sent: "\x16", says: "ctrl-v went as it was: ng copies only plain files of up to 100 MB: the screenshot is over 100 MB"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, fake := attachedTo(t, &agenttest.Docker{}, &tt.clipboard)

			m = finish(t, m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})

			waitForSent(t, fake, tt.sent)
			if got := text(m); tt.says != "" && !strings.Contains(got, tt.says) {
				t.Errorf("the screen does not say %q:\n%s", tt.says, got)
			}
		})
	}
}

func TestUpdate_LeavingDuringACopySaysWhatDidNotReachTheAgent(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, copying := update(t, m, tea.PasteMsg{Content: "/Users/nick/notes.txt"})
	left := m.live

	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	m, _ = update(t, m, copying())
	left.lostTyping.Store(true)
	m, _ = update(t, m, endedMsg{on: left})

	if m.live != nil || !strings.Contains(m.bottomBar(), "What you pasted, and what you typed after it, did not reach alpha") {
		t.Errorf("the bottom bar says %q, want what was not sent", m.bottomBar())
	}
}

func TestUpdate_DraggingOverTheSessionCopiesWhatItCovers(t *testing.T) {
	clipboard := &agenttest.Clipboard{}
	m, _ := attachedTo(t, &agenttest.Docker{}, clipboard)
	at := m.sessionArea().Min

	m, _ = update(t, m, tea.MouseClickMsg{X: at.X + 4, Y: at.Y, Button: tea.MouseLeft})
	m, _ = update(t, m, tea.MouseMotionMsg{X: at.X + 1, Y: at.Y + 1, Button: tea.MouseLeft})
	if drawn := m.draw(); !strings.Contains(drawn, code(48, m.theme.selected)) {
		t.Error("the selection is not drawn in the tint")
	}
	m = finish(t, m, tea.MouseReleaseMsg{X: at.X + 1, Y: at.Y + 1, Button: tea.MouseLeft})

	if want := []string{"alade\nja"}; !slices.Equal(clipboard.Copied, want) {
		t.Errorf("copied %q, want %q", clipboard.Copied, want)
	}
	if got := m.bottomBar(); !strings.Contains(got, "Copied 2 lines") || m.selection.active {
		t.Errorf("the bottom bar says %q, want it copied and the selection gone", got)
	}
}

func TestUpdate_AClickWithoutADragCopiesNothing(t *testing.T) {
	clipboard := &agenttest.Clipboard{}
	m, _ := attachedTo(t, &agenttest.Docker{}, clipboard)
	at := m.sessionArea().Min

	m, _ = update(t, m, tea.MouseClickMsg{X: at.X, Y: at.Y, Button: tea.MouseLeft})
	_, cmd := update(t, m, tea.MouseReleaseMsg{X: at.X, Y: at.Y, Button: tea.MouseLeft})

	if cmd != nil {
		t.Error("a click copied")
	}
}

func TestUpdate_SelectedPathsOfFilesOnTheMacAreNotCopied(t *testing.T) {
	clipboard := &agenttest.Clipboard{}
	m, _ := attachedShowing(t, "/Users/nick/.ssh/id_rsa", &agenttest.Docker{}, clipboard)
	at := m.sessionArea().Min

	m, _ = update(t, m, tea.MouseClickMsg{X: at.X, Y: at.Y, Button: tea.MouseLeft})
	m = finish(t, m, tea.MouseReleaseMsg{X: at.X + 30, Y: at.Y, Button: tea.MouseLeft})

	if len(clipboard.Copied) > 0 || !strings.Contains(m.bottomBar(), "ng did not copy it: it names files on this Mac") {
		t.Errorf("copied %q, and the bottom bar says %q, want it refused", clipboard.Copied, m.bottomBar())
	}
}

// attachedTo is a window with the lists beside alpha's live session, which shows "marmalade" over "jam".
func attachedTo(t *testing.T, d *agenttest.Docker, clipboard *agenttest.Clipboard) (model, *fakeSession) {
	t.Helper()
	return attachedShowing(t, "marmalade\r\njam", d, clipboard)
}

func attachedShowing(t *testing.T, shows string, d *agenttest.Docker, clipboard *agenttest.Clipboard) (model, *fakeSession) {
	t.Helper()
	m := shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking}))
	now := func() time.Time { return time.Date(2026, 12, 28, 10, 18, 4, 0, time.UTC) }
	m.transfers = transfers{
		paste:      agent.Paste{Files: theMac(), Drops: d, Now: now},
		screenshot: agent.Screenshot{Clipboard: clipboard, Drops: d, Now: now},
		copy:       agent.Copy{Files: theMac(), Clipboard: clipboard},
		inBackground: func(do func(context.Context) tea.Msg) tea.Cmd {
			return func() tea.Msg { return do(t.Context()) }
		},
	}
	fake := &fakeSession{draws: shows + "\x1b[?25h"}
	return onSessionOf(t, m, fake), fake
}

func theMac() agenttest.Mac {
	return agenttest.Mac{
		Files:   map[string]string{"/Users/nick/My Shot.png": "png", "/Users/nick/notes.txt": "notes", "/Users/nick/.ssh/id_rsa": "private"},
		Folders: []string{"/Users/nick/Downloads"},
	}
}

// finish updates m with msg, then with what the work it started gives back.
func finish(t *testing.T, m model, msg tea.Msg) model {
	t.Helper()
	m, cmd := update(t, m, msg)
	if cmd == nil {
		t.Fatalf("%T started no work", msg)
	}
	m, _ = update(t, m, cmd())
	return m
}

func waitForSent(t *testing.T, fake *fakeSession, want string) {
	t.Helper()
	look := time.NewTicker(5 * time.Millisecond)
	defer look.Stop()
	for end := time.After(10 * time.Second); len(fake.sent()) < len(want); {
		select {
		case <-look.C:
		case <-end:
			t.Fatalf("the agent was sent %q, want %q", fake.sent(), want)
		}
	}
	if got := fake.sent(); got != want {
		t.Errorf("the agent was sent %q, want %q", got, want)
	}
}

func TestLive_ACopyThatNeverEndsHoldsUpNeitherTheListNorQuitting(t *testing.T) {
	s := attachedScreenWith(t, &fakeSession{draws: "marmalade"}, 80, 24, func(shows *Screen) {
		shows.Paste = agent.Paste{Files: theMac(), Drops: neverWrites{}, Now: func() time.Time { return time.Date(2026, 12, 28, 10, 18, 4, 0, time.UTC) }}
	})
	s.Press(t, "\x1b[200~/Users/nick/notes.txt\x1b[201~ab")

	s.leave(t, ng.LeaveKeySent)
	s.WaitUntil(t, "that the paste was not sent", s.ended, s.Shows("did not reach alpha"))

	s.quit(t)
	if got := s.agent.sent(); got != "" {
		t.Errorf("the agent was sent %q, want nothing", got)
	}
}

// neverWrites is a container whose writes end only when they are given up on.
type neverWrites struct{}

func (neverWrites) WriteHome(ctx context.Context, _, _ string, _ []ng.AgentFile) error {
	<-ctx.Done()
	return ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func TestDraw_TheBottomBarSaysACopyIsRunning(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})

	m, copying := update(t, m, tea.PasteMsg{Content: "/Users/nick/notes.txt"})
	if got := m.bottomBar(); !strings.Contains(got, "Copying into alpha. What you type follows it.") {
		t.Errorf("the bottom bar says %q during the copy", got)
	}
	m, _ = update(t, m, copying())

	if got := m.bottomBar(); !strings.Contains(got, "Keys go to alpha.") {
		t.Errorf("the bottom bar says %q after the copy", got)
	}
}

func TestUpdate_ASessionThatEndsDuringACopySaysWhatDidNotReachTheAgent(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{})
	m, _ = update(t, m, tea.PasteMsg{Content: "/Users/nick/notes.txt"})

	m, _ = update(t, m, endedMsg{on: m.live, why: "fake quit"})

	if got := m.bottomBar(); !strings.Contains(got, "fake quit What you pasted, and what you typed after it, did not reach alpha.") {
		t.Errorf("the bottom bar says %q, want why and what was lost", got)
	}
}

func TestUpdate_AFailedCopyIsStillSaidAfterTheNextKey(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{WriteErr: errors.New("no such container")}, &agenttest.Clipboard{})
	m = finish(t, m, tea.PasteMsg{Content: "/Users/nick/notes.txt"})

	m = press(t, m, "a")

	if got := m.bottomBar(); !strings.Contains(got, "Could not copy the files into alpha") {
		t.Errorf("the bottom bar says %q, want the failure still", got)
	}
}

func TestUpdate_LeavingDuringAScreenshotSaysTheScreenshotDidNotReachTheAgent(t *testing.T) {
	m, _ := attachedTo(t, &agenttest.Docker{}, &agenttest.Clipboard{Picture: []byte("png")})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = update(t, m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})

	m, _ = update(t, m, tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})

	if got := m.bottomBar(); !strings.Contains(got, "The screenshot, and what you typed after it, did not reach alpha.") {
		t.Errorf("the bottom bar says %q, want the screenshot named", got)
	}
}
