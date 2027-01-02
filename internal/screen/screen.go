// Package screen draws the live list of agents that ng opens on a terminal.
package screen

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"slices"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup"
)

// framesPerSecond is Bubble Tea's most: at its default a key typed to a busy agent is late to show.
const framesPerSecond = 120

// Screen is the live list of agents, on the terminal In and Out are.
type Screen struct {
	Watch     agent.Watch
	LastLines agent.LastLines
	// Attach attaches to an agent on a terminal the screen opened for it.
	Attach func(terminal *os.File) agent.Attach
	// Paste and Screenshot copy what the user pastes into an agent's container, and Copy what they select onto the Mac's clipboard.
	Paste      agent.Paste
	Screenshot agent.Screenshot
	Copy       agent.Copy
	// Choices, Start, Stop, Remove, Hand and Decide are what the new-agent form offers, and the use cases its keys run.
	// PickKind is the kind the form shows a ticket gets.
	Choices     agent.Choices
	PickKind    agent.PickKind
	Start       agent.Start
	Stop        agent.Stop
	Remove      agent.Remove
	Hand        agent.Hand
	Decide      agent.Decide
	CheckUpdate setup.CheckUpdate
	// ReadLayout and SaveLayout keep the sizes the user drags the panels to, for the next ng to open with.
	ReadLayout setup.ReadLayout
	SaveLayout setup.SaveLayout
	Version    string
	In         io.Reader
	Out        io.Writer
	Now        func() time.Time
}

// Run shows the screen until the user quits it or ctx ends, and gives the terminal back as it was.
// left is what the starts, stops and removals it cancelled as it ended left undone, and what it never sent the session showing,
// for the command to say once the screen is gone.
func (s Screen) Run(ctx context.Context) (left []ng.Diagnostic, err error) {
	reading, stop := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer background.Wait()
	defer stop()
	inBackground := func(do func(context.Context) tea.Msg) tea.Cmd {
		// Bubble Tea leaves the commands it runs behind when it ends, so the work is not one of them.
		answer := make(chan tea.Msg, 1)
		background.Go(func() { answer <- do(reading) })
		return func() tea.Msg { return <-answer }
	}
	readSession := func(read int, of ng.Agent) tea.Cmd {
		return inBackground(func(ctx context.Context) tea.Msg {
			// None when it fails: the question is on the screen already, and these only add to it.
			result, _ := s.LastLines.Run(ctx, agent.LastLinesInput{Agent: of, Most: mostLastLines}) //nolint:errcheck // see above
			return lastLinesMsg{read: read, lines: result.Lines}
		})
	}
	moves := transfers{paste: s.Paste, screenshot: s.Screenshot, copy: s.Copy, inBackground: inBackground}
	var program *tea.Program
	control := controls{choices: s.Choices, pickKind: s.PickKind, start: s.Start, stop: s.Stop, remove: s.Remove, hand: s.Hand, decide: s.Decide, inBackground: inBackground, send: func(msg tea.Msg) { program.Send(msg) }, left: &leftBehind{}}
	live := sessions{attach: s.Attach, background: &background, send: func(msg tea.Msg) { program.Send(msg) }}
	open := func(of ng.Agent, size image.Point) (*liveSession, error) {
		return live.open(reading, of, size)
	}
	// Sizes that cannot be read fall back to ng's own, and a drag saves new ones over them.
	picked, _ := s.ReadLayout.Run(ctx, setup.ReadLayoutInput{}) //nolint:errcheck // see above
	save := func(layout ng.ScreenLayout) tea.Cmd {
		return inBackground(func(ctx context.Context) tea.Msg {
			_, err := s.SaveLayout.Run(ctx, setup.SaveLayoutInput{Layout: layout})
			return savedLayoutMsg{err: err}
		})
	}
	// ng cancels ctx on a signal itself.
	program = tea.NewProgram(newModel(wiring{readSession: readSession, openSession: open, transfers: moves, controls: control, opened: picked.Layout, saveSizes: save}), tea.WithContext(ctx), tea.WithInput(s.In), tea.WithOutput(s.Out), tea.WithoutSignalHandler(), tea.WithFPS(framesPerSecond))
	background.Go(func() {
		_, _ = s.Watch.Run(reading, agent.WatchInput{Show: func(update agent.WatchUpdate) { //nolint:errcheck // it ends only when reading does
			program.Send(agentsMsg{WatchUpdate: update, at: s.Now()})
		}})
	})
	background.Go(func() {
		result, err := s.CheckUpdate.Run(reading, setup.CheckUpdateInput{Version: s.Version})
		program.Send(checkedMsg{CheckUpdateResult: result, err: err})
	})
	final, err := program.Run()
	// A start cancelled with the screen cleans up as it ends.
	stop()
	background.Wait()
	left = control.left.all()
	if m, ok := final.(model); ok {
		left = append(left, cutShort(m)...)
		left = append(left, s.saveUnsaved(ctx, m)...)
	}
	switch {
	case ctx.Err() != nil:
		return left, fmt.Errorf("show the agents: %w", ctx.Err())
	case errors.Is(err, tea.ErrInterrupted):
		return left, fmt.Errorf("show the agents: %w", context.Canceled)
	case err != nil:
		return left, fmt.Errorf("show the agents: %w", err)
	}
	return left, nil
}

// saveUnsaved saves the sizes a drag picked whose save the screen ended before, even after Ctrl-C, since a save is one small write.
func (s Screen) saveUnsaved(ctx context.Context, m model) []ng.Diagnostic {
	picked, unsaved := m.unsaved()
	if !unsaved {
		return nil
	}
	if _, err := s.SaveLayout.Run(context.WithoutCancel(ctx), setup.SaveLayoutInput{Layout: picked}); err != nil {
		return []ng.Diagnostic{{Severity: ng.SeverityWarning, Summary: notSaved(err)}}
	}
	return nil
}

// cutShort is what ending the screen kept from a session: a copy still running into the one showing,
// or typing that it, or one left just before, never read.
func cutShort(m model) []ng.Diagnostic {
	var lost []ng.Diagnostic
	for _, s := range append(slices.Clone(m.leaving), m.live) {
		if s == nil {
			continue
		}
		if unsaid, has := s.unsaid(); has {
			lost = append(lost, ng.Diagnostic{Severity: ng.SeverityError, Summary: unsaid.text})
		}
	}
	return lost
}
