package command

import (
	"context"
	"errors"
	"testing"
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

func TestResult_ComplaintIsTheFirstLineOfStderr(t *testing.T) {
	tests := []struct {
		name   string
		stderr string
		want   string
	}{
		{name: "one line", stderr: "cannot connect\n", want: "cannot connect"},
		{name: "several lines", stderr: "\n  cannot connect  \nmore detail\n", want: "cannot connect"},
		{name: "nothing written", stderr: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Result{Stderr: tt.stderr}.Complaint()

			if got != tt.want {
				t.Errorf("complaint = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRun_MissingProgramIsErrNotFound(t *testing.T) {
	_, err := Runner{}.Run(t.Context(), "ng-test-no-such-program")

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestRun_CancelledContextStopsTheProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := Runner{}.Run(ctx, "sh", "-c", "exec sleep 60")

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}
