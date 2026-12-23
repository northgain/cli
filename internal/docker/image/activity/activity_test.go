package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestActivity_After(t *testing.T) {
	working, waiting, done := activity{State: "working"}, activity{State: "waiting"}, activity{State: "done"}
	asks := activity{State: "blocked", BlockedOn: "question", Message: "Tea?"}
	failed := activity{State: "blocked", BlockedOn: "error", Message: "Usage limit reached."}
	tests := []struct {
		name string
		from activity
		sent report
		want activity
	}{
		{name: "idle before any work is waiting", sent: report{state: "idle"}, want: waiting},
		{name: "idle again is still waiting", from: waiting, sent: report{state: "idle"}, want: waiting},
		{name: "idle after work is done", from: working, sent: report{state: "idle"}, want: done},
		{name: "idle after a question is done", from: asks, sent: report{state: "idle"}, want: done},
		{name: "idle after done is still done", from: done, sent: report{state: "idle"}, want: done},
		{name: "idle after an error is waiting, since someone saw to it", from: failed, sent: report{state: "idle"}, want: waiting},
		{name: "done", from: working, sent: report{state: "done"}, want: done},
		{name: "work after done", from: done, sent: report{state: "working"}, want: working},
		{name: "work after an error", from: failed, sent: report{state: "working"}, want: working},
		{name: "a question", from: working, sent: report{state: "blocked", message: "Tea?"}, want: asks},
		{name: "an error", from: working, sent: report{state: "error", message: "Usage limit reached."}, want: failed},
		{name: "clear says nothing more", from: working, sent: report{state: "clear"}, want: activity{}},
		{name: "clear leaves finished work done", from: done, sent: report{state: "clear"}, want: done},
		{name: "a state this program does not know changes nothing", from: working, sent: report{state: "napping"}, want: working},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.from.after(tt.sent); got != tt.want {
				t.Errorf("%+v after %+v = %+v, want %+v", tt.from, tt.sent, got, tt.want)
			}
		})
	}
}

func TestFile_ForgetKeepsOnlyWorkThatWasDone(t *testing.T) {
	done := activity{State: "done"}
	tests := []struct {
		name string
		held string
		want activity
	}{
		{name: "done stays done", held: `{"state":"done"}`, want: done},
		{name: "work that was cut off is forgotten", held: `{"state":"working"}`},
		{name: "a question no one can answer now is forgotten", held: `{"state":"blocked","blocked_on":"question"}`},
		{name: "a file that says nothing is forgotten", held: `{`},
		{name: "no file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "activity")
			if tt.held != "" {
				if err := os.WriteFile(path, []byte(tt.held), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			err := file(path).forget()

			if got := file(path).last(); err != nil || got != tt.want {
				t.Errorf("after forget() = %v the file says %+v, want %+v", err, got, tt.want)
			}
			if _, err := os.Stat(path); os.IsNotExist(err) != (tt.want == activity{}) {
				t.Errorf("the file is there: %t, want it kept only for %+v", err == nil, done)
			}
		})
	}
}

func TestFile_ForgetDropsAPipeTheAgentLeftAndDoesNotWaitOnIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "activity")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}

	err := file(path).forget()

	if _, left := os.Lstat(path); err != nil || !os.IsNotExist(left) {
		t.Errorf("forget() = %v, and the pipe is there: %t", err, left == nil)
	}
}

func TestFile_SaveThatFailsRemovesWhatWasThere(t *testing.T) {
	// An empty directory cannot be replaced by a file, but can be removed, as an old status can on a full disk.
	path := filepath.Join(t.TempDir(), "activity")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	err := file(path).save(activity{State: stateWorking})

	if err == nil {
		t.Error("save() reported no error")
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v, want nothing", left, err)
	}
}
