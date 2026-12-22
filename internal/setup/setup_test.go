package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup/setuptest"
)

// fakeAsker answers every question setup asks. It picks the provider at provider, returns each error in rejected,
// gives each token in refused and then token, answers yes to a confirmation when yes is set, and records what it was asked.
type fakeAsker struct {
	provider   int
	token      string
	refused    []string
	rejected   []error
	tokenErr   error
	yes        bool
	confirmErr error
	picked     *ProviderQuestion
	asked      []TokenRequest
	confirmed  string
	removal    *RemoveQuestion
}

func (f *fakeAsker) PickProvider(_ context.Context, q ProviderQuestion) (int, error) {
	f.picked = &q
	return f.provider, nil
}

func (f *fakeAsker) ConfirmLogout(_ context.Context, _ string, provider string) (bool, error) {
	f.confirmed = provider
	return f.yes, f.confirmErr
}

func (f *fakeAsker) ConfirmRemove(_ context.Context, question RemoveQuestion) (bool, error) {
	f.removal = &question
	return f.yes, f.confirmErr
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

// removalAsked is the removal question the asker was asked, and fails the test when there was none.
func (f *fakeAsker) removalAsked(t *testing.T) RemoveQuestion {
	t.Helper()
	if f.removal == nil {
		t.Fatal("the removal was never confirmed")
	}
	return *f.removal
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

func working() setuptest.Prober {
	return setuptest.Prober{Found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
}

// newMac is a Mac where ng has the harness "one", "many", with acme and zeta, and "two".
// config is its config.toml, and the Keychain holds a login for each account in stored, as "harness.provider".
func newMac(config setuptest.Config, stored ...string) mac {
	harnesses := map[string]*ngtest.Harness{
		"one":  {HarnessID: "one"},
		"many": {HarnessID: "many", ProviderIDs: []string{"acme", "zeta"}},
		"two":  {HarnessID: "two"},
	}
	keychain := &setuptest.Keychain{Stored: map[string]string{}}
	for _, account := range stored {
		keychain.Stored[account] = "tok-old"
	}
	return mac{
		machine:   Machine{Config: &config, Keychain: keychain, Harnesses: []ng.Harness{harnesses["one"], harnesses["many"], harnesses["two"]}},
		keychain:  keychain,
		config:    &config,
		harnesses: harnesses,
	}
}

// mac is a Mac newMac made, and the fakes in it a test looks at.
type mac struct {
	machine   Machine
	keychain  *setuptest.Keychain
	config    *setuptest.Config
	harnesses map[string]*ngtest.Harness
}

// readyMac is a Mac whose programs work and whose Keychain holds a good login for the harness "one".
// Whether the config file is there, and what it adds, is up to config.
func readyMac(config *setuptest.Config) Setup {
	return Setup{
		Docker: working(), Tmux: working(), GitHub: working(), Config: config, Kinds: &setuptest.Shipped{},
		Keychain:  &setuptest.Keychain{Stored: map[string]string{"one.acme": "tok-good"}},
		Harnesses: []ng.Harness{&ngtest.Harness{HarnessID: "one"}, &ngtest.Harness{HarnessID: "two"}},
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
	setup.Docker = setuptest.Prober{Found: ng.Probe{State: ng.ProbeBroken, Saw: "Cannot connect"}}
	setup.Tmux = setuptest.Prober{}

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
			setup.Docker = setuptest.Prober{Err: tt.err}
			setup.Tmux = setuptest.Prober{}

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
			setup.Tmux = setuptest.Prober{}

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
	setup.Docker = setuptest.Prober{Err: fmt.Errorf("probe docker: %w", context.Canceled)}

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
	setup := readyMac(&setuptest.Config{Exists: true, Harnesses: []string{"one", "two", "one"}, DefaultHarness: "two"})
	setup.Keychain = &setuptest.Keychain{Stored: map[string]string{"two.acme": "tok-good"}}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config ok", "Harness one missing", "Harness two ok", "Default ok"}; !slices.Equal(states(result.Checks), want) {
		t.Errorf("checks %v, want %v", states(result.Checks), want)
	}
}

// kindFiles is the worker's two files, each in the state given.
func kindFiles(agent, prompt ng.ShippedState) *setuptest.Shipped {
	return &setuptest.Shipped{Files: []ng.ShippedFile{
		{Name: "worker/agent.toml", Path: "/home/dev/.config/ng/agents/worker/agent.toml", State: agent},
		{Name: "worker/prompt.md", Path: "/home/dev/.config/ng/agents/worker/prompt.md", State: prompt},
	}}
}

func TestSetup_WritesMissingKindFilesAndUpdatesOutdatedOnes(t *testing.T) {
	kinds := kindFiles(ng.ShippedMissing, ng.ShippedOutdated)
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Kinds = kinds

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []ng.SetupAction{ng.WriteKindFile, ng.UpdateKindFile}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config ok", "worker/agent.toml ok", "worker/prompt.md ok", "Harnesses missing"}; !slices.Equal(states(result.Checks), want) {
		t.Errorf("checks %v, want %v", states(result.Checks), want)
	}
	if wrote, updated := result.Checks[4].Wrote, result.Checks[5].Updated; wrote != kinds.Files[0].Path || updated != kinds.Files[1].Path {
		t.Errorf("the checks say wrote %q and updated %q, want each file's path", wrote, updated)
	}
}

func TestSetup_RemovesAKindFileNgNoLongerShipsThatWasNeverEdited(t *testing.T) {
	kinds := kindFiles(ng.ShippedCurrent, ng.ShippedOutdated)
	kinds.Files[1].Retired = true
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Kinds = kinds

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []ng.SetupAction{ng.RemoveKindFile}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	if got := result.Checks[5]; got.Name != "worker/prompt.md" || got.State != ng.CheckOK || got.Removed != kinds.Files[1].Path {
		t.Errorf("the prompt's check is %+v, want it ok and saying it was removed", got)
	}

	again, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config ok", "worker/agent.toml ok", "Harnesses missing"}
	if len(again.Applied) != 0 || kinds.Applies != 1 || !slices.Equal(states(again.Checks), want) {
		t.Errorf("second run applied %v, wrote %d times, checks %v, want nothing new and no check of the prompt", again.Applied, kinds.Applies, states(again.Checks))
	}
}

func TestSetup_SecondRunPlansNothingForKindFiles(t *testing.T) {
	kinds := kindFiles(ng.ShippedMissing, ng.ShippedOutdated)
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Kinds = kinds
	if _, err := setup.Run(t.Context(), Input{}); err != nil {
		t.Fatalf("first Run: %v", err)
	}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if len(result.Applied) != 0 || kinds.Applies != 2 {
		t.Errorf("second run applied %v and kind files were written %d times, want nothing new", result.Applied, kinds.Applies)
	}
	if got := result.Checks[4]; got.Wrote != "" {
		t.Errorf("the second run says it wrote %q, want nothing", got.Wrote)
	}
}

func TestSetup_CheckLeavesKindFilesAsTheyAreAndReportsThem(t *testing.T) {
	kinds := kindFiles(ng.ShippedMissing, ng.ShippedOutdated)
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Kinds = kinds

	result, err := setup.Run(t.Context(), Input{Check: true})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if kinds.Applies != 0 || len(result.Applied) != 0 {
		t.Errorf("a check wrote %d kind files and applied %v, want nothing", kinds.Applies, result.Applied)
	}
	open(t, result, "worker/agent.toml missing", "worker/prompt.md outdated")
}

func TestSetup_LeavesAnEditedKindFileAlone(t *testing.T) {
	kinds := kindFiles(ng.ShippedCurrent, ng.ShippedEdited)
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Kinds = kinds

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if kinds.Applies != 0 || len(result.Applied) != 0 {
		t.Errorf("wrote %d kind files and applied %v, want nothing", kinds.Applies, result.Applied)
	}
	open(t, result)
}

func TestSetup_AKindFileThatCannotBeWrittenIsItsCheckAndTheRestIsStillDone(t *testing.T) {
	kinds := kindFiles(ng.ShippedMissing, ng.ShippedMissing)
	kinds.FailApply, kinds.ApplyErr = "worker/agent.toml", errors.New("permission denied")
	setup := readyMac(&setuptest.Config{})
	setup.Kinds = kinds

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []ng.SetupAction{ng.WriteDefaultConfig, ng.WriteKindFile}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	left := open(t, result, "worker/agent.toml broken")
	if got := left[0].Diagnostic.Detail; got != "apply: permission denied" {
		t.Errorf("detail = %q, want the reason the write failed", got)
	}
}

func TestSetup_KindFilesThatCannotBeLookedForAreOneCheck(t *testing.T) {
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Kinds = &setuptest.Shipped{FindErr: errors.New("the home directory is not known")}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	left := open(t, result, "Agents broken")
	if got := left[0].Diagnostic.Detail; got != "the home directory is not known" {
		t.Errorf("detail = %q, want why ng could not look", got)
	}
}

func TestSetup_SaysWhatItAppliedWhenTheSecondLookFails(t *testing.T) {
	kinds := kindFiles(ng.ShippedCurrent, ng.ShippedOutdated)
	kinds.FindErr, kinds.FindErrAfter = errors.New("permission denied"), 1
	setup := readyMac(&setuptest.Config{Exists: true})
	setup.Kinds = kinds

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []ng.SetupAction{ng.UpdateKindFile}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	open(t, result, "Agents broken")
}

func TestReadConfig(t *testing.T) {
	broken := errors.New("config.toml: line 3: expected a value")
	tests := []struct {
		name   string
		config setuptest.Config
		want   func(error) bool
	}{
		{name: "a file that is there is read", config: setuptest.Config{Exists: true}, want: func(err error) bool { return err == nil }},
		{name: "a missing file says to run ng setup", want: func(err error) bool {
			return err != nil && err.Error() == "/home/dev/.config/ng/config.toml does not exist: run ng setup"
		}},
		{name: "a file that cannot be read says why", config: setuptest.Config{Exists: true, FindErr: broken}, want: func(err error) bool {
			return errors.Is(err, broken)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := readConfig(t.Context(), &tt.config)

			if !tt.want(err) {
				t.Errorf("err = %v", err)
			}
		})
	}
}
