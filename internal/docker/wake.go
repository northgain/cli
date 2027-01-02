package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// markScript sets mark to where the cursor is, whether the pane shows its history, when someone last pressed a key, and a sum of what the harness last signalled.
	// tmux keeps that time for the user's keys alone, never for those ng sends, and as it takes them, before the harness draws them.
	markScript = `set -e
file=$1 pane=$2
at=$(/usr/bin/tmux display-message -p -t "$pane" '#{cursor_x},#{cursor_y} #{pane_in_mode} #{session_activity}')
sum=none
if [ -f "$file" ]; then sum=$(/usr/bin/head -c "$3" "$file" | /usr/bin/cksum); fi
mark="$at $sum"
`
	paneScript = markScript + `echo "$mark"
/usr/bin/tmux display-message -p -t "$pane" '#{session_attached} #{alternate_on}'
echo $(($(/usr/bin/date +%s) - ${at##* }))`
	// pressScript compares and sends in the one exec, so only the moment between the two is left for a key of the user's.
	pressScript = markScript + `if [ "$mark" != "$4" ]; then echo ` + paneChanged + `; exit 0; fi
shift 4
exec /usr/bin/tmux "$@"`
	paneChanged = "changed"
)

// leaveHistory is the tmux command that shows the harness as it is now again.
var leaveHistory = []string{"copy-mode", "-q", "-t", harnessPane} //nolint:gochecknoglobals // never changed

// paneMark is what markScript makes. The agent can write its file and replace its tmux session, so nothing else is taken for one.
var paneMark = regexp.MustCompile(`^[0-9]+,[0-9]+ ([0-9]+) [0-9]+ (none|[0-9]+ [0-9]+)$`)

func inPane(container, script string, args ...string) []string {
	return append(asAgent(container, shPath, "-c", script, "sh", ng.ActivityFile, harnessPane, strconv.Itoa(mostActivity)), args...)
}

// Pane says where the harness's terminal in container stands.
func (c CLI) Pane(ctx context.Context, container string) (ng.Pane, error) {
	unknown := "look at the terminal of " + container + ": it answered in a way ng does not know"
	result, err := c.runner.Run(ctx, "docker", inPane(container, paneScript)...)
	if err != nil {
		return ng.Pane{}, fmt.Errorf("look at the terminal of %s: %w", container, result.Explain(err))
	}
	lines := strings.Split(strings.TrimSpace(result.Stdout), "\n")
	read := paneMark.FindStringSubmatch(lines[0])
	if read == nil || len(lines) != 3 {
		return ng.Pane{}, errors.New(unknown)
	}
	attached, fullScreen, _ := strings.Cut(lines[1], " ")
	clients, clientsErr := strconv.Atoi(attached)
	idle, idleErr := strconv.Atoi(lines[2])
	if clientsErr != nil || idleErr != nil || (fullScreen != "0" && fullScreen != "1") {
		return ng.Pane{}, errors.New(unknown)
	}
	return ng.Pane{Mark: lines[0], Scrolled: read[1] != "0", Attached: clients > 0, FullScreen: fullScreen == "1", Idle: time.Duration(idle) * time.Second}, nil
}

// Press types keys to the harness in container in order, and reports false, having typed nothing, when the terminal changed since seen was read.
// tmux takes them all as one command, so a key of the user's lands before all of them or after. Text is sent as a paste, so an editor's own keys never take it for commands.
func (c CLI) Press(ctx context.Context, container string, seen ng.Pane, keys ...ng.Keys) (bool, error) {
	args := []string{seen.Mark}
	for i, k := range keys {
		if i > 0 {
			args = append(args, ";")
		}
		args = append(args, "send-keys", "-t", harnessPane)
		if k.Text == "" {
			args = append(args, "-N", strconv.Itoa(k.Times), string(k.Key))
			continue
		}
		args = append(args, "-l", "--", ng.AsPaste(k.Text))
	}
	result, err := c.runner.Run(ctx, "docker", inPane(container, pressScript, args...)...)
	if err != nil {
		return false, fmt.Errorf("type to %s: %w", container, result.Explain(err))
	}
	return strings.TrimSpace(result.Stdout) != paneChanged, nil
}

