// Package screen draws the live list of agents that ng opens on a terminal.
package screen

import (
	"context"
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
	defer stop()
	lastLines := func(of ng.Agent) tea.Cmd {
		return func() tea.Msg {
			result, err := s.LastLines.Run(reading, agent.LastLinesInput{Agent: of, Most: mostLastLines})
			if err != nil {
				// The question is on the screen already, and these only add to it.
				return nil
			}
			return lastLinesMsg{target: of.Target, lines: result.Lines}
		}
	}
	// ng cancels ctx on a signal itself.
	program := tea.NewProgram(newModel(lastLines), tea.WithContext(ctx), tea.WithInput(s.In), tea.WithOutput(s.Out), tea.WithoutSignalHandler())

	var watching sync.WaitGroup
	defer watching.Wait()
	defer stop()
	watching.Go(func() {
		_, _ = s.Watch.Run(reading, agent.WatchInput{Show: func(update agent.WatchUpdate) { //nolint:errcheck // it ends only when reading does
			program.Send(agentsMsg{WatchUpdate: update, at: s.Now()})
		}})
	})
	_, err := program.Run()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("show the agents: %w", ctx.Err())
	case err != nil:
		return fmt.Errorf("show the agents: %w", err)
	}
	return nil
}
