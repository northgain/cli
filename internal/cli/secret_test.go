package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/creack/pty"
	"golang.org/x/term"

	"github.com/northgain/cli/internal/ng"
)

type asked struct {
	secret ng.Secret
	err    error
}

// keyboard is the far end of a terminal: what is written to it arrives as if typed, and what is read from it is what the screen shows.
func openTerminal(t *testing.T) (keyboard, terminal *os.File) {
	t.Helper()
	keyboard, terminal, err := pty.Open()
	if err != nil {
		t.Fatalf("open a pseudo-terminal: %v", err)
	}
	t.Cleanup(func() {
		_ = keyboard.Close() //nolint:errcheck // the test is over
		_ = terminal.Close() //nolint:errcheck // the test is over
	})
	return keyboard, terminal
}

func terminalState(t *testing.T, terminal *os.File) *term.State {
	t.Helper()
	state, err := term.GetState(int(terminal.Fd()))
	if err != nil {
		t.Fatalf("read the terminal's state: %v", err)
	}
	return state
}

// startAsking returns once the prompt has turned echo off, so what the test types next is typed unseen.
func startAsking(ctx context.Context, t *testing.T, terminal *os.File, out io.Writer) <-chan asked {
	t.Helper()
	before := terminalState(t, terminal)
	done := make(chan asked, 1)
	go func() {
		secret, err := askSecret(ctx, terminal, out, "Paste the code: ")
		done <- asked{secret: secret, err: err}
	}()
	for reflect.DeepEqual(terminalState(t, terminal), before) {
		if t.Context().Err() != nil {
			t.Fatal("the prompt never changed the terminal")
		}
		runtime.Gosched()
	}
	return done
}

func TestAskSecret_ReturnsWhatWasTypedWithoutShowingIt(t *testing.T) {
	keyboard, terminal := openTerminal(t)
	before := terminalState(t, terminal)
	var out bytes.Buffer
	done := startAsking(t.Context(), t, terminal, &out)

	if _, err := io.WriteString(keyboard, "hunter2\n"); err != nil {
		t.Fatalf("type the secret: %v", err)
	}
	got := <-done

	if got.err != nil {
		t.Fatalf("askSecret: %v", got.err)
	}
	if got.secret.Reveal() != "hunter2" {
		t.Errorf("secret = %q, want %q", got.secret.Reveal(), "hunter2")
	}
	if out.String() != "Paste the code: \n" {
		t.Errorf("out = %q, want the label and the line's end", out.String())
	}
	if !reflect.DeepEqual(terminalState(t, terminal), before) {
		t.Error("the terminal was not put back as it was")
	}
	if shown := typeAndRead(t, keyboard, "shown"); strings.Contains(shown, "hunter2") {
		t.Errorf("the terminal showed %q, which holds the secret", shown)
	}
}

func TestAskSecret_CancelledPromptPutsTheTerminalBack(t *testing.T) {
	keyboard, terminal := openTerminal(t)
	before := terminalState(t, terminal)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out bytes.Buffer
	done := startAsking(ctx, t, terminal, &out)

	cancel()
	got := <-done

	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", got.err)
	}
	if !reflect.DeepEqual(terminalState(t, terminal), before) {
		t.Error("the terminal was not put back as it was")
	}
	if shown := typeAndRead(t, keyboard, "shown"); !strings.Contains(shown, "shown") {
		t.Errorf("the terminal showed %q, want it to echo again", shown)
	}
}

func TestAskSecret_InputThatIsNotATerminalIsRefused(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "input")
	if err != nil {
		t.Fatalf("create the input: %v", err)
	}
	t.Cleanup(func() { _ = file.Close() }) //nolint:errcheck // the test is over
	if _, err := file.WriteString("hunter2\n"); err != nil {
		t.Fatalf("write the input: %v", err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("rewind the input: %v", err)
	}
	var out bytes.Buffer

	_, err = askSecret(t.Context(), file, &out, "Paste the code: ")

	if !errors.Is(err, errNotATerminal) {
		t.Errorf("error = %v, want errNotATerminal", err)
	}
	if out.Len() != 0 {
		t.Errorf("out = %q, want no prompt", out.String())
	}
	if rest, _ := io.ReadAll(file); string(rest) != "hunter2\n" { //nolint:errcheck // a failed read leaves rest short, which fails the test
		t.Errorf("left unread = %q, want all of the input", rest)
	}
}

// typeAndRead types word and returns what the terminal showed up to and including it.
func typeAndRead(t *testing.T, keyboard *os.File, word string) string {
	t.Helper()
	if _, err := io.WriteString(keyboard, word+"\n"); err != nil {
		t.Fatalf("type %q: %v", word, err)
	}
	var shown strings.Builder
	buffer := make([]byte, 256)
	for !strings.Contains(shown.String(), word) {
		n, err := keyboard.Read(buffer)
		if err != nil {
			t.Fatalf("read the terminal: %v, after %q", err, shown.String())
		}
		shown.Write(buffer[:n])
	}
	return shown.String()
}
