package setup

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

// fakeAddAsker logs in to the provider at pick, or skips when skip is set, and records what it was offered.
type fakeAddAsker struct {
	fakeAsker
	pick     int
	skip     bool
	offerErr error
	offered  []string
}

func (f *fakeAddAsker) OfferLogin(_ context.Context, harness string, providers []string) (int, bool, error) {
	f.offered = append([]string{harness}, providers...)
	return f.pick, !f.skip, f.offerErr
}

// addMac adds the harness "one", which is the default. ng also has "many", with acme and zeta, and "two". The Keychain is empty.
func addMac() (Add, *setuptest.Keychain, *setuptest.Config, map[string]*setuptest.Harness) {
	harnesses := map[string]*setuptest.Harness{
		"one":  {HarnessID: "one"},
		"many": {HarnessID: "many", ProviderIDs: []string{"acme", "zeta"}},
		"two":  {HarnessID: "two"},
	}
	keychain := &setuptest.Keychain{Stored: map[string]string{}}
	config := &setuptest.Config{Exists: true, Harnesses: []string{"one"}, DefaultHarness: "one"}
	return Add{
		Config:    config,
		Keychain:  keychain,
		Harnesses: []ng.Harness{harnesses["one"], harnesses["many"], harnesses["two"]},
	}, keychain, config, harnesses
}

func TestAdd_AddsTheHarnessThenLogsInToTheProviderPicked(t *testing.T) {
	add, keychain, config, _ := addMac()
	ask := &fakeAddAsker{fakeAsker: fakeAsker{token: "tok-new"}, pick: 1}

	result, err := add.Run(t.Context(), AddInput{Harness: "many", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	want := AddResult{HarnessID: "many", Harness: "Harness many", Added: true, Offered: true, Provider: "zeta", Login: ng.CredentialStored}
	if result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if !slices.Equal(config.Harnesses, []string{"one", "many"}) {
		t.Errorf("harnesses = %v, want many added after one", config.Harnesses)
	}
	if want := []string{"Harness many", "acme", "zeta"}; !slices.Equal(ask.offered, want) {
		t.Errorf("offered %v, want %v", ask.offered, want)
	}
	if want := map[string]string{"many.zeta": "tok-new"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
}

func TestAdd_SkippingTheLoginKeepsTheHarnessAddedAndSaysWhetherALoginIsStored(t *testing.T) {
	tests := []struct {
		name      string
		stored    map[string]string
		wantLogin ng.CredentialState
	}{
		{name: "no login stored", stored: map[string]string{}, wantLogin: ng.CredentialMissing},
		{name: "a login stored by an earlier run", stored: map[string]string{"many.acme": "tok-old"}, wantLogin: ng.CredentialStored},
		{name: "a malformed login stored by an earlier run", stored: map[string]string{"many.acme": "garbage"}, wantLogin: ng.CredentialMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, keychain, config, _ := addMac()
			keychain.Stored = tt.stored
			ask := &fakeAddAsker{skip: true}

			result, err := add.Run(t.Context(), AddInput{Harness: "many", Ask: ask})

			if err != nil {
				t.Fatal(err)
			}
			want := AddResult{HarnessID: "many", Harness: "Harness many", Added: true, Offered: true, Login: tt.wantLogin}
			if result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			if !slices.Contains(config.Harnesses, "many") || ask.asked != nil {
				t.Errorf("harnesses = %v and asked for %+v, want many added and no login", config.Harnesses, ask.asked)
			}
		})
	}
}

func TestAdd_WithNoOneToAskOnlyAdds(t *testing.T) {
	add, _, config, _ := addMac()

	result, err := add.Run(t.Context(), AddInput{Harness: "two"})

	if err != nil {
		t.Fatal(err)
	}
	if want := (AddResult{HarnessID: "two", Harness: "Harness two", Added: true, Login: ng.CredentialMissing}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if !slices.Equal(config.Harnesses, []string{"one", "two"}) {
		t.Errorf("harnesses = %v, want two added", config.Harnesses)
	}
}

func TestAdd_SecondRunChangesNothingAndOffersNoLogin(t *testing.T) {
	add, _, config, _ := addMac()
	if _, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: &fakeAddAsker{fakeAsker: fakeAsker{token: "tok-new"}}}); err != nil {
		t.Fatal(err)
	}
	ask := &fakeAddAsker{}

	result, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	if want := (AddResult{HarnessID: "two", Harness: "Harness two", Login: ng.CredentialStored}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if ask.offered != nil || !slices.Equal(config.Harnesses, []string{"one", "two"}) {
		t.Errorf("offered %v and harnesses = %v, want nothing offered and two added once", ask.offered, config.Harnesses)
	}
}

func TestAdd_AnAddedHarnessWithNoLoginSaysSo(t *testing.T) {
	add, _, _, _ := addMac()

	result, err := add.Run(t.Context(), AddInput{Harness: "one", Ask: &fakeAddAsker{}})

	if err != nil {
		t.Fatal(err)
	}
	if want := (AddResult{HarnessID: "one", Harness: "Harness one", Login: ng.CredentialMissing}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
}

func TestAdd_AKeychainThatDoesNotAnswerLeavesTheLoginUnknown(t *testing.T) {
	add, keychain, config, _ := addMac()
	keychain.GetErr = errors.New("keychain: locked")
	ask := &fakeAddAsker{}

	result, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: ask})

	if err == nil || !strings.Contains(err.Error(), "keychain: locked") {
		t.Fatalf("err = %v, want the Keychain's error", err)
	}
	if want := (AddResult{HarnessID: "two", Harness: "Harness two", Added: true, Login: ng.CredentialUnknown}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if ask.offered != nil || !slices.Contains(config.Harnesses, "two") {
		t.Errorf("offered %v and harnesses = %v, want two added and nothing offered", ask.offered, config.Harnesses)
	}
}

func TestAdd_AnUnreadableProviderDoesNotHideALoginToAnother(t *testing.T) {
	add, keychain, config, _ := addMac()
	config.Harnesses = []string{"many"}
	keychain.Stored["many.zeta"] = "tok-good"
	keychain.GetErr, keychain.GetErrFor = errors.New("keychain: locked"), 1

	result, err := add.Run(t.Context(), AddInput{Harness: "many"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (AddResult{HarnessID: "many", Harness: "Harness many", Login: ng.CredentialStored}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
}

func TestAdd_ALoginThatDoesNotFinishKeepsTheHarnessAdded(t *testing.T) {
	tests := []struct {
		name         string
		storeErr     error
		tokenErr     error
		wantCanceled bool
	}{
		{name: "the login fails", storeErr: errors.New("keychain: locked")},
		{name: "the person cancels", tokenErr: context.Canceled, wantCanceled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, keychain, config, _ := addMac()
			keychain.SetErr = tt.storeErr

			result, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: &fakeAddAsker{fakeAsker: fakeAsker{token: "tok-abc", tokenErr: tt.tokenErr}}})

			if err == nil || errors.Is(err, context.Canceled) != tt.wantCanceled {
				t.Fatalf("err = %v, want an error that is cancelled: %t", err, tt.wantCanceled)
			}
			if want := (AddResult{HarnessID: "two", Harness: "Harness two", Added: true, Offered: true, Login: ng.CredentialMissing}); result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			if !slices.Contains(config.Harnesses, "two") || len(keychain.Stored) != 0 {
				t.Errorf("harnesses = %v and the Keychain holds %v, want two added and no login", config.Harnesses, keychain.Stored)
			}
		})
	}
}

func TestAdd_TakesOnlyAHarnessNgSupports(t *testing.T) {
	for _, name := range []string{"", "nope"} {
		t.Run(name, func(t *testing.T) {
			add, _, config, _ := addMac()

			_, err := add.Run(t.Context(), AddInput{Harness: name, Ask: &fakeAddAsker{}})

			var nameErr NameError
			if !errors.As(err, &nameErr) || nameErr.Name != name || !slices.Equal(nameErr.Valid, []string{"one", "many", "two"}) {
				t.Fatalf("err = %v, want a NameError for %q listing every harness ng supports", err, name)
			}
			if !slices.Equal(config.Harnesses, []string{"one"}) {
				t.Errorf("harnesses = %v, want nothing added", config.Harnesses)
			}
		})
	}
}

func TestAdd_NeedsAConfigFileItCanRead(t *testing.T) {
	tests := []struct {
		name   string
		config *setuptest.Config
		want   string
	}{
		{name: "no file", config: &setuptest.Config{}, want: "/home/dev/.config/ng/config.toml does not exist: run ng setup"},
		{name: "a broken file", config: &setuptest.Config{Exists: true, FindErr: errors.New("config.toml: bad key")}, want: "config.toml: bad key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, _, _, _ := addMac()
			add.Config = tt.config

			_, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: &fakeAddAsker{}})

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to say %q", err, tt.want)
			}
			if tt.config.Harnesses != nil {
				t.Errorf("harnesses = %v, want nothing added", tt.config.Harnesses)
			}
		})
	}
}

