package github

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

type fakeRunner struct {
	result command.Result
	err    error
	ran    []string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (command.Result, error) {
	f.ran = append([]string{name}, args...)
	return f.result, f.err
}

func TestProbe(t *testing.T) {
	failed := &command.ExitError{Name: "gh", Code: 1}
	tests := []struct {
		name   string
		result command.Result
		err    error
		want   ng.Probe
	}{
		{
			name:   "a signed-in account is working, with its login",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"success","active":true,"host":"github.com","login":"dev","tokenSource":"keyring"}]}}`},
			want:   ng.Probe{State: ng.ProbeWorking, Saw: "dev"},
		},
		{
			name: "gh not on PATH is missing",
			err:  fmt.Errorf("run gh: %w", command.ErrNotFound),
			want: ng.Probe{},
		},
		{
			name:   "no account is broken",
			result: command.Result{Stdout: `{"hosts":{}}`, Stderr: "You are not logged into any accounts on github.com\n"},
			want:   ng.Probe{State: ng.ProbeBroken, Saw: "no account for github.com"},
		},
		{
			name:   "an account whose token fails is broken, with where the token came from and the first line of gh's reason",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"error","active":true,"login":"dev","tokenSource":"keyring","error":"HTTP 401: Bad credentials\nbody: {}"}]}}`},
			want:   ng.Probe{State: ng.ProbeBroken, Saw: "dev: token from keyring: error: HTTP 401: Bad credentials"},
		},
		{
			name:   "a bad token from the environment has no login to show",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"error","active":true,"login":"","tokenSource":"GH_TOKEN","error":"401 Unauthorized"}]}}`},
			err:    failed,
			want:   ng.Probe{State: ng.ProbeBroken, Saw: "token from GH_TOKEN: error: 401 Unauthorized"},
		},
		{
			name:   "an account that is not the active one does not count",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"success","active":false,"login":"other"}]}}`},
			want:   ng.Probe{State: ng.ProbeBroken, Saw: "no account for github.com"},
		},
		{
			name:   "GitHub not answering is a failed look, not a missing sign-in",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"timeout","active":true,"login":"dev"}]}}`},
			err:    failed,
			want:   ng.Probe{State: ng.ProbeFailed, Saw: "dev: timeout"},
		},
		{
			name:   "gh that fails without an answer is a failed look, with its complaint",
			result: command.Result{Stderr: "unknown flag: --json\n"},
			err:    failed,
			want:   ng.Probe{State: ng.ProbeFailed, Saw: "unknown flag: --json"},
		},
		{
			name: "a failure that says nothing reports the exit status",
			err:  failed,
			want: ng.Probe{State: ng.ProbeFailed, Saw: "gh exited with status 1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{result: tt.result, err: tt.err}

			got, err := New(runner).Probe(t.Context())

			if err != nil {
				t.Fatalf("Probe: %v", err)
			}
			if got != tt.want {
				t.Errorf("probe = %+v, want %+v", got, tt.want)
			}
			want := []string{"gh", "auth", "status", "--active", "--hostname", "github.com", "--no-refresh", "--json", "hosts"}
			if !slices.Equal(runner.ran, want) {
				t.Errorf("ran %q, want %q", runner.ran, want)
			}
		})
	}
}

func TestProbe_ReturnsAnErrorItCannotExplain(t *testing.T) {
	tests := []struct {
		name   string
		result command.Result
		err    error
	}{
		{name: "the process could not be started", err: errors.New("fork failed")},
		{name: "a successful answer is not JSON", result: command.Result{Stdout: "github.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(&fakeRunner{result: tt.result, err: tt.err}).Probe(t.Context())

			if err == nil {
				t.Error("Probe returned no error")
			}
		})
	}
}
