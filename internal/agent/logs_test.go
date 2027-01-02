package agent

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// readNow is the time every read in these tests runs at.
func readNow() time.Time { return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC) }

func (w *world) reading() Reading {
	return Reading{
		Kinds: w.kinds, Containers: w.docker, Readers: w.docker, Cleanup: w.docker, Inspector: w.docker,
		Requests: w.docker, Hub: agenttest.Hub(), Harnesses: []ng.Harness{ngtest.Harness{HarnessID: "fake"}}, Now: readNow,
	}
}

func (w *world) logs() Logs {
	return Logs{Reading: w.reading(), Screens: w.docker}
}

// scratchDir is where the scratch agent's harness runs, and so where its reads run from.
const scratchDir = "/home/agent/scratch"

func readingWorld(state ng.ContainerState, printed string) *world {
	w := newWorld()
	w.docker.Container = state
	w.docker.Labels = agenttest.Scratch().Labels()
	w.docker.Env = map[string]string{"ACME_TOKEN": "tok-s3cret", ng.GitTokenEnv: "ghp_s3cret", "PATH": "/usr/bin"}
	w.docker.Printed = map[string]string{scratchDir: printed}
	return w
}

// withoutIDs leaves out where each entry stands in its log, which only a page of it uses.
func withoutIDs(entries []ng.LogEntry) []ng.LogEntry {
	for i := range entries {
		entries[i].ID = ""
	}
	return entries
}

func TestLogs_RedactsTheAgentsHubToken(t *testing.T) {
	w := readingWorld(ng.ContainerRunning, "0\nagent: calling the hub with hub-s3cret\n")
	w.docker.Env[ng.HubTokenEnv] = "hub-s3cret"
	w.docker.Shown = "Bearer hub-s3cret\n"

	got, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []ng.LogEntry{{Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "calling the hub with [redacted]"}}}
	if !reflect.DeepEqual(withoutIDs(got.Entries), want) || !slices.Equal(got.Screen, []string{"Bearer [redacted]"}) {
		t.Errorf("Entries = %+v, Screen = %q, want the hub token redacted from both", got.Entries, got.Screen)
	}
}

func TestLogs_ReadsARunningAgentsConversationThenItsScreenWithEveryTokenRedacted(t *testing.T) {
	w := readingWorld(ng.ContainerRunning, "0\nperson: push with ghp_s3cret\nagent: done\ntool Bash: used tok-s3cret\n")
	w.docker.Shown = "ready, tok-s3cret\n"

	got, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []ng.LogEntry{
		{Words: &ng.Words{Speaker: ng.SpeakerPerson, Text: "push with [redacted]"}},
		{Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: "done"}},
		{Tool: &ng.ToolShown{Name: "Bash", Output: []string{"used [redacted]"}}},
	}
	if !reflect.DeepEqual(withoutIDs(got.Entries), want) {
		t.Errorf("Entries = %+v, want %+v", got.Entries, want)
	}
	if !slices.Equal(got.Screen, []string{"ready, [redacted]"}) || !w.docker.ScreenJoined {
		t.Errorf("Screen = %q, joined %t, want the token redacted from lines tmux joined", got.Screen, w.docker.ScreenJoined)
	}
	if len(got.Diagnostics) != 0 {
		t.Errorf("Diagnostics = %+v, want none", got.Diagnostics)
	}
	if want := []string{"read ng-scratch " + scratchDir}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %q, want %q: a running agent is read in itself, and nothing else is run", w.docker.Calls, want)
	}
}

func TestLogs_KeepsTheLastEntriesAndSaysWhatTheSizeLimitLeftOut(t *testing.T) {
	w := readingWorld(ng.ContainerRunning, "4096\nperson: one\nagent: two\nagent: three\n")

	got, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch", Last: 2})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Entries) != 2 || got.Entries[0].Words.Text != "two" || got.Entries[1].Words.Text != "three" {
		t.Errorf("Entries = %+v, want two and three", got.Entries)
	}
	if got.LeftOut != 4096 {
		t.Errorf("LeftOut = %d, want 4096", got.LeftOut)
	}
}

