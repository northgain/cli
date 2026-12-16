package setup

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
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
	// harnesses is what the file adds; a file setup writes adds none.
	harnesses []string
	// appearsBeforeWrite stands for another run writing the file after the snapshot.
	appearsBeforeWrite bool
	writes             int
	findErr            error
	writeErr           error
	addErr             error
}

func (f *fakeConfig) Find(context.Context) (ng.ConfigFile, error) {
	return ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.exists, Harnesses: f.harnesses}, f.findErr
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

func (f *fakeConfig) AddHarness(_ context.Context, id string) error {
	if f.addErr != nil {
		return f.addErr
	}
	f.harnesses = append(f.harnesses, id)
	return nil
}

type fakeKeychain struct {
	stored map[string]string
	getErr error
	// getErrFor, when above zero, is how many reads fail with getErr before the Keychain answers.
	getErrFor int
	setErr    error
	// hasErr is returned by Has, and deleteErr by Delete of the account failDelete. missOnDelete makes Delete find nothing, as when another process removed it first.
	hasErr       error
	deleteErr    error
	failDelete   string
	missOnDelete bool
	gets         int
}

func (f *fakeKeychain) Has(_ context.Context, account string) (bool, error) {
	_, ok := f.stored[account]
	return ok, f.hasErr
}

func (f *fakeKeychain) Delete(_ context.Context, account string) (bool, error) {
	if account == f.failDelete {
		return false, f.deleteErr
	}
	if f.missOnDelete {
		return false, nil
	}
	_, ok := f.stored[account]
	delete(f.stored, account)
	return ok, nil
}

func (f *fakeKeychain) Get(_ context.Context, account string) (ng.Secret, bool, error) {
	f.gets++
	err := f.getErr
	if f.getErrFor > 0 && f.gets > f.getErrFor {
		err = nil
	}
	value, ok := f.stored[account]
	return ng.NewSecret(value), ok, err
}

func (f *fakeKeychain) Set(_ context.Context, account string, secret ng.Secret) error {
	if f.setErr != nil {
		return f.setErr
	}
	if f.stored == nil {
		f.stored = map[string]string{}
	}
	f.stored[account] = secret.Reveal()
	return nil
}

// fakeHarness takes a token that starts with "tok-".
// It has the one provider "acme" unless providers says otherwise.
type fakeHarness struct {
	id        string
	providers []string
	// err is what Directions returns, so a login fails before it asks.
	err error
}

func (f *fakeHarness) ID() string   { return f.id }
func (f *fakeHarness) Name() string { return "Harness " + f.id }

func (f *fakeHarness) Providers() []string {
	if f.providers == nil {
		return []string{"acme"}
	}
	return f.providers
}

func (f *fakeHarness) Directions(provider string) (string, error) {
	return "Make a " + provider + " token.\n", f.err
}

func (f *fakeHarness) CheckCredential(_ string, credential ng.Secret) error {
	if !strings.HasPrefix(credential.Reveal(), "tok-") {
		return errors.New("the token does not start with tok-")
	}
	return nil
}

// fakeAsker picks the harness at pick and the provider at provider, returns each error in rejected, gives each token in refused and then token, and records what it was told.
type fakeAsker struct {
	pick      int
	provider  int
	token     string
	refused   []string
	rejected  []error
	pickErr   error
	tokenErr  error
	shown     [][]ng.Check
	names     []string
	providers []string
	asked     []TokenRequest
}

func (f *fakeAsker) ShowFound(checks []ng.Check) error {
	f.shown = append(f.shown, checks)
	return nil
}

func (f *fakeAsker) PickHarness(_ context.Context, names []string) (int, error) {
	f.names = names
	return f.pick, f.pickErr
}

