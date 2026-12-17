package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

type fakeProber struct {
	found ng.Probe
	err   error
}

func (f fakeProber) Probe(context.Context) (ng.Probe, error) {
	return f.found, f.err
}

// fakeHarness takes a token that starts with "tok-".
// It has the one provider "acme" unless providers says otherwise.
type fakeHarness struct {
	id        string
	providers []string
}

func (f *fakeHarness) ID() string   { return f.id }
func (f *fakeHarness) Name() string { return "Harness " + f.id }

func (f *fakeHarness) Providers() []ng.Provider {
	return fakeProviders(f.providers)
}

func fakeProviders(ids []string) []ng.Provider {
	if ids == nil {
		ids = []string{"acme"}
	}
	var providers []ng.Provider
	for _, id := range ids {
		providers = append(providers, ng.Provider{
			ID: id, Directions: "Make a " + id + " token.\n", Credential: "a fake token", Prefix: "tok-",
		})
	}
	return providers
}

// fakeAsker picks the provider at provider, returns each error in rejected, gives each token in refused and then token, and records what it was told.
type fakeAsker struct {
	provider  int
	token     string
	refused   []string
	rejected  []error
	tokenErr  error
	providers []string
	asked     []TokenRequest
}

func (f *fakeAsker) PickProvider(_ context.Context, q ProviderQuestion) (int, error) {
	f.providers = q.Providers
	return f.provider, nil
}

func (f *fakeAsker) AskToken(_ context.Context, req TokenRequest) (ng.Secret, error) {
	f.asked = append(f.asked, req)
	if f.tokenErr != nil {
		return ng.Secret{}, f.tokenErr
	}
	if len(f.rejected) > 0 {
		err := f.rejected[0]
		f.rejected = f.rejected[1:]
		return ng.Secret{}, err
	}
	if len(f.refused) > 0 {
		token := f.refused[0]
		f.refused = f.refused[1:]
		return ng.NewSecret(token), nil
	}
	return ng.NewSecret(f.token), nil
}

// started returns the provider of each login started for the named harness.
func (f *fakeAsker) started(harness string) []string {
	var providers []string
	for _, req := range f.asked {
		if req.Harness == harness && req.Problem == "" {
			providers = append(providers, req.Provider)
		}
	}
	return providers
}

func working() fakeProber {
	return fakeProber{found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
}

// readyMac is a Mac whose programs work and whose Keychain holds a good login for the harness "one".
// Whether the config file is there, and what it adds, is up to config.
func readyMac(config *setuptest.Config) Setup {
	return Setup{
		Docker: working(), Tmux: working(), GitHub: working(), Config: config,
		Keychain:  &setuptest.Keychain{Stored: map[string]string{"one.acme": "tok-good"}},
		Harnesses: []ng.Harness{&fakeHarness{id: "one"}, &fakeHarness{id: "two"}},
	}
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
	left := ng.OpenChecks(result.Checks)
	if !slices.Equal(states(left), want) {
		t.Fatalf("left open %v, want %v", states(left), want)
	}
	return left
}

func TestSetup_WritesTheDefaultConfigWhenNoneExists(t *testing.T) {
	config := &setuptest.Config{}

	result, err := readyMac(config).Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if config.Writes != 1 {
		t.Errorf("wrote the config %d times, want 1", config.Writes)
	}
	if want := []ng.SetupAction{ng.WriteDefaultConfig}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config ok", "Harnesses missing"}; !slices.Equal(states(result.Checks), want) {
		t.Errorf("checks %v, want %v", states(result.Checks), want)
	}
	if result.Checks[3].Wrote == "" {
		t.Error("the Config check does not say it was written")
	}
	open(t, result)
}

