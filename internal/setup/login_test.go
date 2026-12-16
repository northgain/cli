package setup

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

// loginMac adds the harness "one", with one provider, and "many", with two. "two" is offered and not added.
// The Keychain holds an old login for one.acme.
func loginMac() (Login, *fakeKeychain, map[string]*fakeHarness) {
	harnesses := map[string]*fakeHarness{
		"one":  {id: "one"},
		"many": {id: "many", providers: []string{"acme", "zeta"}},
		"two":  {id: "two"},
	}
	keychain := &fakeKeychain{stored: map[string]string{"one.acme": "tok-old"}}
	return Login{
		Config:    &fakeConfig{exists: true, harnesses: []string{"one", "many"}},
		Keychain:  keychain,
		Harnesses: []ng.Harness{harnesses["one"], harnesses["many"], harnesses["two"]},
	}, keychain, harnesses
}

func TestLogin_ReplacesTheStoredLoginWithTheNewOne(t *testing.T) {
	login, keychain, harnesses := loginMac()
	ask := &fakeAsker{code: "new"}

	result, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	if keychain.stored["one.acme"] != "tok-new" {
		t.Errorf("the Keychain holds %v, want one.acme replaced by tok-new", keychain.stored)
	}
	if result != (LoginResult{Harness: "Harness one", Provider: "acme"}) {
		t.Errorf("result = %+v, want the harness and provider logged in to", result)
	}
	if !slices.Equal(harnesses["one"].loggedIn, []string{"acme"}) || !slices.Equal(ask.loggingIn, []string{"Harness one"}) {
		t.Errorf("logged in to %v and told %v, want one login to acme, announced", harnesses["one"].loggedIn, ask.loggingIn)
	}
}

func TestLogin_AsksForTheProviderOnlyWhenTheHarnessHasSeveralAndNoneWasGiven(t *testing.T) {
	tests := []struct {
		name         string
		harness      string
		provider     string
		wantAsked    bool
		wantAccount  string
		wantProvider string
	}{
		{name: "one provider, none given", harness: "one", wantAccount: "one.acme", wantProvider: "acme"},
		{name: "several providers, one given", harness: "many", provider: "acme", wantAccount: "many.acme", wantProvider: "acme"},
		{name: "several providers, none given", harness: "many", wantAsked: true, wantAccount: "many.zeta", wantProvider: "zeta"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			login, keychain, _ := loginMac()
			ask := &fakeAsker{provider: 1, code: "new"}

			result, err := login.Run(t.Context(), LoginInput{Harness: tt.harness, Provider: tt.provider, Ask: ask})

			if err != nil {
				t.Fatal(err)
			}
			if asked := ask.providers != nil; asked != tt.wantAsked {
				t.Errorf("asked for a provider = %t, want %t", asked, tt.wantAsked)
			}
			if keychain.stored[tt.wantAccount] != "tok-new" || result.Provider != tt.wantProvider {
				t.Errorf("the Keychain holds %v and the result is %+v, want the login under %s", keychain.stored, result, tt.wantAccount)
			}
		})
	}
}

func TestLogin_LoginThatDoesNotFinishKeepsTheOldOne(t *testing.T) {
	tests := []struct {
		name         string
		harnessErr   error
		credential   string
		codeErr      error
		wantCanceled bool
	}{
		{name: "the harness's login fails", harnessErr: errors.New("log in: the browser said no")},
		{name: "the harness hands back a malformed credential", credential: "junk"},
		{name: "the person gives up at the code", codeErr: context.Canceled, wantCanceled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			login, keychain, harnesses := loginMac()
			harnesses["one"].err, harnesses["one"].credential = tt.harnessErr, tt.credential

			_, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: &fakeAsker{code: "new", codeErr: tt.codeErr}})

			if err == nil || errors.Is(err, context.Canceled) != tt.wantCanceled {
				t.Errorf("err = %v, want an error that is context.Canceled only when the person gave up", err)
			}
			if want := map[string]string{"one.acme": "tok-old"}; !maps.Equal(keychain.stored, want) {
				t.Errorf("the Keychain holds %v, want %v", keychain.stored, want)
			}
		})
	}
}

func TestLogin_NameItCannotTakeIsANameErrorListingTheOnesItCan(t *testing.T) {
	tests := []struct {
		name     string
		config   *fakeConfig
		harness  string
		provider string
		want     NameError
	}{
		{name: "no harness named", harness: "", want: NameError{What: "an added harness", Valid: []string{"one", "many"}}},
		{name: "a harness offered but not added", harness: "two", want: NameError{What: "an added harness", Name: "two", Valid: []string{"one", "many"}}},
		{name: "a harness ng does not have", config: &fakeConfig{exists: true, harnesses: []string{"one", "gone"}}, harness: "gone", want: NameError{What: "an added harness", Name: "gone", Valid: []string{"one"}}},
		{name: "a provider the harness does not have", harness: "many", provider: "nope", want: NameError{What: "a provider of Harness many", Name: "nope", Valid: []string{"acme", "zeta"}}},
		{name: "no config file", config: &fakeConfig{}, harness: "one", want: NameError{What: "an added harness", Name: "one"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			login, keychain, harnesses := loginMac()
			if tt.config != nil {
				login.Config = tt.config
			}

			_, err := login.Run(t.Context(), LoginInput{Harness: tt.harness, Provider: tt.provider, Ask: &fakeAsker{code: "new"}})

			var got NameError
			if !errors.As(err, &got) || got.What != tt.want.What || got.Name != tt.want.Name || !slices.Equal(got.Valid, tt.want.Valid) {
				t.Errorf("err = %#v, want %#v", err, tt.want)
			}
			if keychain.stored["one.acme"] != "tok-old" || len(keychain.stored) != 1 || harnesses["many"].loggedIn != nil {
				t.Errorf("the Keychain holds %v, want it left as it was and no login run", keychain.stored)
			}
		})
	}
}

func TestLogin_NoOneToAskChecksTheNamesAndLogsInToNothing(t *testing.T) {
	login, keychain, harnesses := loginMac()

	_, err := login.Run(t.Context(), LoginInput{Harness: "one"})

	if !errors.Is(err, ErrNoOneToAsk) {
		t.Errorf("err = %v, want ErrNoOneToAsk", err)
	}
	if keychain.stored["one.acme"] != "tok-old" || harnesses["one"].loggedIn != nil {
		t.Errorf("the Keychain holds %v, want it left as it was and no login run", keychain.stored)
	}
}

func TestLogin_ConfigThatCannotBeReadIsAnError(t *testing.T) {
	login, _, _ := loginMac()
	login.Config = &fakeConfig{findErr: errors.New("config.toml: line 3: expected a value")}

	_, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: &fakeAsker{code: "new"}})

	var name NameError
	if err == nil || errors.As(err, &name) {
		t.Errorf("err = %v, want an error that is not a NameError", err)
	}
}

func TestNameError_SaysWhichNamesItTakes(t *testing.T) {
	tests := []struct {
		name string
		err  NameError
		want string
	}{
		{name: "a wrong name", err: NameError{What: "an added harness", Name: "two", Valid: []string{"one", "many"}}, want: `"two" is not an added harness: pick from one, many`},
		{name: "no name", err: NameError{What: "an added harness", Valid: []string{"one"}}, want: "name an added harness: pick from one"},
		{name: "none to pick from", err: NameError{What: "an added harness", Name: "one"}, want: `"one" is not an added harness, and none is added: run ng setup`},
		{name: "a provider", err: NameError{What: "a provider of Harness many", Name: "nope", Valid: []string{"acme"}}, want: `"nope" is not a provider of Harness many: pick from acme`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}
