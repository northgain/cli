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
	return fakeProber{found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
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

func open(t *testing.T, result Result, want ...string) []ng.Check {
	t.Helper()
	left := ng.OpenChecks(result.Left)
	if !slices.Equal(states(left), want) {
		t.Fatalf("left open %v, want %v", states(left), want)
	}
	return left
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
	open(t, result)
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
	open(t, result, "Config missing")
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
	open(t, result)
}

func TestSetup_ReportsEveryOpenProgramAndStillWritesTheConfig(t *testing.T) {
	config := &fakeConfig{}
	setup := Setup{
		Docker: fakeProber{found: ng.Probe{State: ng.ProbeBroken, Saw: "Cannot connect"}},
		Tmux:   fakeProber{},
		GitHub: working(),
		Config: config,
	}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Docker broken", "tmux missing")
	if config.writes != 1 {
		t.Errorf("wrote the config %d times, want 1", config.writes)
	}
}

func TestSetup_ProbeThatCannotLookIsAFailedCheckBesideTheOthers(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantDetail string
	}{
		{name: "no answer in time", err: fmt.Errorf("probe docker: %w", context.DeadlineExceeded), wantDetail: "docker version: no answer after 10s"},
		{name: "the program could not be started", err: errors.New("probe docker: bad CPU type in executable"), wantDetail: "docker version: probe docker: bad CPU type in executable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := readyMac(&fakeConfig{exists: true})
			setup.Docker = fakeProber{err: tt.err}
			setup.Tmux = fakeProber{}

			result, err := setup.Run(t.Context(), Input{Check: true})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			left := open(t, result, "Docker broken", "tmux missing")
			if got := left[0].Diagnostic; got.Reason != ng.ReasonCheckFailed || got.Detail != tt.wantDetail {
				t.Errorf("diagnostic = %+v, want reason %s and detail %q", got, ng.ReasonCheckFailed, tt.wantDetail)
			}
		})
	}
}

func TestSetup_ConfigThatCannotBeUsedIsABrokenCheckBesideTheOthers(t *testing.T) {
	failure := errors.New("config.toml is a link to a file that does not exist")
	tests := []struct {
		name   string
		config *fakeConfig
	}{
		{name: "it cannot be looked for", config: &fakeConfig{findErr: failure}},
		{name: "it cannot be written", config: &fakeConfig{writeErr: failure}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := readyMac(tt.config)
			setup.Tmux = fakeProber{}

			result, err := setup.Run(t.Context(), Input{})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			left := open(t, result, "tmux missing", "Config broken")
			if got := left[1].Diagnostic; got.Reason != ng.ReasonUnusable {
				t.Errorf("reason = %s, want %s", got.Reason, ng.ReasonUnusable)
			}
			if tt.config.writes != 0 || len(result.Applied) != 0 {
				t.Errorf("wrote the config %d times and applied %v, want nothing", tt.config.writes, result.Applied)
			}
		})
	}
}

func TestSetup_CancelledRunIsAnErrorNotAnOpenCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	setup := readyMac(&fakeConfig{exists: true})
	setup.Docker = fakeProber{err: fmt.Errorf("probe docker: %w", context.Canceled)}

	_, err := setup.Run(ctx, Input{Check: true})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}
