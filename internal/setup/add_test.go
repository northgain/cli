package setup

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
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

// addMac adds the harness "one". ng also has "many", with acme and zeta, and "two". The Keychain is empty.
func addMac() (Add, *fakeKeychain, *fakeConfig, map[string]*fakeHarness) {
	harnesses := map[string]*fakeHarness{
		"one":  {id: "one"},
		"many": {id: "many", providers: []string{"acme", "zeta"}},
		"two":  {id: "two"},
	}
	keychain := &fakeKeychain{stored: map[string]string{}}
	config := &fakeConfig{exists: true, harnesses: []string{"one"}}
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
	want := AddResult{HarnessID: "many", Harness: "Harness many", LoginChecked: true, Added: true, Offered: true, Provider: "zeta", LoggedIn: true}
	if result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if !slices.Equal(config.harnesses, []string{"one", "many"}) {
		t.Errorf("harnesses = %v, want many added after one", config.harnesses)
	}
	if want := []string{"Harness many", "acme", "zeta"}; !slices.Equal(ask.offered, want) {
		t.Errorf("offered %v, want %v", ask.offered, want)
	}
	if want := map[string]string{"many.zeta": "tok-new"}; !maps.Equal(keychain.stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.stored, want)
	}
}

func TestAdd_SkippingTheLoginKeepsTheHarnessAddedAndSaysWhetherALoginIsStored(t *testing.T) {
	tests := []struct {
		name         string
		stored       map[string]string
		wantLoggedIn bool
	}{
		{name: "no login stored", stored: map[string]string{}},
		{name: "a login stored by an earlier run", stored: map[string]string{"many.acme": "tok-old"}, wantLoggedIn: true},
		{name: "a malformed login stored by an earlier run", stored: map[string]string{"many.acme": "garbage"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, keychain, config, harnesses := addMac()
			keychain.stored = tt.stored

			result, err := add.Run(t.Context(), AddInput{Harness: "many", Ask: &fakeAddAsker{skip: true}})

			if err != nil {
				t.Fatal(err)
			}
			want := AddResult{HarnessID: "many", Harness: "Harness many", LoginChecked: true, Added: true, Offered: true, LoggedIn: tt.wantLoggedIn}
			if result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			if !slices.Contains(config.harnesses, "many") || harnesses["many"].loggedIn != nil {
				t.Errorf("harnesses = %v and logged in to %v, want many added and no login", config.harnesses, harnesses["many"].loggedIn)
			}
		})
	}
}

func TestAdd_WithNoOneToAskOnlyAdds(t *testing.T) {
	add, _, config, harnesses := addMac()

	result, err := add.Run(t.Context(), AddInput{Harness: "two"})

	if err != nil {
		t.Fatal(err)
	}
	if want := (AddResult{HarnessID: "two", Harness: "Harness two", LoginChecked: true, Added: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if !slices.Equal(config.harnesses, []string{"one", "two"}) || harnesses["two"].loggedIn != nil {
		t.Errorf("harnesses = %v and logged in to %v, want two added and no login", config.harnesses, harnesses["two"].loggedIn)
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
	if want := (AddResult{HarnessID: "two", Harness: "Harness two", LoginChecked: true, LoggedIn: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if ask.offered != nil || !slices.Equal(config.harnesses, []string{"one", "two"}) {
		t.Errorf("offered %v and harnesses = %v, want nothing offered and two added once", ask.offered, config.harnesses)
	}
}

func TestAdd_AnAddedHarnessWithNoLoginSaysSo(t *testing.T) {
	add, _, _, _ := addMac()

	result, err := add.Run(t.Context(), AddInput{Harness: "one", Ask: &fakeAddAsker{}})

	if err != nil {
		t.Fatal(err)
	}
	if want := (AddResult{HarnessID: "one", Harness: "Harness one", LoginChecked: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
}

func TestAdd_AKeychainThatDoesNotAnswerLeavesTheLoginUnknown(t *testing.T) {
	add, keychain, config, _ := addMac()
	keychain.getErr = errors.New("keychain: locked")
	ask := &fakeAddAsker{}

	result, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: ask})

	if err == nil || !strings.Contains(err.Error(), "keychain: locked") {
		t.Fatalf("err = %v, want the Keychain's error", err)
	}
	if want := (AddResult{HarnessID: "two", Harness: "Harness two", Added: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if ask.offered != nil || !slices.Contains(config.harnesses, "two") {
		t.Errorf("offered %v and harnesses = %v, want two added and nothing offered", ask.offered, config.harnesses)
	}
}

func TestAdd_AnUnreadableProviderDoesNotHideALoginToAnother(t *testing.T) {
	add, keychain, config, _ := addMac()
	config.harnesses = []string{"many"}
	keychain.stored["many.zeta"] = "tok-good"
	keychain.getErr, keychain.getErrFor = errors.New("keychain: locked"), 1

	result, err := add.Run(t.Context(), AddInput{Harness: "many"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (AddResult{HarnessID: "many", Harness: "Harness many", LoggedIn: true, LoginChecked: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
}

func TestAdd_ALoginThatDoesNotFinishKeepsTheHarnessAdded(t *testing.T) {
	tests := []struct {
		name         string
		harnessErr   error
		tokenErr     error
		wantCanceled bool
	}{
		{name: "the login fails", harnessErr: errors.New("log in: the provider said no")},
		{name: "the person cancels", tokenErr: context.Canceled, wantCanceled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, keychain, config, harnesses := addMac()
			harnesses["two"].err = tt.harnessErr

			result, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: &fakeAddAsker{fakeAsker: fakeAsker{tokenErr: tt.tokenErr}}})

			if err == nil || errors.Is(err, context.Canceled) != tt.wantCanceled {
				t.Fatalf("err = %v, want an error that is cancelled: %t", err, tt.wantCanceled)
			}
			if want := (AddResult{HarnessID: "two", Harness: "Harness two", LoginChecked: true, Added: true, Offered: true}); result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			if !slices.Contains(config.harnesses, "two") || len(keychain.stored) != 0 {
				t.Errorf("harnesses = %v and the Keychain holds %v, want two added and no login", config.harnesses, keychain.stored)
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
			if !slices.Equal(config.harnesses, []string{"one"}) {
				t.Errorf("harnesses = %v, want nothing added", config.harnesses)
			}
		})
	}
}

func TestAdd_NeedsAConfigFileItCanRead(t *testing.T) {
	tests := []struct {
		name   string
		config *fakeConfig
		want   string
	}{
		{name: "no file", config: &fakeConfig{}, want: "/home/dev/.config/ng/config.toml does not exist: run ng setup"},
		{name: "a broken file", config: &fakeConfig{exists: true, findErr: errors.New("config.toml: bad key")}, want: "config.toml: bad key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, _, _, _ := addMac()
			add.Config = tt.config

			_, err := add.Run(t.Context(), AddInput{Harness: "two", Ask: &fakeAddAsker{}})

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to say %q", err, tt.want)
			}
			if tt.config.harnesses != nil {
				t.Errorf("harnesses = %v, want nothing added", tt.config.harnesses)
			}
		})
	}
}