func TestLogs_ReadsAStoppedAgentFromWhatItSavedAndSaysItHasNoScreen(t *testing.T) {
	w := readingWorld(ng.ContainerStopped, "0\nagent: saved\n")

	got, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Entries) != 1 || got.Entries[0].Words.Text != "saved" {
		t.Errorf("Entries = %+v, want the saved words", got.Entries)
	}
	if len(got.Screen) != 0 || len(got.Diagnostics) != 1 || got.Diagnostics[0].Summary != "worker scratch is stopped, so its screen shows nothing" {
		t.Errorf("Screen = %q, Diagnostics = %+v, want no screen and a warning that says why", got.Screen, got.Diagnostics)
	}
	if !slices.Contains(w.docker.Calls, "copy-in .fake conversation") {
		t.Errorf("calls = %q, want the harness's folder copied in, kept to what it names", w.docker.Calls)
	}
}

func TestLogs_RefusesWhatItCannotRead(t *testing.T) {
	tests := []struct {
		name        string
		docker      func(*agenttest.Docker)
		wantSummary string
	}{
		{
			name:        "an image without the program the read needs",
			docker:      func(d *agenttest.Docker) { d.ReadErr = ng.ErrLacksProgram },
			wantSummary: "ng cannot read the conversation of worker scratch",
		},
		{
			name: "a stopped agent's conversation past the copy's limit",
			docker: func(d *agenttest.Docker) {
				d.Container, d.CutAt = ng.ContainerStopped, "conversation"
			},
			wantSummary: "The saved conversation of worker scratch is too large to read while it is stopped",
		},
		{
			name:        "a paused container",
			docker:      func(d *agenttest.Docker) { d.Container = "paused" },
			wantSummary: "worker scratch cannot be read while its container is paused",
		},
		{
			name: "a harness ng does not support",
			docker: func(d *agenttest.Docker) {
				d.Labels = ng.Agent{Target: "scratch", Kind: "worker", Harness: "gone"}.Labels()
			},
			wantSummary: "worker scratch runs on gone, a harness this ng does not support",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := readingWorld(ng.ContainerRunning, "0\n")
			tt.docker(w.docker)

			got, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !slices.ContainsFunc(got.Diagnostics, func(d ng.Diagnostic) bool { return d.Summary == tt.wantSummary }) {
				t.Errorf("Diagnostics = %+v, want %q", got.Diagnostics, tt.wantSummary)
			}
			if len(got.Entries) != 0 || slices.ContainsFunc(w.docker.Calls, func(c string) bool { return strings.HasPrefix(c, "run-reader") }) {
				t.Errorf("Entries = %+v, calls = %q, want nothing read", got.Entries, w.docker.Calls)
			}
		})
	}
}

func TestLogs_AFailedReadSaysWhyWithTheAgentsSecretsReplacedAndNoControlCharacters(t *testing.T) {
	w := readingWorld(ng.ContainerRunning, "")
	w.docker.ReadErr = errors.New("sqlite3: near \"ghp_s3cret\x1b]52;c;x\x07\": syntax error")

	_, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err == nil {
		t.Fatal("Run succeeded, want the read's error")
	}
	if msg := err.Error(); strings.Contains(msg, "ghp_s3cret") || strings.ContainsAny(msg, "\x1b\x07") || !strings.Contains(msg, "[redacted]") {
		t.Errorf("error = %q, want the token replaced and the control characters dropped", msg)
	}
}

func TestLogs_RefusesAReadThatDoesNotSayWhatItLeftOut(t *testing.T) {
	w := readingWorld(ng.ContainerRunning, "ghp_s3cret but no count\n")

	_, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err == nil || strings.Contains(err.Error(), "ghp_s3cret") {
		t.Errorf("Run = %v, want a refusal that shows no token", err)
	}
}

func TestLogs_AScreenItCannotReadIsAWarningAfterTheConversation(t *testing.T) {
	w := readingWorld(ng.ContainerRunning, "0\nagent: done\n")
	w.docker.ScreenErr = errors.New("can't find pane: harness, ghp_s3cret")

	got, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err != nil || len(got.Entries) != 1 {
		t.Fatalf("Run = %d entries, %v; want the conversation read and no error", len(got.Entries), err)
	}
	if len(got.Diagnostics) != 1 || got.Diagnostics[0].Severity != ng.SeverityWarning || strings.Contains(got.Diagnostics[0].Detail, "ghp_s3cret") {
		t.Errorf("Diagnostics = %+v, want one warning, its token redacted", got.Diagnostics)
	}
}
