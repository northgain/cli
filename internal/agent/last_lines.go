package agent

import (
	"context"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// Screens reads what the harness in a container shows, at most its last lines.
type Screens interface {
	Screen(ctx context.Context, container string, lines int) (string, error)
}

// wholeScreen is more lines than a harness's screen has, so its blank ones can be left out before the last are taken.
const wholeScreen = 500

// LastLines reads the end of an agent's session without attaching to it.
type LastLines struct {
	Screens Screens
}

// LastLinesInput is the agent to read, and the most lines to return.
type LastLinesInput struct {
	Agent ng.Agent
	Most  int
}

// LastLinesResult is the last lines that are not blank, safe to print.
type LastLinesResult struct {
	Lines []string
}

// Run reads the agent's screen once.
func (l LastLines) Run(ctx context.Context, in LastLinesInput) (LastLinesResult, error) {
	reading, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	shown, err := l.Screens.Screen(reading, in.Agent.Container(), wholeScreen)
	if err != nil {
		return LastLinesResult{}, err //nolint:wrapcheck // the adapter names the container
	}
	var lines []string
	for line := range strings.Lines(ng.Printable(shown)) {
		if line = strings.TrimRight(strings.ReplaceAll(line, "\t", " "), " \n"); line != "" {
			lines = append(lines, line)
		}
	}
	return LastLinesResult{Lines: lines[max(0, len(lines)-in.Most):]}, nil
}
