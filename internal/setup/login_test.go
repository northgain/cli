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

// loginMac adds the harness "one", with one provider, and "many", with two. "two" is offered and not added.
// The Keychain holds an old login for one.acme.
func loginMac() (Login, *setuptest.Keychain, map[string]*setuptest.Harness) {
	harnesses := map[string]*setuptest.Harness{
		"one":  {HarnessID: "one"},
		"many": {HarnessID: "many", ProviderIDs: []string{"acme", "zeta"}},
		"two":  {HarnessID: "two"},
	}
	keychain := &setuptest.Keychain{Stored: map[string]string{"one.acme": "tok-old"}}
	return Login{
		Config:    &setuptest.Config{Exists: true, Harnesses: []string{"one", "many"}},
		Keychain:  keychain,
		Harnesses: []ng.Harness{harnesses["one"], harnesses["many"], harnesses["two"]},
	}, keychain, harnesses
}

func TestLogin_ReplacesTheStoredLoginWithTheNewOne(t *testing.T) {
	login, keychain, _ := loginMac()
	ask := &fakeAsker{token: "tok-new"}

	result, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	if keychain.Stored["one.acme"] != "tok-new" {
		t.Errorf("the Keychain holds %v, want one.acme replaced by tok-new", keychain.Stored)
	}
	if result != (LoginResult{Harness: "Harness one", Provider: "acme"}) {
		t.Errorf("result = %+v, want the harness and provider logged in to", result)
	}
	if got := ask.started("Harness one"); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("logged in to %v, want one login to acme", got)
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
			ask := &fakeAsker{provider: 1, token: "tok-new"}

			result, err := login.Run(t.Context(), LoginInput{Harness: tt.harness, Provider: tt.provider, Ask: ask})

			if err != nil {
				t.Fatal(err)
			}
			if asked := ask.providers != nil; asked != tt.wantAsked {
				t.Errorf("asked for a provider = %t, want %t", asked, tt.wantAsked)
			}
			if keychain.Stored[tt.wantAccount] != "tok-new" || result.Provider != tt.wantProvider {
				t.Errorf("the Keychain holds %v and the result is %+v, want the login under %s", keychain.Stored, result, tt.wantAccount)
			}
		})
	}
}

func TestLogin_GivingUpAtTheTokenKeepsTheOldOne(t *testing.T) {
	login, keychain, _ := loginMac()

	_, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: &fakeAsker{tokenErr: context.Canceled}})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if want := map[string]string{"one.acme": "tok-old"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
}

func TestLogin_AnswerThatCannotBeATokenIsAskedForAgainWithWhy(t *testing.T) {
	login, keychain, _ := loginMac()
	ask := &fakeAsker{rejected: []error{RefusedTokenError{Why: "two lines"}}, token: "tok-new"}

	_, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	if len(ask.asked) != 2 || ask.asked[1].Problem != "two lines" {
		t.Errorf("asked %+v, want a second ask that says why", ask.asked)
	}
	if keychain.Stored["one.acme"] != "tok-new" {
		t.Errorf("the Keychain holds %v, want the token given after the refusal", keychain.Stored)
	}
}

