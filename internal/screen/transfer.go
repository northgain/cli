package screen

import (
	"context"
	"fmt"
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// transfers carries files from the Mac into an agent's container, and text from a session onto the Mac's clipboard.
type transfers struct {
	paste      agent.Paste
	screenshot agent.Screenshot
	copy       agent.Copy
	// inBackground runs a transfer where the screen does not wait for it.
	inBackground func(func(context.Context) tea.Msg) tea.Cmd
}

type pastedMsg struct {
	on     *liveSession
	result agent.PasteResult
	err    error
}

// screenshotMsg keeps the ctrl-v that asked for the picture, to send as typed when there is none.
type screenshotMsg struct {
	on     *liveSession
	press  tea.KeyPressMsg
	result agent.ScreenshotResult
	err    error
}

type copiedMsg struct {
	lines  int
	result agent.CopyResult
	err    error
}

func (t transfers) pasteTo(on *liveSession, text string) tea.Cmd {
	return t.inBackground(func(ctx context.Context) tea.Msg {
		result, err := t.paste.Run(ctx, agent.PasteInput{Agent: on.agent, Text: text})
		return pastedMsg{on: on, result: result, err: err}
	})
}

func (t transfers) screenshotTo(on *liveSession, press tea.KeyPressMsg) tea.Cmd {
	return t.inBackground(func(ctx context.Context) tea.Msg {
		result, err := t.screenshot.Run(ctx, agent.ScreenshotInput{Agent: on.agent})
		return screenshotMsg{on: on, press: press, result: result, err: err}
	})
}

func (t transfers) copyOut(text string) tea.Cmd {
	return t.inBackground(func(ctx context.Context) tea.Msg {
		result, err := t.copy.Run(ctx, agent.CopyInput{Text: text})
		return copiedMsg{lines: strings.Count(text, "\n") + 1, result: result, err: err}
	})
}

// input passes a key, a paste or the wheel to the session. While files are copied in for an earlier paste it is held, so it arrives after them.
func (m model) input(msg tea.Msg) (model, tea.Cmd) {
	if m.live.copying != notCopying {
		m.live.held = append(m.live.held, msg)
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if pastesPicture(msg) {
			m.live.copying = copyingScreenshot
			return m, m.transfers.screenshotTo(m.live, msg)
		}
		m.live.key(msg)
	case tea.PasteMsg:
		// Only text that may be dropped files waits for the Mac to be looked at.
		if _, dropped := ng.DroppedPaths(msg.Content); dropped {
			m.live.copying = copyingPaste
			return m, m.transfers.pasteTo(m.live, msg.Content)
		}
		m.live.paste(msg.Content)
	case tea.MouseWheelMsg:
		m.live.wheel(msg)
	}
	return m, nil
}

// copiedIn sends what a copy for on gave, and says why when it is what was typed as it was.
func (m model) copiedIn(on *liveSession, send func(), problem string) (model, tea.Cmd) {
	if on != m.live {
		return m, nil
	}
	send()
	if problem != "" {
		m.note = note{text: problem, stays: true}
	}
	m.live.copying = notCopying
	return m.sendHeld()
}

// sendHeld sends what was typed during a copy, in order, holding the rest again once one of them starts another.
func (m model) sendHeld() (model, tea.Cmd) {
	held := m.live.held
	m.live.held = nil
	var work []tea.Cmd
	for i, msg := range held {
		if m.live.copying != notCopying {
			m.live.held = append(m.live.held, held[i:]...)
			break
		}
		var cmd tea.Cmd
		m, cmd = m.input(msg)
		work = append(work, cmd)
	}
	return m, tea.Batch(work...)
}

func (m model) pasted(msg pastedMsg) (model, tea.Cmd) {
	problem := ""
	switch {
	case msg.err != nil:
		problem = "Could not copy the files into " + msg.on.agent.Target + ", so the text went as it was: " + oneLine(msg.err.Error())
	case msg.result.Refused != nil:
		problem = "The text went as it was: " + oneLine(wording(*msg.result.Refused))
	}
	return m.copiedIn(msg.on, func() { msg.on.paste(msg.result.Text) }, problem)
}

func (m model) screenshotPasted(msg screenshotMsg) (model, tea.Cmd) {
	problem := ""
	switch {
	case msg.err != nil:
		problem = "Could not copy the screenshot into " + msg.on.agent.Target + ", so ctrl-v went as it was: " + oneLine(msg.err.Error())
	case msg.result.Refused != nil:
		problem = "ctrl-v went as it was: " + oneLine(wording(*msg.result.Refused))
	}
	send := func() { msg.on.paste(msg.result.Text) }
	if msg.result.Text == "" {
		send = func() { msg.on.key(msg.press) }
	}
	return m.copiedIn(msg.on, send, problem)
}

func (m model) copied(msg copiedMsg) model {
	switch {
	case msg.err != nil:
		m.note = note{text: "Not copied: " + oneLine(msg.err.Error()), stays: true}
	case msg.result.Refused != nil:
		m.note = note{text: oneLine(wording(*msg.result.Refused)), stays: true}
	case msg.lines == 1:
		m.note = note{text: "Copied 1 line."}
	default:
		m.note = note{text: fmt.Sprintf("Copied %d lines.", msg.lines)}
	}
	return m
}

// copyKind is what a copy into an agent carries, or none.
type copyKind int

const (
	notCopying copyKind = iota
	copyingPaste
	copyingScreenshot
)

func (k copyKind) what() string {
	if k == copyingScreenshot {
		return "The screenshot"
	}
	return "What you pasted"
}

// unsentNote says a session closed before a copy for it ended, so neither the paste nor what followed it reached the agent.
func unsentNote(of *liveSession) note {
	return note{text: of.copying.what() + ", and what you typed after it, did not reach " + of.agent.Target + ".", stays: true}
}

func lostTypingNote(of *liveSession) note {
	return note{text: "The last of what you typed did not reach " + of.agent.Target + ".", stays: true}
}

// unsaid is what a session did not deliver that no note has said yet. A lost paste was said as it was left, and covers the typing after it.
func (s *liveSession) unsaid() (note, bool) {
	switch {
	case s.lostPaste:
		return note{}, false
	case s.copying != notCopying:
		return unsentNote(s), true
	case s.lostTyping.Load():
		return lostTypingNote(s), true
	}
	return note{}, false
}

// selection is text being selected in a live session, from where the mouse went down to where it is now, in the session's cells.
type selection struct {
	from, to image.Point
	active   bool
}

func (s selection) ends() (first, last image.Point) {
	if s.to.Y < s.from.Y || s.to.Y == s.from.Y && s.to.X < s.from.X {
		return s.to, s.from
	}
	return s.from, s.to
}

// covers holds all of each line between the ends, as a terminal selects.
func (s selection) covers(at image.Point) bool {
	first, last := s.ends()
	switch {
	case !s.active || at.Y < first.Y || at.Y > last.Y:
		return false
	case first.Y == last.Y:
		return at.X >= first.X && at.X <= last.X
	case at.Y == first.Y:
		return at.X >= first.X
	case at.Y == last.Y:
		return at.X <= last.X
	}
	return true
}
