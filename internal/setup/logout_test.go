package setup

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

type fakeLogoutAsker struct {
	provider   int
	yes        bool
	confirmErr error
	picked     *ProviderQuestion
	confirmed  string
}

func (f *fakeLogoutAsker) PickProvider(_ context.Context, q ProviderQuestion) (int, error) {
	f.picked = &q
	return f.provider, nil
}

func (f *fakeLogoutAsker) ConfirmLogout(_ context.Context, _ string, provider string) (bool, error) {
	f.confirmed = provider
	return f.yes, f.confirmErr
}

// logoutMac adds the harness "one", with one provider, and "many", with acme and zeta.
// The Keychain holds a login for one.acme, many.acme and many.zeta.
func logoutMac() (Logout, *setuptest.Keychain, *setuptest.Config) {
	keychain := &setuptest.Keychain{Stored: map[string]string{"one.acme": "tok", "many.acme": "tok", "many.zeta": "tok"}}
	config := &setuptest.Config{Exists: true, Harnesses: []string{"one", "many"}}
	return Logout{
		Config:    config,
		Keychain:  keychain,
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "one"}, &setuptest.Harness{HarnessID: "many", ProviderIDs: []string{"acme", "zeta"}}},
	}, keychain, config
}

func TestLogout_RemovesTheConfirmedLoginAndKeepsTheHarnessAdded(t *testing.T) {
	logout, keychain, config := logoutMac()
	ask := &fakeLogoutAsker{yes: true}

	result, err := logout.Run(t.Context(), LogoutInput{Harness: "many", Provider: "zeta", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	want := LogoutResult{HarnessID: "many", Harness: "Harness many", Removed: []string{"zeta"}}
	if result.HarnessID != want.HarnessID || result.Harness != want.Harness || !slices.Equal(result.Removed, want.Removed) || result.Gone != nil || result.Declined {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if ask.confirmed != "zeta" {
		t.Errorf("confirmed %v, want zeta", ask.confirmed)
	}
	if want := map[string]string{"one.acme": "tok", "many.acme": "tok"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
	if !slices.Equal(config.Harnesses, []string{"one", "many"}) {
		t.Errorf("harnesses = %v, want both still added", config.Harnesses)
	}
}

func TestLogout_WhichLoginsItRemovesAndWhatItAsks(t *testing.T) {
	tests := []struct {
		name        string
		in          LogoutInput
		wantPicked  bool
		wantConfirm string
		wantRemoved []string
	}{
		{name: "one provider, none given", in: LogoutInput{Harness: "one"}, wantConfirm: "acme", wantRemoved: []string{"acme"}},
		{name: "several providers, one given", in: LogoutInput{Harness: "many", Provider: "acme"}, wantConfirm: "acme", wantRemoved: []string{"acme"}},
		{name: "several providers, none given, picks one", in: LogoutInput{Harness: "many"}, wantPicked: true, wantConfirm: "zeta", wantRemoved: []string{"zeta"}},
		{name: "yes and one given removes it unasked", in: LogoutInput{Harness: "many", Provider: "acme", Yes: true}, wantRemoved: []string{"acme"}},
		{name: "yes and none given removes every provider unasked", in: LogoutInput{Harness: "many", Yes: true}, wantRemoved: []string{"acme", "zeta"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logout, _, _ := logoutMac()
			ask := &fakeLogoutAsker{provider: 1, yes: true}
			tt.in.Ask = ask

			result, err := logout.Run(t.Context(), tt.in)

			if err != nil {
				t.Fatal(err)
			}
			picked := ask.picked != nil
			if picked != tt.wantPicked || ask.confirmed != tt.wantConfirm {
				t.Errorf("picked %t and confirmed %q, want picked %t and confirmed %q", picked, ask.confirmed, tt.wantPicked, tt.wantConfirm)
			}
			if picked && !ask.picked.Remove {
				t.Errorf("the provider question = %+v, want it to ask for a login to remove", *ask.picked)
			}
			if !slices.Equal(result.Removed, tt.wantRemoved) {
				t.Errorf("removed %v, want %v", result.Removed, tt.wantRemoved)
			}
		})
	}
}

func TestLogout_SayingNoRemovesNothing(t *testing.T) {
	logout, keychain, _ := logoutMac()
	before := maps.Clone(keychain.Stored)

	result, err := logout.Run(t.Context(), LogoutInput{Harness: "one", Ask: &fakeLogoutAsker{}})

	if err != nil {
		t.Fatal(err)
	}
	if !result.Declined || result.Removed != nil || result.Gone != nil {
		t.Errorf("result = %+v, want declined and nothing removed", result)
	}
	if !maps.Equal(keychain.Stored, before) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, before)
	}
}

func TestLogout_SecondRunAsksNothingAndSaysTheLoginIsGone(t *testing.T) {
	logout, _, _ := logoutMac()
	if _, err := logout.Run(t.Context(), LogoutInput{Harness: "one", Ask: &fakeLogoutAsker{yes: true}}); err != nil {
		t.Fatal(err)
	}
	ask := &fakeLogoutAsker{yes: true}

	result, err := logout.Run(t.Context(), LogoutInput{Harness: "one", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	if result.Removed != nil || !slices.Equal(result.Gone, []string{"acme"}) || ask.confirmed != "" {
		t.Errorf("result = %+v and confirmed %q, want acme already gone and nothing asked", result, ask.confirmed)
	}
}

func TestLogout_SomeGoneSomeStoredReportsEach(t *testing.T) {
	logout, keychain, _ := logoutMac()
	delete(keychain.Stored, "many.acme")

	result, err := logout.Run(t.Context(), LogoutInput{Harness: "many", Yes: true})

	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Removed, []string{"zeta"}) || !slices.Equal(result.Gone, []string{"acme"}) {
		t.Errorf("result = %+v, want zeta removed and acme already gone", result)
	}
}

func TestLogout_LoginRemovedByAnotherProcessFirstIsGone(t *testing.T) {
	logout, keychain, _ := logoutMac()
	keychain.MissOnDelete = true

	result, err := logout.Run(t.Context(), LogoutInput{Harness: "one", Yes: true})

	if err != nil {
		t.Fatal(err)
	}
	if result.Removed != nil || !slices.Equal(result.Gone, []string{"acme"}) {
		t.Errorf("result = %+v, want acme already gone", result)
	}
}

func TestLogout_NoOneToAskAndNoYesRemovesNothing(t *testing.T) {
	logout, keychain, _ := logoutMac()
	before := maps.Clone(keychain.Stored)

	_, err := logout.Run(t.Context(), LogoutInput{Harness: "one"})

	if !errors.Is(err, ng.ErrNoOneToAsk) {
		t.Errorf("err = %v, want ErrNoOneToAsk", err)
	}
	if !maps.Equal(keychain.Stored, before) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, before)
	}
}

func TestLogout_YesWithNoOneToAskRemovesEveryProvider(t *testing.T) {
	logout, keychain, _ := logoutMac()

	result, err := logout.Run(t.Context(), LogoutInput{Harness: "many", Yes: true})

	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Removed, []string{"acme", "zeta"}) {
		t.Errorf("removed %v, want acme and zeta", result.Removed)
	}
	if want := map[string]string{"one.acme": "tok"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
}

func TestLogout_HarnessNotAddedIsANameError(t *testing.T) {
	logout, _, _ := logoutMac()

	_, err := logout.Run(t.Context(), LogoutInput{Harness: "two", Yes: true})

	var name ng.NameError
	if !errors.As(err, &name) || name.Name != "two" {
		t.Errorf("err = %v, want a ng.NameError for two", err)
	}
}

func TestLogout_ProviderTheHarnessDoesNotHaveIsANameError(t *testing.T) {
	logout, _, _ := logoutMac()

	_, err := logout.Run(t.Context(), LogoutInput{Harness: "many", Provider: "nope", Yes: true})

	var name ng.NameError
	if !errors.As(err, &name) || name.Name != "nope" {
		t.Errorf("err = %v, want a ng.NameError for nope", err)
	}
}

func TestLogout_FailureIsAnErrorAndClaimsNothing(t *testing.T) {
	tests := []struct {
		name         string
		keychain     setuptest.Keychain
		confirmErr   error
		wantCanceled bool
	}{
		{name: "the Keychain cannot be looked at", keychain: setuptest.Keychain{HasErr: errors.New("keychain: look for one.acme: locked")}},
		{name: "the Keychain cannot delete", keychain: setuptest.Keychain{DeleteErr: errors.New("keychain: delete one.acme: locked"), FailDelete: "one.acme"}},
		{name: "the person gives up at the question", confirmErr: context.Canceled, wantCanceled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logout, _, _ := logoutMac()
			tt.keychain.Stored = map[string]string{"one.acme": "tok"}
			logout.Keychain = &tt.keychain

			result, err := logout.Run(t.Context(), LogoutInput{Harness: "one", Ask: &fakeLogoutAsker{yes: true, confirmErr: tt.confirmErr}})

			if err == nil || errors.Is(err, context.Canceled) != tt.wantCanceled {
				t.Errorf("err = %v, want an error that is context.Canceled only when the person gave up", err)
			}
			if result.Removed != nil || result.Gone != nil {
				t.Errorf("result = %+v, want nothing claimed", result)
			}
		})
	}
}

func TestLogout_FailurePartWayReturnsWhatWasRemovedBeforeIt(t *testing.T) {
	logout, keychain, _ := logoutMac()
	keychain.DeleteErr, keychain.FailDelete = errors.New("keychain: delete many.zeta: locked"), "many.zeta"

	result, err := logout.Run(t.Context(), LogoutInput{Harness: "many", Yes: true})

	if err == nil {
		t.Error("err = nil, want the delete's error")
	}
	if !slices.Equal(result.Removed, []string{"acme"}) {
		t.Errorf("removed %v, want acme, which went before the failure", result.Removed)
	}
}
