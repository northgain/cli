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
)

func TestReading_AStoppedAgentIsReadInAReaderItRemovesAndIsNeverStarted(t *testing.T) {
	w := readingWorld(ng.ContainerStopped, "0\nagent: saved\n")

	if _, err := w.logs().Run(t.Context(), LogsInput{Target: "scratch"}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	want := []string{
		"image-of ng-scratch", "create-reader ng-scratch_read- from " + agenttest.FakeImage,
		"copy-in .fake conversation", "run-reader ng-scratch_read-", "remove-reader ng-scratch_read-",
	}
	if calls := withoutSuffix(w.docker.Calls); !slices.Equal(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
	if len(w.docker.ReadersThere) != 0 || w.docker.Container != ng.ContainerStopped {
		t.Errorf("readers left = %+v, container %q, want none left and the agent still stopped", w.docker.ReadersThere, w.docker.Container)
	}
}

func TestReading_SecondRunOnAStoppedAgentLeavesNothingBehind(t *testing.T) {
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

func TestReading_RemovesTheReaderWhenTheCopyFails(t *testing.T) {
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

func TestReading_RemovesTheReaderOfACancelledRead(t *testing.T) {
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

func TestReading_SaysAReaderItCouldNotRemoveMayHoldACopy(t *testing.T) {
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

func TestReading_RemovesOnlyReadersAnEarlierNgLeftBehind(t *testing.T) {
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
