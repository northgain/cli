package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

type fakeProber struct {
	found ng.Probe
	err   error
}

func (f fakeProber) Probe(context.Context) (ng.Probe, error) {
	return f.found, f.err
}

type fakeConfig struct {
	exists bool
	// appearsBeforeWrite stands for another run writing the file after the snapshot.
	appearsBeforeWrite bool
	writes             int
	findErr            error
	writeErr           error
}

func (f *fakeConfig) Find(context.Context) (ng.ConfigFile, error) {
	return ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.exists}, f.findErr
}

func (f *fakeConfig) WriteDefault(context.Context) (bool, error) {
	if f.writeErr != nil {
		return false, f.writeErr
	}
	if f.appearsBeforeWrite {
		f.exists = true
		return false, nil
	}
	f.writes++
	f.exists = true
	return true, nil
}

func working() fakeProber {
	return fakeProber{found: ng.Probe{Installed: true, Working: true, Saw: "1.2.3"}}
}

func readyMac(config *fakeConfig) Setup {
	return Setup{Docker: working(), Tmux: working(), GitHub: working(), Config: config}
}

func states(checks []ng.Check) []string {
	var got []string
	for _, check := range checks {
		got = append(got, check.Name+" "+string(check.State))
	}
	return got
}

func TestSetup_WritesTheDefaultConfigWhenNoneExists(t *testing.T) {
	config := &fakeConfig{}

	result, err := readyMac(config).Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if config.writes != 1 {
		t.Errorf("wrote the config %d times, want 1", config.writes)
	}
	if want := []ng.SetupAction{ng.WriteDefaultConfig}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config missing"}; !slices.Equal(states(result.Found), want) {
		t.Errorf("found %v, want %v", states(result.Found), want)
	}
	if open := ng.OpenChecks(result.Left); len(open) != 0 {
		t.Errorf("left open %v, want nothing", states(open))
	}
}

func TestSetup_SecondRunPlansNothing(t *testing.T) {
	config := &fakeConfig{}
	setup := readyMac(config)
	if _, err := setup.Run(t.Context(), Input{}); err != nil {
		t.Fatalf("first Run: %v", err)
	}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if len(result.Applied) != 0 || config.writes != 1 {
		t.Errorf("second run applied %v and the config was written %d times, want nothing new", result.Applied, config.writes)
	}
}

func TestSetup_CheckChangesNothing(t *testing.T) {
	config := &fakeConfig{}

	result, err := readyMac(config).Run(t.Context(), Input{Check: true})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if config.writes != 0 || len(result.Applied) != 0 {
		t.Errorf("check wrote the config %d times and applied %v, want nothing", config.writes, result.Applied)
	}
	if want := []string{"Config missing"}; !slices.Equal(states(ng.OpenChecks(result.Left)), want) {
		t.Errorf("left open %v, want %v", states(ng.OpenChecks(result.Left)), want)
	}
}

func TestSetup_ConfigWrittenByAnotherRunIsNotClaimed(t *testing.T) {
	config := &fakeConfig{appearsBeforeWrite: true}

	result, err := readyMac(config).Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(result.Applied) != 0 {
		t.Errorf("applied %v, want nothing claimed", result.Applied)
	}
	if open := ng.OpenChecks(result.Left); len(open) != 0 {
		t.Errorf("left open %v, want nothing", states(open))
	}
}

func TestSetup_ReportsEveryOpenProgramAndStillWritesTheConfig(t *testing.T) {
	config := &fakeConfig{}
	setup := Setup{
		Docker: fakeProber{found: ng.Probe{Installed: true, Saw: "Cannot connect"}},
		Tmux:   fakeProber{},
		GitHub: working(),
		Config: config,
	}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"Docker broken", "tmux missing"}; !slices.Equal(states(ng.OpenChecks(result.Left)), want) {
		t.Errorf("left open %v, want %v", states(ng.OpenChecks(result.Left)), want)
	}
	if config.writes != 1 {
		t.Errorf("wrote the config %d times, want 1", config.writes)
	}
}

func TestSetup_ProgramThatDoesNotAnswerInTimeIsBroken(t *testing.T) {
	setup := readyMac(&fakeConfig{exists: true})
	setup.Docker = fakeProber{err: fmt.Errorf("probe docker: %w", context.DeadlineExceeded)}

	result, err := setup.Run(t.Context(), Input{Check: true})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open := ng.OpenChecks(result.Left)
	if want := []string{"Docker broken"}; !slices.Equal(states(open), want) {
		t.Fatalf("left open %v, want %v", states(open), want)
	}
	if want := "docker version: no answer after 10s"; open[0].Diagnostic.Detail != want {
		t.Errorf("detail = %q, want %q", open[0].Diagnostic.Detail, want)
	}
}

func TestSetup_CancelledRunIsAnErrorNotABrokenProgram(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	setup := readyMac(&fakeConfig{exists: true})
	setup.Docker = fakeProber{err: fmt.Errorf("probe docker: %w", context.Canceled)}

	_, err := setup.Run(ctx, Input{Check: true})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestSetup_ReturnsAnErrorItCannotExplain(t *testing.T) {
	failure := errors.New("disk on fire")
	tests := []struct {
		name  string
		setup func() Setup
	}{
		{name: "a probe fails", setup: func() Setup {
			s := readyMac(&fakeConfig{exists: true})
			s.GitHub = fakeProber{err: failure}
			return s
		}},
		{name: "the config cannot be looked for", setup: func() Setup { return readyMac(&fakeConfig{findErr: failure}) }},
		{name: "the config cannot be written", setup: func() Setup { return readyMac(&fakeConfig{writeErr: failure}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.setup().Run(t.Context(), Input{})

			if !errors.Is(err, failure) {
				t.Errorf("error = %v, want %v", err, failure)
			}
		})
	}
}
