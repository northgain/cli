package tmux

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestProbe(t *testing.T) {
	tests := []struct {
		name   string
		result command.Result
		err    error
		want   ng.Probe
	}{
		{
			name:   "tmux that runs is working, with its version",
			result: command.Result{Stdout: "tmux 3.8a\n"},
			want:   ng.Probe{State: ng.ProbeWorking, Saw: "3.8a"},
		},
		{
			name: "tmux not on PATH is not installed",
			err:  fmt.Errorf("run tmux: %w", command.ErrNotFound),
			want: ng.Probe{},
		},
		{
			name:   "tmux that fails is installed and not working, with its complaint",
			result: command.Result{Stderr: "dyld: Library not loaded: libevent\n"},
			err:    &command.ExitError{Name: "tmux", Code: 134},
			want:   ng.Probe{State: ng.ProbeBroken, Saw: "dyld: Library not loaded: libevent"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(tt.result, tt.err)}

			got, err := New(runner).Probe(t.Context())

			if err != nil {
				t.Fatalf("Probe: %v", err)
			}
			if got != tt.want {
				t.Errorf("probe = %+v, want %+v", got, tt.want)
			}
			if want := []string{"tmux", "-V"}; !slices.Equal(runner.Last().Command(), want) {
				t.Errorf("ran %q, want %q", runner.Last().Command(), want)
			}
		})
	}
}

func TestProbe_ReturnsAnErrorItCannotExplain(t *testing.T) {
	_, err := New(&commandtest.Runner{Reply: commandtest.Always(command.Result{}, errors.New("fork failed"))}).Probe(t.Context())

	if err == nil {
		t.Error("Probe returned no error")
	}
}
