package docker

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestPane_ReadsWhereTheTerminalStands(t *testing.T) {
	tests := []struct {
		name    string
		printed string
		want    ng.Pane
		wantErr bool
	}{
		{name: "no one attached", printed: "2,6 0 1798761410 4038471504 75\n0 0\n7\n", want: ng.Pane{Mark: "2,6 0 1798761410 4038471504 75", Idle: 7 * time.Second}},
		{name: "someone attached and scrolled back", printed: "2,6 1 1798761410 4038471504 75\n2 0\n0\n", want: ng.Pane{Mark: "2,6 1 1798761410 4038471504 75", Scrolled: true, Attached: true}},
		{name: "a menu of tmux's over the history", printed: "2,6 2 1798761410 none\n0 0\n9\n", want: ng.Pane{Mark: "2,6 2 1798761410 none", Scrolled: true, Idle: 9 * time.Second}},
		{name: "a harness that never signalled", printed: "2,6 0 1798761410 none\n1 1\n0\n", want: ng.Pane{Mark: "2,6 0 1798761410 none", Attached: true, FullScreen: true}},
		{name: "an answer only the agent could give", printed: "2,6 0 1798761410 $(id)\n0 0\n0\n", wantErr: true},
		{name: "no word of the alternate screen", printed: "2,6 0 1798761410 none\n0\n0\n", wantErr: true},
		{name: "nothing", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.printed}, nil)}

			got, err := New(runner).Pane(t.Context(), "ng-api-42")

			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("Pane() = %+v, %v, want %+v, error %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestPress_TypesOnlyWhatItIsGivenAndSaysWhenTheTerminalChanged(t *testing.T) {
	tests := []struct {
		name     string
		keys     []ng.Keys
		printed  string
		wantKeys []string
		want     bool
	}{
		{name: "text is never read as keys or options", keys: []ng.Keys{{Text: "-Enter;"}}, wantKeys: []string{"send-keys", "-t", harnessPane, "-l", "--", "\x1b[200~-Enter;\x1b[201~"}, want: true},
		{name: "a key pressed some times", keys: []ng.Keys{{Key: ng.KeyBackspace, Times: 78}}, wantKeys: []string{"send-keys", "-t", harnessPane, "-N", "78", "BSpace"}, want: true},
		{
			name: "several keys are one command of tmux's",
			keys: []ng.Keys{{Key: ng.KeyStash, Times: 1}, {Text: "hi"}, {Key: ng.KeyEnter, Times: 1}},
			wantKeys: []string{
				"send-keys", "-t", harnessPane, "-N", "1", "C-]", ";",
				"send-keys", "-t", harnessPane, "-l", "--", "\x1b[200~hi\x1b[201~", ";",
				"send-keys", "-t", harnessPane, "-N", "1", "Enter",
			},
			want: true,
		},
		{name: "the terminal changed", keys: []ng.Keys{{Key: ng.KeyEnter, Times: 1}}, printed: "changed\n", wantKeys: []string{"send-keys", "-t", harnessPane, "-N", "1", "Enter"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.printed}, nil)}

			got, err := New(runner).Press(t.Context(), "ng-api-42", ng.Pane{Mark: "2,6 0 none"}, tt.keys...)

			if err != nil || got != tt.want {
				t.Errorf("Press() = %t, %v, want %t", got, err, tt.want)
			}
			if args := runner.Last().Args; !slices.Equal(args[len(args)-len(tt.wantKeys)-1:], append([]string{"2,6 0 none"}, tt.wantKeys...)) {
				t.Errorf("ran %q, want it to end with the mark and %q", args, tt.wantKeys)
			}
		})
	}
}

func TestWatchWork_TellsOfEachLineThroughOneRunThatEndsWithItsInput(t *testing.T) {
	runner := &commandtest.Runner{Lines: []string{"a warning"}, Printed: []string{`{"pending":[{"agent":"api-42","newest":7}],"unclosed":[{"id":7,"kind":"question","from":"lead","to":"api-42","sent_at":"2027-01-02T09:00:00Z","read":true}],"requests":["` + requestKey + `"]}`, `{"pending":[],"requests":[]}`}}
	var got []ng.HubWork

	err := New(runner).WatchWork(t.Context(), testHub(), func(work ng.HubWork) { got = append(got, work) })

	sent := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	first := ng.HubWork{Pending: []ng.PendingMessages{{Target: "api-42", Newest: 7}}, Unclosed: []ng.UnclosedMessage{{ID: 7, Kind: ng.MessageQuestion, From: "lead", To: "api-42", SentAt: sent, Read: true}}, Requests: []string{requestKey}}
	if err == nil || len(got) != 2 || !reflect.DeepEqual(got[0], first) || len(got[1].Pending)+len(got[1].Requests) != 0 {
		t.Errorf("WatchWork() = %v after %+v, want why it ended, after the message and the request and then none", err, got)
	}
	want := []string{"docker", "container", "exec", "--interactive", "ng-hub", "/ng", "hub", "watch", "--store", "/data/hub.db"}
	if call := runner.Last(); len(runner.Calls) != 1 || !slices.Equal(call.Command(), want) || !call.Options.HoldInput {
		t.Errorf("ran %q holding its input %t, want %q once with its input held", call.Command(), call.Options.HoldInput, want)
	}
}

