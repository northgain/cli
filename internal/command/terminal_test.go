package command

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStartTerminal_ProcessRunsOnATerminal(t *testing.T) {
	terminal, err := Runner{}.StartTerminal(t.Context(), "sh", "-c", "test -t 0 && test -t 1 && test -t 2")
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}

	if err := terminal.Wait(); err != nil {
		t.Errorf("Wait: %v, want a process whose three streams are a terminal", err)
	}
}

func TestStartTerminal_ProcessReadsWhatIsWrittenAndItsOutputIsRead(t *testing.T) {
	terminal, err := Runner{}.StartTerminal(t.Context(), "sh", "-c", `read -r line; echo "got $line"`)
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}

	if _, err := io.WriteString(terminal, "the code\n"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	output, err := io.ReadAll(terminal)

	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !strings.Contains(string(output), "got the code") {
		t.Errorf("output = %q, want it to hold %q", output, "got the code")
	}
	if err := terminal.Wait(); err != nil {
		t.Errorf("Wait: %v", err)
	}
}

func TestStartTerminal_NonZeroExitIsAnExitError(t *testing.T) {
	terminal, err := Runner{}.StartTerminal(t.Context(), "sh", "-c", "exit 3")
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}

	err = terminal.Wait()

	var exit *ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("error = %v, want an *ExitError", err)
	}
	if exit.Code != 3 || exit.Name != "sh" {
		t.Errorf("exit = %+v, want sh with status 3", exit)
	}
}

func TestStartTerminal_MissingProgramIsErrNotFound(t *testing.T) {
	_, err := Runner{}.StartTerminal(t.Context(), "ng-test-no-such-program")

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestStartTerminal_ContextThatEndsKillsTheProcessAndItsChildren(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "held-by-the-grandchild")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("Mkfifo: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// The grandchild ignores the hangup a closing terminal sends, so only the kill can end it.
	terminal, err := Runner{}.StartTerminal(ctx, "sh", "-c", `(trap "" HUP; exec sleep 30 >"$1") & wait`, "sh", fifo)
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}
	grandchildGone := make(chan error, 1)
	go func() {
		// The open returns once the grandchild holds the other end, and the read once nothing does.
		held, err := os.Open(fifo)
		if err != nil {
			grandchildGone <- err
			return
		}
		defer held.Close() //nolint:errcheck // nothing was written
		cancel()
		_, err = io.ReadAll(held)
		grandchildGone <- err
	}()

	select {
	case err := <-grandchildGone:
		if err != nil {
			t.Fatalf("wait for the grandchild: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the grandchild still runs 5 seconds after the context ended")
	}
	if _, err := io.ReadAll(terminal); err != nil {
		t.Errorf("Read: %v, want the end of the output", err)
	}
	if err := terminal.Wait(); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}