func TestSetup_SecondRunPlansNothing(t *testing.T) {
	config := &setuptest.Config{}
	setup := readyMac(config)
	if _, err := setup.Run(t.Context(), Input{}); err != nil {
		t.Fatalf("first Run: %v", err)
	}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if len(result.Applied) != 0 || config.Writes != 1 {
		t.Errorf("second run applied %v and the config was written %d times, want nothing new", result.Applied, config.Writes)
	}
}

func TestSetup_CheckChangesNothing(t *testing.T) {
	config := &setuptest.Config{}

	result, err := readyMac(config).Run(t.Context(), Input{Check: true})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if config.Writes != 0 || len(result.Applied) != 0 {
		t.Errorf("check wrote the config %d times and applied %v, want nothing", config.Writes, result.Applied)
	}
	open(t, result, "Config missing")
}

func TestSetup_ConfigWrittenByAnotherRunIsNotClaimed(t *testing.T) {
	config := &setuptest.Config{AppearsBeforeWrite: true}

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
	config := &setuptest.Config{}
	setup := readyMac(config)
	setup.Docker = fakeProber{found: ng.Probe{State: ng.ProbeBroken, Saw: "Cannot connect"}}
	setup.Tmux = fakeProber{}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Docker broken", "tmux missing")
	if config.Writes != 1 {
		t.Errorf("wrote the config %d times, want 1", config.Writes)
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
			setup := readyMac(&setuptest.Config{Exists: true, Harnesses: []string{"one"}})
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
		config *setuptest.Config
	}{
		{name: "it cannot be looked for", config: &setuptest.Config{FindErr: failure}},
		{name: "it cannot be written", config: &setuptest.Config{WriteErr: failure}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setup := readyMac(tt.config)
			setup.Tmux = fakeProber{}

			result, err := setup.Run(t.Context(), Input{})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			left := open(t, result, "tmux missing", "Config broken", "Harnesses broken")
			if got := left[1].Diagnostic; got.Reason != ng.ReasonUnusable {
				t.Errorf("reason = %s, want %s", got.Reason, ng.ReasonUnusable)
			}
			if tt.config.Writes != 0 || len(result.Applied) != 0 {
				t.Errorf("wrote the config %d times and applied %v, want nothing", tt.config.Writes, result.Applied)
			}
		})
	}
}

func TestSetup_CancelledRunIsAnErrorNotAnOpenCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Docker = fakeProber{err: fmt.Errorf("probe docker: %w", context.Canceled)}

	_, err := setup.Run(ctx, Input{Check: true})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
}

func TestSetup_NoHarnessLeavesNothingOpenAndSetupAddsNone(t *testing.T) {
	config := &setuptest.Config{Exists: true}
	keychain := &setuptest.Keychain{Stored: map[string]string{}}
	setup := readyMac(config)
	setup.Keychain = keychain

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result)
	if len(config.Harnesses) != 0 || len(keychain.Stored) != 0 {
		t.Errorf("config adds %v and the Keychain holds %v, want both left as they were", config.Harnesses, keychain.Stored)
	}
}

func TestSetup_KeychainThatCannotBeReadIsReportedOnTheHarness(t *testing.T) {
	setup := readyMac(&setuptest.Config{Exists: true, Harnesses: []string{"one"}})
	setup.Keychain = &setuptest.Keychain{GetErr: errors.New("keychain: read one.acme: user interaction is not allowed")}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := result.Checks[4]; got.Diagnostic.Detail != "keychain: read one.acme: user interaction is not allowed" {
		t.Errorf("harness check = %+v, want the Keychain's error as its detail", got)
	}
}

func TestSetup_HarnessListedTwiceIsOneCheck(t *testing.T) {
	setup := readyMac(&setuptest.Config{Exists: true, Harnesses: []string{"one", "two", "one"}})
	setup.Keychain = &setuptest.Keychain{Stored: map[string]string{"two.acme": "tok-good"}}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config ok", "Harness one missing", "Harness two ok"}; !slices.Equal(states(result.Checks), want) {
		t.Errorf("checks %v, want %v", states(result.Checks), want)
	}
}
