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
	tests := []struct {
		name   string
		result command.Result
		err    error
		want   ng.Probe
	}{
		{
			name:   "a signed-in account is working, with its login",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"success","active":true,"host":"github.com","login":"dev"}]}}`},
			want:   ng.Probe{Installed: true, Working: true, Saw: "dev"},
		},
		{
			name: "gh not on PATH is not installed",
			err:  fmt.Errorf("run gh: %w", command.ErrNotFound),
			want: ng.Probe{},
		},
		{
			name:   "no account is installed and not working",
			result: command.Result{Stdout: `{"hosts":{}}`, Stderr: "You are not logged into any accounts on github.com\n"},
			want:   ng.Probe{Installed: true, Saw: "no account for github.com"},
		},
		{
			name:   "an account whose token fails is not working, with gh's reason",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"error","active":true,"login":"dev","error":"HTTP 401: Bad credentials"}]}}`},
			want:   ng.Probe{Installed: true, Saw: "dev: error: HTTP 401: Bad credentials"},
		},
		{
			name:   "an account that is not the active one does not count",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"success","active":false,"login":"other"}]}}`},
			want:   ng.Probe{Installed: true, Saw: "no account for github.com"},
		},
		{
			name:   "gh that fails without JSON is too old, with its complaint",
			result: command.Result{Stderr: "unknown flag: --json\n"},
			err:    &command.ExitError{Name: "gh", Code: 1},
			want:   ng.Probe{Installed: true, Outdated: true, Saw: "unknown flag: --json"},
		},
		{
			name: "a failure that says nothing reports the exit status",
			err:  &command.ExitError{Name: "gh", Code: 1},
			want: ng.Probe{Installed: true, Outdated: true, Saw: "gh exited with status 1"},
		},
		{
			name:   "gh that fails but answers in JSON is judged by its answer",
			result: command.Result{Stdout: `{"hosts":{"github.com":[{"state":"timeout","active":true,"login":"dev"}]}}`},
			err:    &command.ExitError{Name: "gh", Code: 1},
			want:   ng.Probe{Installed: true, Saw: "dev: timeout"},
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
		{name: "the answer is not JSON", result: command.Result{Stdout: "github.com"}},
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
