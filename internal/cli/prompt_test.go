package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/term"

	"github.com/northgain/cli/internal/ng"
)

const label = "Paste the code: "

type asked struct {
	secret ng.Secret
	err    error
}

// What is written to keyboard arrives as if typed, and what is read from it is what the screen shows.
type prompt struct {
	keyboard *os.File
	terminal *os.File
	before   *term.State
	done     <-chan asked
}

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

// within fails the test when do has not returned in time, so a prompt that hangs fails and does not stall the run.
func within[T any](t *testing.T, what string, do func() T) T {
	t.Helper()
	result := make(chan T, 1)
	go func() { result <- do() }()
	select {
	case got := <-result:
		return got
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// startPrompt returns once the label is on the screen, so what the test types next is typed at the prompt.
func startPrompt(ctx context.Context, t *testing.T) prompt {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	p := prompt{keyboard: keyboard, terminal: terminal}
	p.before = p.state(t)
	done := make(chan asked, 1)
	go func() {
		secret, err := askSecret(ctx, terminal, terminal, label)
		done <- asked{secret: secret, err: err}
	}()
	p.done = done
	p.readUntil(t, label)
	return p
}

func (p prompt) state(t *testing.T) *term.State {
	t.Helper()
	state, err := term.GetState(int(p.terminal.Fd()))
	if err != nil {
		t.Fatalf("read the terminal's state: %v", err)
	}
	return state
}

func (p prompt) typeKeys(t *testing.T, keys string) {
	t.Helper()
	if _, err := io.WriteString(p.keyboard, keys); err != nil {
		t.Fatalf("type %q: %v", keys, err)
	}
}

func (p prompt) readUntil(t *testing.T, text string) string {
	t.Helper()
	type screen struct {
		shown string
		err   error
	}
	got := within(t, "the screen to show "+strconv.Quote(text), func() screen {
		var shown strings.Builder
		buffer := make([]byte, 256)
		for !strings.Contains(shown.String(), text) {
			n, err := p.keyboard.Read(buffer)
			if err != nil {
				return screen{shown: shown.String(), err: err}
			}
			shown.Write(buffer[:n])
		}
		return screen{shown: shown.String()}
	})
	if got.err != nil {
		t.Fatalf("read the screen: %v, after %q", got.err, got.shown)
	}
	return got.shown
}

func (p prompt) answer(t *testing.T) asked {
	t.Helper()
	return within(t, "the prompt to return", func() asked { return <-p.done })
}

// assertPutBack fails unless the terminal is as it was before the prompt and shows what is typed again.
func (p prompt) assertPutBack(t *testing.T) (shown string) {
	t.Helper()
	if !reflect.DeepEqual(p.state(t), p.before) {
		t.Error("the terminal was not put back as it was")
	}
	p.typeKeys(t, "shown\n")
	return p.readUntil(t, "shown")
}

func TestAskSecret_ReturnsWhatWasTypedWithoutShowingIt(t *testing.T) {
	tests := []struct {
		name string
		keys string
	}{
		{name: "typed and ended with Enter", keys: "hunter2\r"},
		{name: "a mistake rubbed out", keys: "hunter3\x7f2\r"},
		{name: "pasted without a line end by a terminal that marks pastes, then Enter", keys: "\x1b[200~hunter2\x1b[201~\r"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := startPrompt(t.Context(), t)

			p.typeKeys(t, tt.keys)
			got := p.answer(t)

			if got.err != nil {
				t.Fatalf("askSecret: %v", got.err)
			}
			if got.secret.Reveal() != "hunter2" {
				t.Errorf("secret = %q, want %q", got.secret.Reveal(), "hunter2")
			}
			if shown := p.assertPutBack(t); strings.Contains(shown, "hunter") {
				t.Errorf("the screen showed %q, which holds the secret", shown)
			}
		})
	}
}

func TestAskSecret_CancelledPromptPutsTheTerminalBack(t *testing.T) {
	tests := []struct {
		name string
		// keys are typed at the prompt; with none, the context is ended.
		keys string
	}{
		{name: "the context ends"},
		{name: "Ctrl-C is typed", keys: "hunt\x03"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := startPrompt(ctx, t)

			if tt.keys == "" {
				cancel()
			} else {
				p.typeKeys(t, tt.keys)
			}
			got := p.answer(t)

			if !errors.Is(got.err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", got.err)
			}
			if got.secret.Reveal() != "" {
				t.Error("a cancelled prompt returned what was typed")
			}
			p.assertPutBack(t)
		})
	}
}

func TestAskSecret_MarkedPasteWithALineEndIsRefused(t *testing.T) {
	p := startPrompt(t.Context(), t)

	p.typeKeys(t, "\x1b[200~hunter2\rmore\r\x1b[201~")
	got := p.answer(t)

	if !errors.Is(got.err, errMarkedPaste) {
		t.Errorf("error = %v, want errMarkedPaste", got.err)
	}
	if got.secret.Reveal() != "" {
		t.Error("a refused paste returned its first line")
	}
}

func TestAskSecret_ContextAlreadyEndedNeverTouchesTheTerminal(t *testing.T) {
	_, terminal := openTerminal(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out bytes.Buffer

	_, err := askSecret(ctx, terminal, &out, label)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if out.Len() != 0 {
		t.Errorf("out = %q, want no prompt", out.String())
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

	_, err = askSecret(t.Context(), file, &out, label)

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

func TestIsTerminal_IsTrueOnlyForATerminal(t *testing.T) {
	_, terminal := openTerminal(t)
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = devNull.Close() }) //nolint:errcheck // the test is over
	file, err := os.Create(t.TempDir() + "/out")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() }) //nolint:errcheck // the test is over
	tests := []struct {
		name string
		f    *os.File
		want bool
	}{
		{name: "a terminal", f: terminal, want: true},
		{name: "the null device, which is a character device too", f: devNull},
		{name: "a file", f: file},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsTerminal(tt.f); got != tt.want {
				t.Errorf("IsTerminal = %t, want %t", got, tt.want)
			}
		})
	}
}
