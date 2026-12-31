package agent

import (
	"context"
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

func (w *world) logs() Logs {
	return Logs{
		Kinds: w.kinds, Containers: w.docker, Readers: w.docker, ReaderList: w.docker, Secrets: w.docker, Screens: w.docker,
		Harnesses: []ng.Harness{ngtest.Harness{HarnessID: "fake"}}, Now: readNow,
	}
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
	if !reflect.DeepEqual(got.Entries, want) {
		t.Errorf("Entries = %+v, want %+v", got.Entries, want)
	}
	if !slices.Equal(got.Screen, []string{"ready, [redacted]"}) {
		t.Errorf("Screen = %q, want the token redacted", got.Screen)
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

func TestLogs_ReadsAStoppedAgentInAReaderItRemovesAndNeverStartsTheAgent(t *testing.T) {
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
	calls := withoutSuffix(w.docker.Calls)
	want := []string{"create-reader ng-scratch_read- of ng-scratch", "copy-in .fake conversation", "run-reader ng-scratch_read-", "remove-reader ng-scratch_read-"}
	if !slices.Equal(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
	if len(w.docker.ReadersThere) != 0 || w.docker.Container != ng.ContainerStopped {
		t.Errorf("readers left = %+v, container %q, want none left and the agent still stopped", w.docker.ReadersThere, w.docker.Container)
	}
}

func TestLogs_SecondRunOnAStoppedAgentLeavesNothingBehind(t *testing.T) {
	w := readingWorld(ng.ContainerStopped, "0\nagent: saved\n")
	logs := w.logs()

	first, err := logs.Run(t.Context(), LogsInput{Target: "scratch"})
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	second, err := logs.Run(t.Context(), LogsInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if !reflect.DeepEqual(first.Entries, second.Entries) || len(w.docker.ReadersThere) != 0 {
		t.Errorf("second run read %+v and left %+v, want the same and no reader", second.Entries, w.docker.ReadersThere)
	}
}

func TestLogs_RemovesTheReaderWhenTheCopyFails(t *testing.T) {
	w := readingWorld(ng.ContainerStopped, "")
	w.docker.CopyErr = errors.New("copy failed")

	_, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err == nil {
		t.Fatal("Run succeeded, want the copy's error")
	}
	if len(w.docker.ReadersThere) != 0 {
		t.Errorf("readers left = %+v, want none", w.docker.ReadersThere)
	}
}

func TestLogs_RemovesTheReaderOfACancelledRead(t *testing.T) {
	w := readingWorld(ng.ContainerStopped, "0\n")
	ctx, cancel := context.WithCancel(t.Context())
	w.docker.OnCall = func(call string) {
		if strings.HasPrefix(call, "copy-in") {
			cancel()
		}
	}
	w.docker.ReaderReadErr = context.Canceled

	_, err := w.logs().Run(ctx, LogsInput{Target: "scratch"})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run = %v, want it cancelled", err)
	}
	if len(w.docker.ReadersThere) != 0 {
		t.Errorf("readers left = %+v, want none", w.docker.ReadersThere)
	}
}

func TestLogs_SaysAReaderItCouldNotRemoveMayHoldACopy(t *testing.T) {
	w := readingWorld(ng.ContainerStopped, "0\n")
	w.docker.RemoveReaderErr = errors.New("docker is gone")

	got, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !slices.ContainsFunc(got.Diagnostics, func(d ng.Diagnostic) bool {
		return strings.Contains(d.Summary, "may still be there, holding a copy of what ng read of worker scratch")
	}) {
		t.Errorf("Diagnostics = %+v, want one naming the reader left behind", got.Diagnostics)
	}
}

func TestLogs_RemovesOnlyReadersAnEarlierNgLeftBehind(t *testing.T) {
	w := readingWorld(ng.ContainerStopped, "0\n")
	w.docker.ReadersThere = []ng.Reader{
		{Name: "ng-scratch_read-old", Created: readNow().Add(-ng.MostReaderAge - time.Second)},
		{Name: "ng-scratch_read-busy", Created: readNow().Add(-time.Second)},
	}

	if _, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(w.docker.ReadersThere) != 1 || w.docker.ReadersThere[0].Name != "ng-scratch_read-busy" {
		t.Errorf("readers left = %+v, want only the one another read may still use", w.docker.ReadersThere)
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
		})
	}
}

func TestLogs_RefusesAFirstLineThatIsNotACount(t *testing.T) {
	w := readingWorld(ng.ContainerRunning, "agent: no count\n")

	if _, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"}); err == nil {
		t.Error("Run took a read that did not say what it left out")
	}
}

// withoutSuffix drops the random part of each reader's name in calls.
func withoutSuffix(calls []string) []string {
	cleaned := make([]string, 0, len(calls))
	for _, call := range calls {
		words := strings.Fields(call)
		for i, word := range words {
			if before, _, found := strings.Cut(word, "_read-"); found {
				words[i] = before + "_read-"
			}
		}
		cleaned = append(cleaned, strings.Join(words, " "))
	}
	return cleaned
}
