// Package terminaltest gives a test a terminal to run something on.
package terminaltest

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// patience is long, since a test of a real harness cannot be told when it has drawn.
const patience = 30 * time.Second

// mostTries is how often a terminal that does not open is tried.
const mostTries = 5

// Terminal is a pseudo-terminal that keeps everything drawn on it.
type Terminal struct {
	// Inner is the end to hand to what runs on the terminal.
	Inner *os.File
	outer *os.File
	mu    sync.Mutex
	drawn bytes.Buffer
}

// Open returns a terminal of this size, closed when the test ends.
func Open(t *testing.T, columns, rows uint16) *Terminal {
	t.Helper()
	outer, inner, err := pty.Open()
	// macOS now and then fails to open one of many opened at once.
	for tries := 1; err != nil && tries < mostTries; tries++ {
		outer, inner, err = pty.Open()
	}
	if err != nil {
		t.Fatalf("open a pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _, _ = inner.Close(), outer.Close() }) //nolint:errcheck // the test is over
	term := &Terminal{Inner: inner, outer: outer}
	term.Resize(t, columns, rows)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := outer.Read(buf)
			term.mu.Lock()
			term.drawn.Write(buf[:n])
			term.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return term
}

// Resize makes the terminal another size, and tells what runs on it.
func (term *Terminal) Resize(t *testing.T, columns, rows uint16) {
	t.Helper()
	if err := pty.Setsize(term.outer, &pty.Winsize{Rows: rows, Cols: columns}); err != nil {
		t.Fatal(err)
	}
}

// Size is the terminal's columns and rows.
func (term *Terminal) Size(t *testing.T) (columns, rows int) {
	t.Helper()
	rows, columns, err := pty.Getsize(term.outer)
	if err != nil {
		t.Fatal(err)
	}
	return columns, rows
}

// Text is everything drawn so far, escape sequences included.
func (term *Terminal) Text() string {
	term.mu.Lock()
	defer term.mu.Unlock()
	return term.drawn.String()
}

// Forget drops what was drawn so far, so a wait sees only what comes next.
func (term *Terminal) Forget() {
	term.mu.Lock()
	defer term.mu.Unlock()
	term.drawn.Reset()
}

// Press types keys.
func (term *Terminal) Press(t *testing.T, keys string) {
	t.Helper()
	if _, err := term.outer.WriteString(keys); err != nil {
		t.Fatal(err)
	}
}

// Shows is a condition for WaitUntil: text was drawn.
func (term *Terminal) Shows(text string) func() bool {
	return func() bool { return strings.Contains(term.Text(), text) }
}

// WaitUntil waits for what, and fails the test when ended says that what runs on the terminal is over first.
func (term *Terminal) WaitUntil(t *testing.T, what string, ended <-chan error, holds func() bool) {
	t.Helper()
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	late := time.After(patience)
	for !holds() {
		select {
		case err := <-ended:
			t.Fatalf("it ended with %v before %s; the screen was:\n%s", err, what, term.Text())
		case <-late:
			t.Fatalf("timed out waiting for %s; the screen was:\n%s", what, term.Text())
		case <-poll.C:
		}
	}
}
