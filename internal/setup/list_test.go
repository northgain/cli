package setup

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestList_ReportsEachAddedHarnessAndEveryLoginInTheFilesOrder(t *testing.T) {
	list := List{
		Config: &setuptest.Config{Exists: true, Harnesses: []string{"many", "gone", "one"}},
		Keychain: &setuptest.Keychain{Stored: map[string]string{
			"many.acme": "tok-good",
			"many.beta": "not-a-token",
		}},
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "one"}, &setuptest.Harness{HarnessID: "many", ProviderIDs: []string{"acme", "beta", "gamma"}}},
	}

	result, err := list.Run(t.Context(), ListInput{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []ng.HarnessFound{
		{ID: "many", Name: "Harness many", Logins: []ng.LoginFound{
			{Provider: "acme", Credential: ng.CredentialStored},
			{Provider: "beta", Credential: ng.CredentialMalformed, Problem: "it is not a fake token, which starts with tok- and holds only letters, digits, - and _"},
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
		Config:    &setuptest.Config{Exists: true, Harnesses: []string{"one"}},
		Keychain:  &setuptest.Keychain{GetErr: errors.New("keychain locked")},
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "one"}},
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
	list := List{Config: &setuptest.Config{}, Keychain: &setuptest.Keychain{}}

	_, err := list.Run(t.Context(), ListInput{})

	if want := "/home/dev/.config/ng/config.toml does not exist: run ng setup"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestList_AKeychainThatTimesOutIsAskedOnce(t *testing.T) {
	keychain := &setuptest.Keychain{GetErr: fmt.Errorf("keychain: %w", context.DeadlineExceeded)}
	list := List{
		Config:    &setuptest.Config{Exists: true, Harnesses: []string{"many", "one"}},
		Keychain:  keychain,
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "one"}, &setuptest.Harness{HarnessID: "many", ProviderIDs: []string{"acme", "beta"}}},
	}

	result, err := list.Run(t.Context(), ListInput{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if keychain.Gets != 1 {
		t.Errorf("the Keychain was asked %d times, want 1", keychain.Gets)
	}
	unknown := ng.LoginFound{Provider: "acme", Credential: ng.CredentialUnknown, Problem: "the Keychain gave no answer after 10s"}
	want := []ng.HarnessFound{
		{ID: "many", Name: "Harness many", Logins: []ng.LoginFound{unknown, {Provider: "beta", Credential: ng.CredentialUnknown, Problem: unknown.Problem}}},
		{ID: "one", Name: "Harness one", Logins: []ng.LoginFound{unknown}},
	}
	if !reflect.DeepEqual(result.Harnesses, want) {
		t.Errorf("harnesses = %+v, want %+v", result.Harnesses, want)
	}
}

func TestList_NamesEachSupportedHarnessTheFileDoesNotAddInNgsOrder(t *testing.T) {
	list := List{
		Config:    &setuptest.Config{Exists: true, Harnesses: []string{"two", "gone"}},
		Keychain:  &setuptest.Keychain{},
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "three"}, &setuptest.Harness{HarnessID: "two"}, &setuptest.Harness{HarnessID: "one"}},
	}

	result, err := list.Run(t.Context(), ListInput{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var got []string
	for _, harness := range result.NotAdded {
		got = append(got, harness.ID())
	}
	if want := []string{"three", "one"}; !slices.Equal(got, want) {
		t.Errorf("not added = %v, want %v", got, want)
	}
}

func TestList_MarksOnlyTheDefaultHarness(t *testing.T) {
	list := List{Machine{
		Config:    &setuptest.Config{Exists: true, Harnesses: []string{"one", "two"}, DefaultHarness: "two"},
		Keychain:  &setuptest.Keychain{},
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "one"}, &setuptest.Harness{HarnessID: "two"}},
	}}

	result, err := list.Run(t.Context(), ListInput{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if one, two := result.Harnesses[0], result.Harnesses[1]; one.Default || !two.Default {
		t.Errorf("default: one = %t, two = %t, want only two", one.Default, two.Default)
	}
}
