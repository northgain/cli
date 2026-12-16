package setup

import (
	"errors"
	"reflect"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestList_ReportsEachAddedHarnessAndEveryLoginInTheFilesOrder(t *testing.T) {
	list := List{
		Config: &fakeConfig{exists: true, harnesses: []string{"many", "gone", "one"}},
		Keychain: &fakeKeychain{stored: map[string]string{
			"many.acme": "tok-good",
			"many.beta": "not-a-token",
		}},
		Harnesses: []ng.Harness{&fakeHarness{id: "one"}, &fakeHarness{id: "many", providers: []string{"acme", "beta", "gamma"}}},
	}

	result, err := list.Run(t.Context(), ListInput{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []ng.HarnessFound{
		{ID: "many", Name: "Harness many", Logins: []ng.LoginFound{
			{Provider: "acme", Credential: ng.CredentialStored},
			{Provider: "beta", Credential: ng.CredentialMalformed, Problem: "the token does not start with tok-"},
			{Provider: "gamma", Credential: ng.CredentialMissing},
		}},
		{ID: "gone"},
		{ID: "one", Name: "Harness one", Logins: []ng.LoginFound{{Provider: "acme", Credential: ng.CredentialMissing}}},
	}
	if !reflect.DeepEqual(result.Harnesses, want) {
		t.Errorf("harnesses = %+v, want %+v", result.Harnesses, want)
	}
}

func TestList_AKeychainThatDoesNotAnswerLeavesTheLoginUnknown(t *testing.T) {
	list := List{
		Config:    &fakeConfig{exists: true, harnesses: []string{"one"}},
		Keychain:  &fakeKeychain{getErr: errors.New("keychain locked")},
		Harnesses: []ng.Harness{&fakeHarness{id: "one"}},
	}

	result, err := list.Run(t.Context(), ListInput{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []ng.LoginFound{{Provider: "acme", Credential: ng.CredentialUnknown, Problem: "keychain locked"}}
	if len(result.Harnesses) != 1 || !reflect.DeepEqual(result.Harnesses[0].Logins, want) {
		t.Errorf("harnesses = %+v, want one with logins %+v", result.Harnesses, want)
	}
}

func TestList_NoConfigFileSaysToRunSetup(t *testing.T) {
	list := List{Config: &fakeConfig{}, Keychain: &fakeKeychain{}}

	_, err := list.Run(t.Context(), ListInput{})

	if want := "/home/dev/.config/ng/config.toml does not exist: run ng setup"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}
