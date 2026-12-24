// Package screen draws the live list of agents that ng opens on a terminal.
package screen

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

// Screen is the live list of agents, on the terminal In and Out are.
type Screen struct {
	Watch     agent.Watch
	LastLines agent.LastLines
	In        io.Reader
	Out       io.Writer
	Now       func() time.Time
}

// Run shows the screen until the user quits it or ctx ends, and gives the terminal back as it was.
func (s Screen) Run(ctx context.Context) error {
	reading, stop := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer background.Wait()
	defer stop()
	lastLines := func(of ng.ListedAgent) tea.Cmd {
		// Bubble Tea leaves the commands it runs behind when it ends, so the read is not one of them.
		read := make(chan tea.Msg, 1)
		background.Go(func() {
			result, err := s.LastLines.Run(reading, agent.LastLinesInput{Agent: of.Agent, Most: mostLastLines})
			if err != nil {
				// The question is on the screen already, and these only add to it.
				read <- nil
				return
			}
			read <- lastLinesMsg{target: of.Target, doing: of.Activity, lines: result.Lines}
		})
		return func() tea.Msg { return <-read }
	}
	// ng cancels ctx on a signal itself.
	program := tea.NewProgram(newModel(lastLines), tea.WithContext(ctx), tea.WithInput(s.In), tea.WithOutput(s.Out), tea.WithoutSignalHandler())
	background.Go(func() {
		_, _ = s.Watch.Run(reading, agent.WatchInput{Show: func(update agent.WatchUpdate) { //nolint:errcheck // it ends only when reading does
			program.Send(agentsMsg{WatchUpdate: update, at: s.Now()})
		}})
	})
	_, err := program.Run()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("show the agents: %w", ctx.Err())
	case errors.Is(err, tea.ErrInterrupted):
		return fmt.Errorf("show the agents: %w", context.Canceled)
	case err != nil:
		return fmt.Errorf("show the agents: %w", err)
	}
	return nil
}
