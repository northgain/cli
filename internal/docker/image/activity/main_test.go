package main

import (
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

// asks is a harness's question, then the one every terminal answers.
const asks = signalStart + question + "\a\x1b[c"

func TestWatch_AnswersTheQuestionBeforeShowingWhatFollowsIt(t *testing.T) {
	var written []string
	terminal := fakeTerminal{Reader: strings.NewReader(asks), write: func(text string) { written = append(written, "harness: "+text) }}
	screen := writer(func(text string) {
		if text != "" {
			written = append(written, "screen: "+text)
		}
	})

	watch(terminal, screen, file(filepath.Join(t.TempDir(), "activity")))

	if want := []string{"harness: " + answer, "screen: " + asks}; !slices.Equal(written, want) {
		t.Errorf("wrote %q, want %q", written, want)
	}
}

func TestWatch_ShowsTheOutputOfAHarnessThatReadsNoAnswer(t *testing.T) {
	saved := file(filepath.Join(t.TempDir(), "activity"))
	synctest.Test(t, func(t *testing.T) {
		read := make(chan struct{})
		defer close(read)
		var shown strings.Builder
		terminal := fakeTerminal{Reader: strings.NewReader(asks), write: func(string) { <-read }}

		watch(terminal, &shown, saved)

		if shown.String() != asks {
			t.Errorf("showed %q, want %q", shown.String(), asks)
		}
	})
}

func TestWatch_SavesWhatTheHarnessSignals(t *testing.T) {
	saved := file(filepath.Join(t.TempDir(), "activity"))
	terminal := fakeTerminal{Reader: strings.NewReader(signalStart + "state=working\a" + signalStart + "state=done\a")}

	watch(terminal, io.Discard, saved)

	if got, want := saved.last(), (activity{State: stateDone}); got != want {
		t.Errorf("saved %+v, want %+v", got, want)
	}
}

type writer func(text string)

func (w writer) Write(p []byte) (int, error) {
	w(string(p))
	return len(p), nil
}

type fakeTerminal struct {
	io.Reader
	write writer
}

func (f fakeTerminal) Write(p []byte) (int, error) { return f.write.Write(p) }