func TestLogin_StoreCutShortByACancelIsACancel(t *testing.T) {
	login, keychain, _ := loginMac()
	ctx, cancel := context.WithCancel(t.Context())
	keychain.SetErr = errors.New("security: signal: killed")
	cancel()

	_, err := login.Run(ctx, LoginInput{Harness: "one", Ask: &fakeAsker{token: "tok-new"}})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestLogin_TokenOfTheWrongShapeIsRefusedAndAskedForAgain(t *testing.T) {
	login, keychain, _ := loginMac()
	ask := &fakeAsker{refused: []string{"junk"}, token: "tok-new"}

	_, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	want := []TokenRequest{
		{Harness: "Harness one", Provider: "acme", Directions: "Make a acme token.\n"},
		{Harness: "Harness one", Provider: "acme", Directions: "Make a acme token.\n", Problem: "it is not a fake token, which starts with tok- and holds only letters, digits, - and _"},
	}
	if !slices.Equal(ask.asked, want) {
		t.Errorf("asked %+v, want %+v", ask.asked, want)
	}
	if keychain.Stored["one.acme"] != "tok-new" {
		t.Errorf("the Keychain holds %v, want only the good token stored", keychain.Stored)
	}
}

func TestLogin_NameItCannotTakeIsANameErrorListingTheOnesItCan(t *testing.T) {
	tests := []struct {
		name     string
		config   *setuptest.Config
		harness  string
		provider string
		want     NameError
	}{
		{name: "no harness named", harness: "", want: NameError{What: "an added harness", Valid: []string{"one", "many"}}},
		{name: "a harness offered but not added", harness: "two", want: NameError{What: "an added harness", Name: "two", Valid: []string{"one", "many"}}},
		{name: "a harness ng does not have", config: &setuptest.Config{Exists: true, Harnesses: []string{"one", "gone"}}, harness: "gone", want: NameError{What: "an added harness", Name: "gone", Valid: []string{"one"}}},
		{name: "a provider the harness does not have", harness: "many", provider: "nope", want: NameError{What: "a provider of Harness many", Name: "nope", Valid: []string{"acme", "zeta"}}},
		{name: "no harness added", config: &setuptest.Config{Exists: true}, harness: "one", want: NameError{What: "an added harness", Name: "one"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			login, keychain, _ := loginMac()
			if tt.config != nil {
				login.Config = tt.config
			}
			ask := &fakeAsker{token: "tok-new"}

			_, err := login.Run(t.Context(), LoginInput{Harness: tt.harness, Provider: tt.provider, Ask: ask})

			var got NameError
			if !errors.As(err, &got) || got.What != tt.want.What || got.Name != tt.want.Name || !slices.Equal(got.Valid, tt.want.Valid) {
				t.Errorf("err = %#v, want %#v", err, tt.want)
			}
			if keychain.Stored["one.acme"] != "tok-old" || len(keychain.Stored) != 1 || ask.asked != nil {
				t.Errorf("the Keychain holds %v, want it left as it was and no login run", keychain.Stored)
			}
		})
	}
}

func TestLogin_NoOneToAskChecksTheNamesAndLogsInToNothing(t *testing.T) {
	login, keychain, _ := loginMac()

	_, err := login.Run(t.Context(), LoginInput{Harness: "one"})

	if !errors.Is(err, ErrNoOneToAsk) {
		t.Errorf("err = %v, want ErrNoOneToAsk", err)
	}
	if keychain.Stored["one.acme"] != "tok-old" {
		t.Errorf("the Keychain holds %v, want it left as it was and no login run", keychain.Stored)
	}
}

func TestLogin_ConfigThatCannotBeReadIsAnError(t *testing.T) {
	login, _, _ := loginMac()
	login.Config = &setuptest.Config{FindErr: errors.New("config.toml: line 3: expected a value")}

	_, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: &fakeAsker{token: "tok-new"}})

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

func TestLoginAndLogout_WithNoConfigFileSayToRunSetup(t *testing.T) {
	login, _, _ := loginMac()
	login.Config = &setuptest.Config{}
	runs := map[string]func() error{
		"login": func() error {
			_, err := login.Run(t.Context(), LoginInput{Harness: "one", Ask: &fakeAsker{}})
			return err
		},
		"logout": func() error {
			_, err := Logout(login).Run(t.Context(), LogoutInput{Harness: "one", Yes: true})
			return err
		},
	}
	for name, run := range runs {
		t.Run(name, func(t *testing.T) {
			err := run()

			if err == nil || !strings.Contains(err.Error(), "does not exist: run ng setup") {
				t.Errorf("err = %v, want it to say the config file does not exist and to run ng setup", err)
			}
		})
	}
}