func TestWatchWork_RefusesALineNoHubOfNgsPrints(t *testing.T) {
	for name, line := range map[string]string{"not JSON": "hello", "a name no agent may have": `{"pending":[{"agent":"../x","newest":7}]}`, "no message": `{"pending":[{"agent":"api-42","newest":0}]}`, "a key that is an option": `{"requests":["--rm"]}`, "a worker of no orchestrator's": `{"workers":[{"agent":"api-42","orchestrator":"../x"}]}`, "an approval of no request": `{"approvals":[{"key":"--rm"}]}`, "a message from no agent": `{"unclosed":[{"id":7,"kind":"message","from":"../x","to":"api-42","sent_at":"2027-01-02T09:00:00Z"}]}`} {
		t.Run(name, func(t *testing.T) {
			runner := &commandtest.Runner{Printed: []string{line}}

			err := New(runner).WatchWork(t.Context(), testHub(), func(work ng.HubWork) { t.Errorf("told of %+v", work) })

			if err == nil || strings.Contains(err.Error(), "stopped watching") {
				t.Errorf("WatchWork() = %v, want why the line was refused", err)
			}
		})
	}
}

func TestWatchWork_ReadsALongLineWhole(t *testing.T) {
	one := `{"id":7,"kind":"message","from":"lead","to":"api-42","sent_at":"2027-01-02T09:00:00Z","read":true}`
	unclosed := strings.Repeat(one+",", 2000) + one
	var got int

	// A real process, since the limit on a line is the real runner's.
	err := New(printing{line: `{"unclosed":[` + unclosed + `]}`}).WatchWork(t.Context(), testHub(), func(work ng.HubWork) { got = len(work.Unclosed) })

	if got != 2001 || err == nil || !strings.Contains(err.Error(), "stopped watching") {
		t.Errorf("WatchWork() = %v after %d messages, want all 2001 read before it ended", err, got)
	}
}

// printing is the real runner with cat in place of docker, which prints line.
type printing struct {
	command.Runner
	line string
}

func (p printing) RunWithOptions(ctx context.Context, opts command.Options, _ string, _ ...string) (command.Result, error) {
	opts.HoldInput, opts.Stdin = false, strings.NewReader(p.line+"\n")
	return p.Runner.RunWithOptions(ctx, opts, "cat") //nolint:wrapcheck // the adapter under test wraps it
}

func TestMarkWoken_TellsTheHubInItsContainer(t *testing.T) {
	busy := errors.New("docker is busy")
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{}, busy)}

	err := New(runner).MarkWoken(t.Context(), testHub(), "api-42", ng.WakeFor{Newest: 7, Chased: 5})

	want := []string{"docker", "container", "exec", "ng-hub", "/ng", "hub", "woken", "api-42", "--through", "7", "--chased", "5", "--store", "/data/hub.db"}
	if !errors.Is(err, busy) || !slices.Equal(runner.Last().Command(), want) {
		t.Errorf("MarkWoken() = %v running %q, want %v running %q", err, runner.Last().Command(), busy, want)
	}
}

func TestReportMessage_HandsTheTextToTheHubAsInput(t *testing.T) {
	runner := &commandtest.Runner{}

	err := New(runner).ReportMessage(t.Context(), testHub(), 7, "It was not acknowledged.")

	want := []string{"docker", "container", "exec", "--interactive", "ng-hub", "/ng", "hub", "report", "7", "--store", "/data/hub.db"}
	if call := runner.Last(); err != nil || !slices.Equal(call.Command(), want) || call.Options.Input != "It was not acknowledged." {
		t.Errorf("ReportMessage() = %v running %q with %q, want %q with the text", err, call.Command(), call.Options.Input, want)
	}
}
