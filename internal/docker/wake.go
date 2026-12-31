package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// markScript sets mark to where the cursor is, whether the pane shows its history, and a sum of what the harness last signalled.
	// Each key typed moves the cursor, so a pane whose mark is the same was not typed to.
	markScript = `set -e
file=$1 pane=$2
at=$(/usr/bin/tmux display-message -p -t "$pane" '#{cursor_x},#{cursor_y} #{pane_in_mode}')
sum=none
if [ -f "$file" ]; then sum=$(/usr/bin/head -c "$3" "$file" | /usr/bin/cksum); fi
mark="$at $sum"
`
	paneScript = markScript + `echo "$mark"
exec /usr/bin/tmux display-message -p -t "$pane" '#{session_attached}'`
	// pressScript compares and sends in the one exec, so only the moment between the two is left for a key of the user's.
	pressScript = markScript + `if [ "$mark" != "$4" ]; then echo ` + paneChanged + `; exit 0; fi
shift 4
exec /usr/bin/tmux send-keys -t "$pane" "$@"`
	paneChanged = "changed"
)

// paneMark is what markScript makes. The agent can write its file and replace its tmux session, so nothing else is taken for one.
var paneMark = regexp.MustCompile(`^[0-9]+,[0-9]+ ([01]) (none|[0-9]+ [0-9]+)$`)

func inPane(container, script string, args ...string) []string {
	return append(asAgent(container, shPath, "-c", script, "sh", ng.ActivityFile, harnessPane, strconv.Itoa(mostActivity)), args...)
}

// Pane says where the harness's terminal in container stands.
func (c CLI) Pane(ctx context.Context, container string) (ng.Pane, error) {
	result, err := c.runner.Run(ctx, "docker", inPane(container, paneScript)...)
	if err != nil {
		return ng.Pane{}, fmt.Errorf("look at the terminal of %s: %w", container, result.Explain(err))
	}
	mark, attached, _ := strings.Cut(strings.TrimSpace(result.Stdout), "\n")
	read := paneMark.FindStringSubmatch(mark)
	clients, err := strconv.Atoi(attached)
	if read == nil || err != nil {
		return ng.Pane{}, fmt.Errorf("look at the terminal of %s: it answered in a way ng does not know", container)
	}
	return ng.Pane{Mark: mark, Scrolled: read[1] == "1", Attached: clients > 0}, nil
}

// Press types keys to the harness in container, and reports false, having typed nothing, when the terminal changed since seen was read.
func (c CLI) Press(ctx context.Context, container string, seen ng.Pane, keys ng.Keys) (bool, error) {
	send := []string{"-l", "--", keys.Text}
	if keys.Text == "" {
		send = []string{"-N", strconv.Itoa(keys.Times), string(keys.Key)}
	}
	result, err := c.runner.Run(ctx, "docker", inPane(container, pressScript, append([]string{seen.Mark}, send...)...)...)
	if err != nil {
		return false, fmt.Errorf("type to %s: %w", container, result.Explain(err))
	}
	return strings.TrimSpace(result.Stdout) != paneChanged, nil
}

// LeaveHistory shows the harness in container as it is now again, after someone who scrolled back left.
func (c CLI) LeaveHistory(ctx context.Context, container string) error {
	if result, err := c.runner.Run(ctx, "docker", asAgent(container, tmuxPath, "copy-mode", "-q", "-t", harnessPane)...); err != nil {
		return fmt.Errorf("leave the history of %s: %w", container, result.Explain(err))
	}
	return nil
}

// WatchMessages calls pending with every agent that has messages it was not woken for, at once and on each change, through one process in hub's container.
// It goes on until ctx ends or the hub stops, and always returns why it ended.
func (c CLI) WatchMessages(ctx context.Context, hub ng.Hub, pending func([]ng.PendingMessages)) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	opts := command.Options{HoldInput: true, Output: func(line command.Line) {
		if line.Stream != command.Stdout {
			return
		}
		found, err := parsePending(line.Text)
		if err != nil {
			stop(err)
			return
		}
		pending(found)
	}}
	args := inHubWith([]string{"--interactive"}, hub, "watch")
	err := c.watch(ctx, opts, args)
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	return fmt.Errorf("watch the messages of %s: %w", hub.Container, err)
}

func parsePending(line string) ([]ng.PendingMessages, error) {
	var found []ng.PendingMessages
	if err := json.Unmarshal([]byte(line), &found); err != nil {
		return nil, fmt.Errorf("read what it printed: %w", err)
	}
	for _, one := range found {
		if !ng.IsAgentTarget(one.Target) || one.Newest <= 0 {
			return nil, errors.New("it named an agent or a message ng cannot read")
		}
	}
	return found, nil
}

// MarkWoken has hub's store know that the agent named target was woken for its messages up to the one of ID newest.
func (c CLI) MarkWoken(ctx context.Context, hub ng.Hub, target string, newest int64) error {
	args := inHub(hub, "woken", target, "--through", strconv.FormatInt(newest, 10))
	if result, err := c.runner.Run(ctx, "docker", args...); err != nil {
		return fmt.Errorf("tell %s that %s was woken: %w", hub.Container, target, result.Explain(err))
	}
	return nil
}