// LeaveHistory shows the harness in container as it is now again, after someone who scrolled back left.
func (c CLI) LeaveHistory(ctx context.Context, container string) error {
	if result, err := c.runner.Run(ctx, "docker", asAgent(container, append([]string{tmuxPath}, leaveHistory...)...)...); err != nil {
		return fmt.Errorf("leave the history of %s: %w", container, result.Explain(err))
	}
	return nil
}

// WatchWork calls show with every agent that has messages it has not read, the messages neither closed nor reported, and every open request, at once and on each change, through one process in hub's container.
// It goes on until ctx ends or the hub stops, and always returns why it ended.
func (c CLI) WatchWork(ctx context.Context, hub ng.Hub, show func(ng.HubWork)) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	opts := command.Options{HoldInput: true, Stdout: &wholeLines{most: mostWork, each: func(line []byte) error {
		work, err := parseWork(line)
		if err == nil {
			show(work)
		}
		return err
	}, failed: stop}}
	args := inHub([]string{"--interactive"}, hub, "watch")
	err := c.watch(ctx, opts, args)
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	return fmt.Errorf("watch the messages and requests of %s: %w", hub.Container, err)
}

// mostWork is far above one line of a hub's work, which grows with its agents and their open messages, and keeps a hub that prints no line end from filling the Mac's memory.
const mostWork = 16 << 20

// wholeLines hands each line written to it to each, whole, where command.Options.Output cuts a long one. What each fails with, or a line longer than most, goes to failed and ends the writing.
type wholeLines struct {
	most   int
	each   func(line []byte) error
	failed func(error)
	held   []byte
}

func (w *wholeLines) Write(written []byte) (int, error) {
	w.held = append(w.held, written...)
	for {
		line, rest, ended := bytes.Cut(w.held, []byte("\n"))
		var err error
		switch {
		case ended:
			err = w.each(line)
		case len(w.held) > w.most:
			err = errors.New("it printed a line longer than ng reads")
		default:
			return len(written), nil
		}
		if err != nil {
			w.failed(err)
			return 0, err
		}
		w.held = rest
	}
}

func parseWork(line []byte) (ng.HubWork, error) {
	var work ng.HubWork
	if err := json.Unmarshal(line, &work); err != nil {
		return ng.HubWork{}, fmt.Errorf("read what it printed: %w", err)
	}
	for _, one := range work.Pending {
		if !ng.IsAgentTarget(one.Target) || one.Newest <= 0 {
			return ng.HubWork{}, errors.New("it named an agent or a message ng cannot read")
		}
	}
	for _, one := range work.Unclosed {
		if err := one.Check(); err != nil {
			return ng.HubWork{}, err //nolint:wrapcheck // the watch says what it was doing
		}
	}
	for _, key := range work.Requests {
		if !ng.IsRequestKey(key) {
			return ng.HubWork{}, errors.New("it named a request ng cannot read")
		}
	}
	return work, nil
}

// MarkWoken has hub's store know that the agent named target was woken for messages.
func (c CLI) MarkWoken(ctx context.Context, hub ng.Hub, target string, messages ng.WakeFor) error {
	args := []string{"woken", target}
	if messages.Newest > 0 {
		args = append(args, "--through", strconv.FormatInt(messages.Newest, 10))
	}
	if messages.Chased > 0 {
		args = append(args, "--chased", strconv.FormatInt(messages.Chased, 10))
	}
	if err := c.askHub(ctx, hub, command.Options{}, nil, args...); err != nil {
		return fmt.Errorf("tell %s that %s was woken: %w", hub.Container, target, err)
	}
	return nil
}

// ReportMessage has hub's store tell the sender of the message of that ID, and the orchestrator, text. A message closed or reported already is left as it is.
func (c CLI) ReportMessage(ctx context.Context, hub ng.Hub, id int64, text string) error {
	if err := c.askHub(ctx, hub, command.Options{Input: text}, nil, "report", strconv.FormatInt(id, 10)); err != nil {
		return fmt.Errorf("have %s report message %d: %w", hub.Container, id, err)
	}
	return nil
}
