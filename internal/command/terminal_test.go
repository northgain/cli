package command

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestRunWithOptions_TerminalIsTheProcesssInputAndOutputAndItsErrorsAreKept(t *testing.T) {
	screen, terminal, err := pty.Open()
	if err != nil {
		t.Fatalf("open a pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = screen.Close() }) //nolint:errcheck // the test is over
	if _, err := screen.WriteString("typed\n"); err != nil {
		t.Fatal(err)
	}
	script := `test -t 0 && test -t 1 && read line && echo "read $line"; echo complaint >&2; exit 3`
	shown := make(chan []byte, 1)
	go func() {
		// The read ends with an error once both sides are closed; what came before is the screen.
		text, _ := io.ReadAll(screen) //nolint:errcheck // see above
		shown <- text
	}()

	result, err := Runner{}.RunWithOptions(t.Context(), Options{Terminal: Terminal{In: terminal, Out: terminal}}, "sh", "-c", script)
	_ = terminal.Close() //nolint:errcheck // the process is done with it

	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 3 {
		t.Fatalf("error = %v, want exit status 3", err)
	}
	if result.Stderr != "complaint\n" || result.Stdout != "" {
		t.Errorf("result = %+v, want only stderr kept", result)
	}
	if text := <-shown; !bytes.Contains(text, []byte("read typed")) {
		t.Errorf("the terminal showed %q, want the process to have read from it and written to it", text)
	}
}

func TestRunWithOptions_AProcessIsToldItsOwnTerminalWasResized(t *testing.T) {
	screen, terminal, err := pty.Open()
	if err != nil {
		t.Fatalf("open a pseudo-terminal: %v", err)
	}
	var telling sync.WaitGroup
	t.Cleanup(func() {
		_ = terminal.Close() //nolint:errcheck // the test is over
		telling.Wait()
		_ = screen.Close() //nolint:errcheck // the test is over
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	telling.Go(func() {
		// It is ready to be told once it has said so.
		if _, err := io.ReadFull(screen, make([]byte, len("ready"))); err == nil {
			_ = pty.Setsize(screen, &pty.Winsize{Rows: 7, Cols: 70}) //nolint:errcheck // the process is then never told, and the test fails
		}
	})
	script := `trap 'exit 7' WINCH; printf ready; while :; do sleep 0.05; done`

	_, err = Runner{}.RunWithOptions(ctx, Options{Terminal: Terminal{In: terminal, Out: terminal, Own: true}}, "sh", "-c", script)

	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 7 {
		t.Errorf("error = %v, want the exit the process makes once told", err)
	}
}

func TestRunWithOptions_RefusesATerminalWithAnotherInputOrOutput(t *testing.T) {
	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() }) //nolint:errcheck // the test is over
	both := Terminal{In: file, Out: file}
	tests := []struct {
		name string
		opts Options
	}{
		{name: "input written to it", opts: Options{Terminal: both, Input: "typed"}},
		{name: "its input held open", opts: Options{Terminal: both, HoldInput: true}},
		{name: "input written and held open", opts: Options{Input: "typed", HoldInput: true}},
		{name: "its output passed on", opts: Options{Terminal: both, Output: func(Line) {}}},
		{name: "no output", opts: Options{Terminal: Terminal{In: file}}},
		{name: "no input", opts: Options{Terminal: Terminal{Out: file}}},
		{name: "input streamed and written", opts: Options{Stdin: strings.NewReader("x"), Input: "typed"}},
		{name: "input streamed and held open", opts: Options{Stdin: strings.NewReader("x"), HoldInput: true}},
		{name: "input streamed and the terminal's", opts: Options{Stdin: strings.NewReader("x"), Terminal: both}},
		{name: "output streamed and passed on", opts: Options{Stdout: io.Discard, Output: func(Line) {}}},
		{name: "output streamed and kept", opts: Options{Stdout: io.Discard, KeepAll: true}},
		{name: "output streamed and the terminal's", opts: Options{Stdout: io.Discard, Terminal: both}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := (Runner{}).RunWithOptions(t.Context(), tt.opts, "true"); err == nil {
				t.Error("RunWithOptions returned no error")
			}
		})
	}
}
