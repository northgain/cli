package command

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRun_ReturnsWhatTheProcessWrote(t *testing.T) {
	got, err := Runner{}.Run(t.Context(), "sh", "-c", "echo out; echo err >&2")

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (Result{Stdout: "out\n", Stderr: "err\n"}); got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestRun_NonZeroExitIsAnExitErrorThatKeepsTheOutput(t *testing.T) {
	got, err := Runner{}.Run(t.Context(), "sh", "-c", "echo out; echo err >&2; exit 3")

	var exit *ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("error = %v, want an *ExitError", err)
	}
	if exit.Code != 3 || exit.Name != "sh" {
		t.Errorf("exit = %+v, want sh with status 3", exit)
	}
	if want := (Result{Stdout: "out\n", Stderr: "err\n"}); got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestRun_KeepsOnlyTheFirstMebibyteOfAStream(t *testing.T) {
	got, err := Runner{}.Run(t.Context(), "sh", "-c", "yes | head -c 2000000")

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.Stdout) != maxCapture {
		t.Errorf("kept %d bytes of stdout, want %d", len(got.Stdout), maxCapture)
	}
}

func TestRun_MissingProgramIsErrNotFound(t *testing.T) {
	_, err := Runner{}.Run(t.Context(), "ng-test-no-such-program")

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestRun_ContextThatEndsStopsARunningProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	_, err := Runner{}.Run(ctx, "sh", "-c", "exec sleep 60")

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
}

func TestResult_Complaint(t *testing.T) {
	exit := &ExitError{Name: "tool", Code: 1}
	tests := []struct {
		name   string
		stderr string
		want   string
	}{
		{name: "one line of stderr", stderr: "cannot connect\n", want: "cannot connect"},
		{name: "the first of several lines", stderr: "\n  cannot connect  \nmore detail\n", want: "cannot connect"},
		{name: "the failure when stderr is empty", stderr: "", want: "tool exited with status 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Result{Stderr: tt.stderr}.Complaint(exit)

			if got != tt.want {
				t.Errorf("complaint = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunWithInput_ProcessReadsTheInput(t *testing.T) {
	got, err := Runner{}.RunWithInput(t.Context(), "first\nsecond\n", "sh", "-c", "read -r a; read -r b; echo \"$b $a\"")

	if err != nil {
		t.Fatalf("RunWithInput: %v", err)
	}
	if got.Stdout != "second first\n" {
		t.Errorf("stdout = %q, want %q", got.Stdout, "second first\n")
	}
}
