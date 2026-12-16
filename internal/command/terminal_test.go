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
	terminal, err := Runner{}.StartTerminal(t.Context(), nil, "sh", "-c", "test -t 0 && test -t 1 && test -t 2")
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}

	if err := terminal.Wait(); err != nil {
		t.Errorf("Wait: %v, want a process whose three streams are a terminal", err)
	}
}

func TestStartTerminal_ProcessReadsWhatIsWrittenAndItsOutputIsRead(t *testing.T) {
	terminal, err := Runner{}.StartTerminal(t.Context(), nil, "sh", "-c", `read -r line; echo "got $line"`)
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
	terminal, err := Runner{}.StartTerminal(t.Context(), nil, "sh", "-c", "exit 3")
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

func TestStartTerminal_ContextThatEndsAfterTheProcessExitedDoesNotChangeTheResult(t *testing.T) {
	tests := []struct {
		name     string
		script   string
		wantCode int
	}{
		{name: "a process that succeeded still succeeded", script: "exit 0", wantCode: 0},
		{name: "a process that failed keeps its exit status", script: "exit 3", wantCode: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			terminal, err := Runner{}.StartTerminal(ctx, nil, "sh", "-c", tt.script)
			if err != nil {
				t.Fatalf("StartTerminal: %v", err)
			}
			if _, err := io.ReadAll(terminal); err != nil {
				t.Fatalf("Read: %v", err)
			}

			cancel()
			err = terminal.Wait()

			var exit *ExitError
			switch {
			case tt.wantCode == 0 && err != nil:
				t.Errorf("error = %v, want none", err)
			case tt.wantCode != 0 && (!errors.As(err, &exit) || exit.Code != tt.wantCode):
				t.Errorf("error = %v, want an *ExitError with status %d", err, tt.wantCode)
			}
		})
	}
}

func TestStartTerminal_MissingProgramIsErrNotFound(t *testing.T) {
	_, err := Runner{}.StartTerminal(t.Context(), nil, "ng-test-no-such-program")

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
	terminal, err := Runner{}.StartTerminal(ctx, nil, "sh", "-c", `(trap "" HUP; exec sleep 30 >"$1") & wait`, "sh", fifo)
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

func TestStartTerminal_ProcessStartsWithoutTheVariablesUnsetNames(t *testing.T) {
	t.Setenv("NG_TEST_DROPPED", "dropped")
	t.Setenv("NG_TEST_KEPT", "kept")

	terminal, err := Runner{}.StartTerminal(t.Context(), Unset{"NG_TEST_DROPPED"}, "sh", "-c", `echo "[${NG_TEST_DROPPED-unset}] [$NG_TEST_KEPT]"`)
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}
	output, err := io.ReadAll(terminal)

	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !strings.Contains(string(output), "[unset] [kept]") {
		t.Errorf("output = %q, want %q", output, "[unset] [kept]")
	}
	if err := terminal.Wait(); err != nil {
		t.Errorf("Wait: %v", err)
	}
}

func TestStartTerminal_TerminalIsWideEnoughThatALongLineIsNotWrapped(t *testing.T) {
	terminal, err := Runner{}.StartTerminal(t.Context(), nil, "stty", "size")
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}
	output, err := io.ReadAll(terminal)

	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got := strings.TrimSpace(string(output)); got != "50 1000" {
		t.Errorf("rows and columns = %q, want %q", got, "50 1000")
	}
	if err := terminal.Wait(); err != nil {
		t.Errorf("Wait: %v", err)
	}
}
