package agent

import (
	"context"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// Screens reads what the harness in a container shows, at most its last lines, each line tmux wrapped joined again when asked.
type Screens interface {
	Screen(ctx context.Context, container string, lines int, joined bool) (string, error)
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
	lines, err := lastLines(ctx, l.Screens, screenRead{container: in.Agent.Container(), most: in.Most})
	return LastLinesResult{Lines: lines}, err
}

// screenRead is which screen to read and how: its last lines, joined where tmux wrapped them, and with secrets replaced.
type screenRead struct {
	container string
	most      int
	joined    bool
	secrets   []ng.Secret
}

func lastLines(ctx context.Context, from Screens, read screenRead) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	shown, err := from.Screen(ctx, read.container, wholeScreen, read.joined)
	if err != nil {
		return nil, err //nolint:wrapcheck // the adapter names the container
	}
	var lines []string
	for line := range strings.Lines(ng.Redact(shown, read.secrets)) {
		if line = strings.TrimRight(strings.ReplaceAll(line, "\t", " "), " \n"); line != "" {
			lines = append(lines, line)
		}
	}
	return lines[max(0, len(lines)-read.most):], nil
}