func TestAdd_AHarnessAddedWithNoDefaultBecomesTheDefault(t *testing.T) {
	tests := []struct {
		name   string
		config *setuptest.Config
		want   AddResult
	}{
		{
			name:   "the first harness added",
			config: &setuptest.Config{Exists: true},
			want:   AddResult{HarnessID: "two", Harness: "Harness two", Added: true, MadeDefault: true},
		},
		{
			name:   "a harness added by a run that stopped before it set the default",
			config: &setuptest.Config{Exists: true, Harnesses: []string{"two"}},
			want:   AddResult{HarnessID: "two", Harness: "Harness two", MadeDefault: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, _, _, _ := addMac()
			add.Config = tt.config

			result, err := add.Run(t.Context(), AddInput{Harness: "two"})

			if err != nil {
				t.Fatal(err)
			}
			if result != tt.want {
				t.Errorf("result = %+v, want %+v", result, tt.want)
			}
			if tt.config.DefaultHarness != "two" {
				t.Errorf("default harness = %q, want two", tt.config.DefaultHarness)
			}
			again, err := add.Run(t.Context(), AddInput{Harness: "two"})
			if want := (AddResult{HarnessID: "two", Harness: "Harness two"}); err != nil || again != want {
				t.Errorf("a second run = %+v, %v, want %+v", again, err, want)
			}
		})
	}
}

func TestAdd_AHarnessAddedBesideADefaultLeavesTheDefault(t *testing.T) {
	add, _, config, _ := addMac()

	result, err := add.Run(t.Context(), AddInput{Harness: "two"})

	if err != nil {
		t.Fatal(err)
	}
	if result.MadeDefault || config.DefaultHarness != "one" {
		t.Errorf("made default = %t and the default is %q, want one left as the default", result.MadeDefault, config.DefaultHarness)
	}
}

func TestAdd_ADefaultThatCannotBeSetKeepsTheHarnessAdded(t *testing.T) {
	add, _, _, _ := addMac()
	config := &setuptest.Config{Exists: true, SetDefaultErr: errors.New("config.toml: read-only")}
	add.Config = config

	result, err := add.Run(t.Context(), AddInput{Harness: "two"})

	if err == nil {
		t.Error("Run returned no error")
	}
	if !result.Added || result.MadeDefault || !slices.Equal(config.Harnesses, []string{"two"}) {
		t.Errorf("result = %+v and harnesses = %v, want two added and not the default", result, config.Harnesses)
	}
}
