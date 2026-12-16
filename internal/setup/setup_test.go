package setup

import (
	"context"
	"errors"
	"fmt"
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
	// harness is what the file picks; a file setup writes picks none.
	harness string
	// appearsBeforeWrite stands for another run writing the file after the snapshot.
	appearsBeforeWrite bool
	writes             int
	findErr            error
	writeErr           error
	setErr             error
}

func (f *fakeConfig) Find(context.Context) (ng.ConfigFile, error) {
	return ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: f.exists, Harness: f.harness}, f.findErr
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

func (f *fakeConfig) SetHarness(_ context.Context, id string) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.harness = id
	return nil
}

type fakeKeychain struct {
	stored map[string]string
	getErr error
	setErr error
}

func (f *fakeKeychain) Get(_ context.Context, account string) (ng.Secret, bool, error) {
	value, ok := f.stored[account]
	return ng.NewSecret(value), ok, f.getErr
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

// fakeHarness signs in by asking for a code once, and hands back "tok-" and the code, or credential when it is set.
type fakeHarness struct {
	id         string
	credential string
	err        error
}

func (f *fakeHarness) ID() string   { return f.id }
func (f *fakeHarness) Name() string { return "Harness " + f.id }

func (f *fakeHarness) SignIn(ctx context.Context, ask ng.CodeAsker) (ng.Secret, error) {
	if f.err != nil {
		return ng.Secret{}, f.err
	}
	code, err := ask.AskCode(ctx, ng.CodeRequest{URL: "https://example.com/" + f.id})
	if err != nil {
		return ng.Secret{}, fmt.Errorf("sign in: %w", err)
	}
	if f.credential != "" {
		return ng.NewSecret(f.credential), nil
	}
	return ng.NewSecret("tok-" + code.Reveal()), nil
}

func (f *fakeHarness) CheckCredential(credential ng.Secret) error {
	if !strings.HasPrefix(credential.Reveal(), "tok-") {
		return errors.New("the token does not start with tok-")
	}
	return nil
}

// fakeAsker picks the harness at pick and answers every code with code, and records what it was told.
type fakeAsker struct {
	pick      int
	code      string
	pickErr   error
	codeErr   error
	shown     [][]ng.Check
	names     []string
	signingIn []string
}

func (f *fakeAsker) ShowFound(checks []ng.Check) error {
	f.shown = append(f.shown, checks)
	return nil
}

func (f *fakeAsker) PickHarness(_ context.Context, names []string) (int, error) {
	f.names = names
	return f.pick, f.pickErr
}

func (f *fakeAsker) SigningIn(name string) error {
	f.signingIn = append(f.signingIn, name)
	return nil
}

func (f *fakeAsker) AskCode(context.Context, ng.CodeRequest) (ng.Secret, error) {
	return ng.NewSecret(f.code), f.codeErr
}

func working() fakeProber {
	return fakeProber{found: ng.Probe{State: ng.ProbeWorking, Saw: "1.2.3"}}
}

// readyMac is a Mac whose programs work and whose Keychain holds a good credential for the harness "one".
// Whether the config file is there, and what it picks, is up to config.
func readyMac(config *fakeConfig) Setup {
	return Setup{
		Docker: working(), Tmux: working(), GitHub: working(), Config: config,
		Keychain:  &fakeKeychain{stored: map[string]string{"one": "tok-good"}},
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
	if want := []string{"Docker ok", "tmux ok", "GitHub ok", "Config missing", "Harness missing"}; !slices.Equal(states(result.Found), want) {
		t.Errorf("found %v, want %v", states(result.Found), want)
	}
	// With no one to ask, the harness is left to pick.
	open(t, result, "Harness missing")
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
	open(t, result, "Config missing", "Harness missing")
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
	open(t, result, "Harness missing")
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
	open(t, result, "Docker broken", "tmux missing", "Harness missing")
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
			setup := readyMac(&fakeConfig{exists: true, harness: "one"})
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
			left := open(t, result, "tmux missing", "Config broken", "Harness broken")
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

func TestSetup_AsksForAHarnessSignsInAndKeepsBoth(t *testing.T) {
	config := &fakeConfig{}
	setup := readyMac(config)
	keychain := &fakeKeychain{}
	setup.Keychain = keychain
	ask := &fakeAsker{pick: 1, code: "abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result)
	if want := []ng.SetupAction{ng.WriteDefaultConfig, ng.PickHarness, ng.SignIn}; !slices.Equal(result.Applied, want) {
		t.Errorf("applied %v, want %v", result.Applied, want)
	}
	if config.harness != "two" || keychain.stored["two"] != "tok-abc" {
		t.Errorf("config picks %q and the Keychain holds %v, want two and its credential", config.harness, keychain.stored)
	}
	if len(ask.shown) != 1 || !slices.Equal(ask.shown[0], result.Found) {
		t.Errorf("shown %v, want the checklist as found, once, before asking", ask.shown)
	}
	if want := []string{"Harness one", "Harness two"}; !slices.Equal(ask.names, want) {
		t.Errorf("offered %v, want %v", ask.names, want)
	}
	if want := []string{"Harness two"}; !slices.Equal(ask.signingIn, want) {
		t.Errorf("announced sign-in to %v, want %v", ask.signingIn, want)
	}
}

func TestSetup_SecondRunAfterSignInPlansNothingAndAsksNothing(t *testing.T) {
	setup := readyMac(&fakeConfig{})
	setup.Keychain = &fakeKeychain{}
	ask := &fakeAsker{code: "abc"}
	if _, err := setup.Run(t.Context(), Input{Ask: ask}); err != nil {
		t.Fatalf("first Run: %v", err)
	}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	if len(result.Applied) != 0 || len(ask.shown) != 1 || len(ask.signingIn) != 1 {
		t.Errorf("second run applied %v, showed %d checklists and signed in %d times, want nothing new", result.Applied, len(ask.shown), len(ask.signingIn))
	}
	open(t, result)
}

func TestSetup_SignsInAgainWithoutAskingForTheHarness(t *testing.T) {
	tests := []struct {
		name   string
		stored map[string]string
	}{
		{name: "no credential is stored", stored: map[string]string{}},
		{name: "the stored credential is malformed", stored: map[string]string{"one": "not-a-token"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &fakeConfig{exists: true, harness: "one"}
			setup := readyMac(config)
			keychain := &fakeKeychain{stored: tt.stored}
			setup.Keychain = keychain
			ask := &fakeAsker{code: "abc"}

			result, err := setup.Run(t.Context(), Input{Ask: ask})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			open(t, result)
			if want := []ng.SetupAction{ng.SignIn}; !slices.Equal(result.Applied, want) {
				t.Errorf("applied %v, want %v", result.Applied, want)
			}
			if ask.names != nil || config.harness != "one" || keychain.stored["one"] != "tok-abc" {
				t.Errorf("offered %v, config picks %q, Keychain holds %v, want no question and a new credential for one", ask.names, config.harness, keychain.stored)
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
	open(t, result, "Harness missing")
	if len(result.Applied) != 0 || config.harness != "" || len(keychain.stored) != 0 {
		t.Errorf("applied %v, config picks %q, Keychain holds %v, want nothing changed", result.Applied, config.harness, keychain.stored)
	}
}

func TestSetup_CheckAsksNothing(t *testing.T) {
	ask := &fakeAsker{}

	result, err := readyMac(&fakeConfig{exists: true}).Run(t.Context(), Input{Check: true, Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	open(t, result, "Harness missing")
	if len(ask.shown) != 0 || ask.names != nil || len(ask.signingIn) != 0 {
		t.Errorf("check showed %d checklists, offered %v and signed in to %v, want nothing", len(ask.shown), ask.names, ask.signingIn)
	}
}

func TestSetup_GivingUpAtAPromptChangesNothing(t *testing.T) {
	tests := []struct {
		name string
		ask  *fakeAsker
	}{
		{name: "at the harness question", ask: &fakeAsker{pickErr: context.Canceled}},
		{name: "at the code prompt", ask: &fakeAsker{codeErr: context.Canceled}},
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
			if config.harness != "" || len(keychain.stored) != 0 {
				t.Errorf("config picks %q and the Keychain holds %v, want both left as they were", config.harness, keychain.stored)
			}
		})
	}
}

func TestSetup_SignInThatFailsIsAnOpenCheckThatSaysWhy(t *testing.T) {
	tests := []struct {
		name       string
		harness    fakeHarness
		keychain   fakeKeychain
		config     fakeConfig
		wantDetail string
		wantStored bool
	}{
		{
			name:       "the harness's sign-in fails",
			harness:    fakeHarness{id: "one", err: errors.New("sign in: run fake: not found on PATH")},
			wantDetail: "sign in: run fake: not found on PATH",
		},
		{
			name:       "the harness hands back a malformed credential",
			harness:    fakeHarness{id: "one", credential: "not-a-token"},
			wantDetail: "sign in: Harness one handed back a malformed credential: the token does not start with tok-",
		},
		{
			name:       "the Keychain cannot store it",
			harness:    fakeHarness{id: "one"},
			keychain:   fakeKeychain{setErr: errors.New("keychain: store one: locked")},
			wantDetail: "sign in: keychain: store one: locked",
		},
		{
			name:       "the config cannot pick it",
			harness:    fakeHarness{id: "one"},
			config:     fakeConfig{setErr: errors.New("config.toml: read-only")},
			wantDetail: "pick a harness: config.toml: read-only",
			wantStored: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &tt.config
			config.exists = true
			setup := readyMac(config)
			setup.Keychain = &tt.keychain
			setup.Harnesses = []ng.Harness{&tt.harness}

			result, err := setup.Run(t.Context(), Input{Ask: &fakeAsker{code: "abc"}})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			left := open(t, result, "Harness missing")
			if got := left[0].Diagnostic; got.Summary != "Harness one sign-in failed" || got.Detail != tt.wantDetail {
				t.Errorf("diagnostic = %+v, want the summary %q and the detail %q", got, "Harness one sign-in failed", tt.wantDetail)
			}
			if _, stored := tt.keychain.stored["one"]; stored != tt.wantStored || config.harness != "" || len(result.Applied) != 0 {
				t.Errorf("Keychain holds %v, config picks %q, applied %v, want the harness still unpicked", tt.keychain.stored, config.harness, result.Applied)
			}
		})
	}
}

func TestSetup_KeychainThatCannotBeReadIsABrokenCheckAndNoSignIn(t *testing.T) {
	setup := readyMac(&fakeConfig{exists: true, harness: "one"})
	setup.Keychain = &fakeKeychain{getErr: errors.New("keychain: read one: user interaction is not allowed")}
	ask := &fakeAsker{code: "abc"}

	result, err := setup.Run(t.Context(), Input{Ask: ask})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	left := open(t, result, "Harness broken")
	if got := left[0].Diagnostic; got.Reason != ng.ReasonCheckFailed {
		t.Errorf("reason = %s, want %s", got.Reason, ng.ReasonCheckFailed)
	}
	if len(ask.signingIn) != 0 {
		t.Errorf("signed in to %v, want no sign-in while the Keychain cannot be read", ask.signingIn)
	}
}