func (f *fakeAsker) PickProvider(_ context.Context, _ string, providers []string) (int, error) {
	f.providers = providers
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
func readyMac(config *fakeConfig) Setup {
	return Setup{
		Docker: working(), Tmux: working(), GitHub: working(), Config: config,
		Keychain:  &fakeKeychain{stored: map[string]string{"one.acme": "tok-good"}},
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
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config ok", "Harnesses missing"}; !slices.Equal(states(result.Found), want) {
		t.Errorf("found %v, want %v", states(result.Found), want)
	}
	// With no one to ask, the harness is left to add.
	open(t, result, "Harnesses missing")
}

func TestSetup_ShowsTheChecklistAfterWritingTheConfig(t *testing.T) {
	ask := &fakeAsker{token: "tok-abc"}

	if _, err := readyMac(&fakeConfig{}).Run(t.Context(), Input{Ask: ask}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(ask.shown) != 1 || ask.shown[0][3].State != ng.CheckOK || ask.shown[0][3].Wrote == "" {
		t.Errorf("shown %+v, want one checklist whose Config check is ok and says it was written", ask.shown)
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
	open(t, result, "Config missing", "Harnesses missing")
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
	open(t, result, "Harnesses missing")
}

func TestSetup_ReportsEveryOpenProgramAndStillWritesTheConfig(t *testing.T) {
	config := &fakeConfig{}
	setup := readyMac(config)
	setup.Docker = fakeProber{found: ng.Probe{State: ng.ProbeBroken, Saw: "Cannot connect"}}
	setup.Tmux = fakeProber{}

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Docker broken", "tmux missing", "Harnesses missing")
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
			setup := readyMac(&fakeConfig{exists: true, harnesses: []string{"one"}})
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
			left := open(t, result, "tmux missing", "Config broken", "Harnesses broken")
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

func TestSetup_AsksForAHarnessLogsInAndKeepsBoth(t *testing.T) {
	config := &fakeConfig{}
	setup := readyMac(config)
	keychain := &fakeKeychain{}
	setup.Keychain = keychain
	ask := &fakeAsker{pick: 1, token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result)
	if want := []ng.SetupAction{ng.WriteDefaultConfig, ng.Login, ng.AddHarness}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	if !slices.Equal(config.harnesses, []string{"two"}) || keychain.stored["two.acme"] != "tok-abc" {
		t.Errorf("config adds %v and the Keychain holds %v, want two and its login", config.harnesses, keychain.stored)
	}
	if len(ask.shown) != 1 || !reflect.DeepEqual(ask.shown[0], result.Found) {
		t.Errorf("shown %v, want the checklist as found, once, before asking", ask.shown)
	}
	if want := []string{"Harness one", "Harness two"}; !slices.Equal(ask.names, want) {
		t.Errorf("offered %v, want %v", ask.names, want)
	}
	if !slices.Equal(ask.started("Harness two"), []string{"acme"}) || len(ask.asked) != 1 {
		t.Errorf("asked for %+v, want one token, for Harness two", ask.asked)
	}
	if ask.providers != nil {
		t.Errorf("asked for a provider among %v, want no question for a harness with one", ask.providers)
	}
}

func TestSetup_SecondRunAfterLoginPlansNothingAndAsksNothing(t *testing.T) {
	setup := readyMac(&fakeConfig{})
	setup.Keychain = &fakeKeychain{}
	ask := &fakeAsker{token: "tok-abc"}
	if _, err := setup.Run(t.Context(), Input{Ask: ask}); err != nil {
		t.Fatalf("first Run: %v", err)
	}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if len(result.Applied) != 0 || len(ask.shown) != 1 || len(ask.asked) != 1 {
		t.Errorf("second run applied %v, showed %d checklists and logged in %d times, want nothing new", result.Applied, len(ask.shown), len(ask.asked))
	}
	open(t, result)
}

func TestSetup_LogsInAgainWithoutAskingForTheHarness(t *testing.T) {
	tests := []struct {
		name   string
		stored map[string]string
	}{
		{name: "no login is stored", stored: map[string]string{}},
		{name: "the stored login is malformed", stored: map[string]string{"one.acme": "not-a-token"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &fakeConfig{exists: true, harnesses: []string{"one"}}
			setup := readyMac(config)
			keychain := &fakeKeychain{stored: tt.stored}
			setup.Keychain = keychain
			ask := &fakeAsker{token: "tok-abc"}

			result, err := setup.Run(t.Context(), Input{Ask: ask})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			open(t, result)
			if want := []ng.SetupAction{ng.Login}; !slices.Equal(result.Applied, want) {
				t.Errorf("applied %v, want %v", result.Applied, want)
			}
			if ask.names != nil || !slices.Equal(config.harnesses, []string{"one"}) || keychain.stored["one.acme"] != "tok-abc" {
				t.Errorf("offered %v, config adds %v, Keychain holds %v, want no question and a new login for one", ask.names, config.harnesses, keychain.stored)
			}
		})
	}
}

func TestSetup_NoOneToAskLeavesTheHarnessOpenAndChangesNothing(t *testing.T) {
	config := &fakeConfig{exists: true}
	setup := readyMac(config)
	keychain := &fakeKeychain{}
	setup.Keychain = keychain

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Harnesses missing")
	if len(result.Applied) != 0 || config.harnesses != nil || len(keychain.stored) != 0 {
		t.Errorf("applied %v, config adds %v, Keychain holds %v, want nothing changed", result.Applied, config.harnesses, keychain.stored)
	}
}

func TestSetup_CheckAsksNothing(t *testing.T) {
	ask := &fakeAsker{}

	result, err := readyMac(&fakeConfig{exists: true}).Run(t.Context(), Input{Check: true, Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Harnesses missing")
	if len(ask.shown) != 0 || ask.names != nil || len(ask.asked) != 0 {
		t.Errorf("check showed %d checklists, offered %v and logged in to %v, want nothing", len(ask.shown), ask.names, ask.asked)
	}
}

func TestSetup_GivingUpAtAPromptChangesNothing(t *testing.T) {
	tests := []struct {
		name string
		ask  *fakeAsker
	}{
		{name: "at the harness question", ask: &fakeAsker{pickErr: context.Canceled}},
		{name: "at the token prompt", ask: &fakeAsker{tokenErr: context.Canceled}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &fakeConfig{exists: true}
			setup := readyMac(config)
			keychain := &fakeKeychain{}
			setup.Keychain = keychain

			_, err := setup.Run(t.Context(), Input{Ask: tt.ask})

			if !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
			if config.harnesses != nil || len(keychain.stored) != 0 {
				t.Errorf("config adds %v and the Keychain holds %v, want both left as they were", config.harnesses, keychain.stored)
			}
		})
	}
}

func TestSetup_LoginThatFailsIsAnOpenCheckThatSaysWhy(t *testing.T) {
	tests := []struct {
		name       string
		harness    fakeHarness
		keychain   fakeKeychain
		config     fakeConfig
		wantDetail string
	}{
		{
			name:       "the harness has no directions",
			harness:    fakeHarness{id: "one", err: errors.New("Harness one has no provider \"acme\"")},
			wantDetail: "log in: Harness one has no provider \"acme\"",
		},
		{
			name:       "the Keychain cannot store it",
			harness:    fakeHarness{id: "one"},
			keychain:   fakeKeychain{setErr: errors.New("keychain: store one.acme: locked")},
			wantDetail: "log in: keychain: store one.acme: locked",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &tt.config
			config.exists = true
			setup := readyMac(config)
			setup.Keychain = &tt.keychain
			setup.Harnesses = []ng.Harness{&tt.harness}

			result, err := setup.Run(t.Context(), Input{Ask: &fakeAsker{token: "tok-abc"}})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			left := open(t, result, "Harness one missing")
			if got := left[0].Diagnostic; got.Summary != "Harness one login failed" || got.Detail != tt.wantDetail {
				t.Errorf("diagnostic = %+v, want the summary %q and the detail %q", got, "Harness one login failed", tt.wantDetail)
			}
			if _, stored := tt.keychain.stored["one.acme"]; stored || config.harnesses != nil || len(result.Applied) != 0 {
				t.Errorf("Keychain holds %v, config adds %v, applied %v, want the harness still not added", tt.keychain.stored, config.harnesses, result.Applied)
			}
		})
	}
}

func TestSetup_HarnessTheConfigCannotTakeKeepsItsLoginForTheNextRun(t *testing.T) {
	config := &fakeConfig{exists: true, addErr: errors.New("config.toml: read-only")}
	setup := readyMac(config)
	keychain := &fakeKeychain{}
	setup.Keychain = keychain
	harness := &fakeHarness{id: "one"}
	setup.Harnesses = []ng.Harness{harness}

	result, err := setup.Run(t.Context(), Input{Ask: &fakeAsker{token: "tok-abc"}})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	left := open(t, result, "Harness one missing")
	if got := left[0].Diagnostic; got.Summary != "Harness one is logged in but could not be added" || got.Detail != "add a harness: config.toml: read-only" || got.Fix != "" {
		t.Errorf("diagnostic = %+v, want it to say the login is kept and why the harness was not added", got)
	}
	if want := []ng.SetupAction{ng.Login}; !slices.Equal(result.Applied, want) || keychain.stored["one.acme"] != "tok-abc" {
		t.Errorf("applied %v and the Keychain holds %v, want the login stored and claimed", result.Applied, keychain.stored)
	}

	config.addErr = nil
	again := &fakeAsker{token: "tok-abc"}
	result, err = setup.Run(t.Context(), Input{Ask: again})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	open(t, result)
	if want := []ng.SetupAction{ng.AddHarness}; !slices.Equal(result.Applied, want) || len(again.asked) != 0 {
		t.Errorf("second run applied %v and asked for %d tokens, want only the harness added", result.Applied, len(again.asked))
	}
}

func TestSetup_KeychainThatCannotBeReadIsABrokenCheckAndNoLogin(t *testing.T) {
	setup := readyMac(&fakeConfig{exists: true, harnesses: []string{"one"}})
	setup.Keychain = &fakeKeychain{getErr: errors.New("keychain: read one.acme: user interaction is not allowed")}
	ask := &fakeAsker{token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	left := open(t, result, "Harness one broken")
	if got := left[0].Diagnostic; got.Reason != ng.ReasonCheckFailed {
		t.Errorf("reason = %s, want %s", got.Reason, ng.ReasonCheckFailed)
	}
	if len(ask.asked) != 0 {
		t.Errorf("logged in to %v, want no login while the Keychain cannot be read", ask.asked)
	}
}

func TestSetup_PickedHarnessWhoseLoginCannotBeCheckedIsNotAdded(t *testing.T) {
	config := &fakeConfig{}
	setup := readyMac(config)
	keychain := &fakeKeychain{getErr: errors.New("keychain: read two.acme: the Keychain may be locked")}
	setup.Keychain = keychain
	ask := &fakeAsker{pick: 1, token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	left := open(t, result, "Harness two broken")
	want := "Harness two was not added, because ng could not check its login"
	if got := left[0].Diagnostic; got.Reason != ng.ReasonCheckFailed || got.Summary != want {
		t.Errorf("diagnostic = %s %q, want %s %q", got.Reason, got.Summary, ng.ReasonCheckFailed, want)
	}
	if len(config.harnesses) != 0 || len(ask.asked) != 0 {
		t.Errorf("config adds %v and logged in to %v, want neither while the login cannot be checked", config.harnesses, ask.asked)
	}
	if want := []ng.SetupAction{ng.WriteDefaultConfig}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	if keychain.gets != 1 {
		t.Errorf("the Keychain was asked %d times, want once, so a waiting dialog costs one timeout", keychain.gets)
	}
}

func TestSetup_PickedHarnessWhoseLoginCannotBeCheckedIsNotShownReadyWhenTheKeychainLaterAnswers(t *testing.T) {
	config := &fakeConfig{}
	setup := readyMac(config)
	setup.Keychain = &fakeKeychain{stored: map[string]string{"two.acme": "tok-good"}, getErr: errors.New("keychain: read two.acme: the Keychain may be locked"), getErrFor: 1}
	ask := &fakeAsker{pick: 1, token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Harness two broken")
	if len(config.harnesses) != 0 {
		t.Errorf("config adds %v, want nothing added", config.harnesses)
	}
}

func TestSetup_PickedHarnessWithOneGoodLoginIsAddedWhenAnotherCannotBeChecked(t *testing.T) {
	config := &fakeConfig{}
	setup := readyMac(config)
	setup.Harnesses = []ng.Harness{&fakeHarness{id: "one"}, &fakeHarness{id: "many", providers: []string{"acme", "zeta"}}}
	setup.Keychain = &fakeKeychain{stored: map[string]string{"many.zeta": "tok-good"}, getErr: errors.New("keychain: locked"), getErrFor: 1}
	ask := &fakeAsker{pick: 1, token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result)
	if !slices.Equal(config.harnesses, []string{"many"}) || len(ask.asked) != 0 {
		t.Errorf("config adds %v and logged in to %v, want many added with no login", config.harnesses, ask.asked)
	}
}

func TestSetup_AsksWhichProviderWhenAHarnessHasSeveral(t *testing.T) {
	setup := readyMac(&fakeConfig{exists: true})
	keychain := &fakeKeychain{}
	setup.Keychain = keychain
	harness := &fakeHarness{id: "many", providers: []string{"acme", "zeta"}}
	setup.Harnesses = []ng.Harness{harness}
	ask := &fakeAsker{provider: 1, token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result)
	if !slices.Equal(ask.providers, []string{"acme", "zeta"}) || !slices.Equal(ask.started("Harness many"), []string{"zeta"}) {
		t.Errorf("offered %v and logged in to %v, want acme and zeta offered and zeta logged in", ask.providers, ask.started("Harness many"))
	}
	if keychain.stored["many.zeta"] != "tok-abc" {
		t.Errorf("the Keychain holds %v, want the login under many.zeta", keychain.stored)
	}
}

func TestSetup_HarnessListedTwiceIsOneHarnessWithOneLogin(t *testing.T) {
	setup := readyMac(&fakeConfig{exists: true, harnesses: []string{"one", "two", "one"}})
	setup.Keychain = &fakeKeychain{stored: map[string]string{"two.acme": "tok-good"}}
	setup.Harnesses = []ng.Harness{&fakeHarness{id: "one"}, &fakeHarness{id: "two"}}
	ask := &fakeAsker{token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := ask.started("Harness one"); len(got) != 1 {
		t.Errorf("logged in to one %d times, want once", len(got))
	}
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config ok", "Harness one ok", "Harness two ok"}; !slices.Equal(states(result.Left), want) {
		t.Errorf("left %v, want %v", states(result.Left), want)
	}
}

func TestSetup_LogsInToEachAddedHarnessThatNeedsIt(t *testing.T) {
	config := &fakeConfig{exists: true, harnesses: []string{"one", "two", "three"}}
	setup := readyMac(config)
	keychain := &fakeKeychain{stored: map[string]string{"two.acme": "tok-good"}}
	setup.Keychain = keychain
	setup.Harnesses = []ng.Harness{&fakeHarness{id: "one"}, &fakeHarness{id: "two"}, &fakeHarness{id: "three", err: errors.New("three is down")}}
	ask := &fakeAsker{token: "tok-abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Harness three missing")
	if len(ask.started("Harness one")) != 1 || len(ask.started("Harness two")) != 0 || keychain.stored["one.acme"] != "tok-abc" {
		t.Errorf("asked for %+v, Keychain holds %v, want one logged in and two left alone", ask.asked, keychain.stored)
	}
	if want := []ng.SetupAction{ng.Login}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
}
