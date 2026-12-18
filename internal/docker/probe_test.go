package docker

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
	input  string
	lines  []string
	// reply, when set, answers each run by its arguments in place of result and err.
	reply func(args []string) (command.Result, error)
	calls [][]string
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) (command.Result, error) {
	return f.RunWithOptions(ctx, command.Options{}, name, args...)
}

func (f *fakeRunner) RunWithOptions(_ context.Context, opts command.Options, name string, args ...string) (command.Result, error) {
	f.ran = append([]string{name}, args...)
	f.calls = append(f.calls, f.ran)
	if opts.Input != "" {
		f.input = opts.Input
	}
	for _, line := range f.lines {
		if opts.Output == nil {
			break
		}
		opts.Output(command.Line{Stream: command.Stderr, Text: line})
	}
	if f.reply != nil {
		return f.reply(args)
	}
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
			name:   "a daemon that answers is working, with its version",
			result: command.Result{Stdout: `{"Client":{"Version":"29.10.1"},"Server":{"Version":"29.10.0"}}`},
			want:   ng.Probe{State: ng.ProbeWorking, Saw: "29.10.0"},
		},
		{
			name: "docker not on PATH is not installed",
			err:  fmt.Errorf("run docker: %w", command.ErrNotFound),
			want: ng.Probe{},
		},
		{
			name: "a stopped daemon is installed and not working, with docker's complaint",
			result: command.Result{
				Stdout: `{"Client":{"Version":"29.10.1"},"Server":null}`,
				Stderr: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?\n",
			},
			err:  &command.ExitError{Name: "docker", Code: 1},
			want: ng.Probe{State: ng.ProbeBroken, Saw: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"},
		},
		{
			name:   "an answer with no server is not working",
			result: command.Result{Stdout: `{"Client":{"Version":"29.10.1"},"Server":null}`},
			want:   ng.Probe{State: ng.ProbeBroken, Saw: "no server version"},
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
			if want := []string{"docker", "version", "--format", "{{json .}}"}; !slices.Equal(runner.ran, want) {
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
		{name: "the answer is not JSON", result: command.Result{Stdout: "Docker version 29"}},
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
