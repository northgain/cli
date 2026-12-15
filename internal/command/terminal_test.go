package command

import (
	"context"
	"errors"
	"io"
	"strings"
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

func TestStartTerminal_ContextThatEndsStopsARunningProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	terminal, err := Runner{}.StartTerminal(ctx, "sh", "-c", "exec sleep 60")
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}

	err = terminal.Wait()

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
}

func TestStartTerminal_ContextThatEndsReleasesAReaderWhileAGrandchildHoldsTheTerminal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	terminal, err := Runner{}.StartTerminal(ctx, "sh", "-c", `(trap "" HUP; sleep 5) & wait`)
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}
	released := make(chan struct{})

	go func() {
		defer close(released)
		_, _ = io.ReadAll(terminal) //nolint:errcheck // only that Read returns matters; a terminal closed under it reports an error
	}()

	select {
	case <-released:
	case <-time.After(3 * time.Second):
		t.Fatal("Read still waits 3 seconds after the context ended")
	}
	if err := terminal.Wait(); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
}
