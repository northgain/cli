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

type fakeRemoveAsker struct {
	yes      bool
	err      error
	asked    bool
	question RemoveQuestion
}

func (f *fakeRemoveAsker) ConfirmRemove(_ context.Context, question RemoveQuestion) (bool, error) {
	f.asked, f.question = true, question
	return f.yes, f.err
}

// removeMac adds "one", with one provider and the default, "many", with acme and zeta, and "gone", which ng does not support.
// The Keychain holds a login for one.acme and many.zeta.
func removeMac() (Remove, *setuptest.Keychain, *setuptest.Config) {
	keychain := &setuptest.Keychain{Stored: map[string]string{"one.acme": "tok", "many.zeta": "tok"}}
	config := &setuptest.Config{Exists: true, Harnesses: []string{"one", "many", "gone"}, DefaultHarness: "one"}
	return Remove{
		Config:    config,
		Keychain:  keychain,
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "one"}, &setuptest.Harness{HarnessID: "many", ProviderIDs: []string{"acme", "zeta"}}},
	}, keychain, config
}

func TestRemove_LogsOutOfEachProviderThenTakesTheHarnessOut(t *testing.T) {
	remove, keychain, config := removeMac()
	ask := &fakeRemoveAsker{yes: true}

	result, err := remove.Run(t.Context(), RemoveInput{Harness: "many", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	wantQuestion := RemoveQuestion{HarnessID: "many", Harness: "Harness many", Logins: []string{"zeta"}}
	if !ask.asked || ask.question.HarnessID != wantQuestion.HarnessID || ask.question.Harness != wantQuestion.Harness ||
		!slices.Equal(ask.question.Logins, wantQuestion.Logins) || ask.question.Only {
		t.Errorf("asked %+v, want %+v", ask.question, wantQuestion)
	}
	if !slices.Equal(result.Removed, []string{"zeta"}) || !slices.Equal(result.Gone, []string{"acme"}) || !result.TakenOut || result.Declined {
		t.Errorf("result = %+v, want zeta removed, acme already gone, and the harness taken out", result)
	}
	if want := map[string]string{"one.acme": "tok"}; !maps.Equal(keychain.Stored, want) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, want)
	}
	if want := []string{"one", "gone"}; !slices.Equal(config.Harnesses, want) {
		t.Errorf("harnesses = %v, want %v", config.Harnesses, want)
	}
}

func TestRemove_WhatTheQuestionSays(t *testing.T) {
	tests := []struct {
		name       string
		harnesses  []string
		stored     map[string]string
		remove     string
		wantLogins []string
		wantOnly   bool
	}{
		{name: "no login stored names none", harnesses: []string{"one", "many"}, stored: map[string]string{}, remove: "many"},
		{name: "every stored login is named", harnesses: []string{"one", "many"}, stored: map[string]string{"many.acme": "tok", "many.zeta": "tok"}, remove: "many", wantLogins: []string{"acme", "zeta"}},
		{name: "the only harness says so", harnesses: []string{"one"}, stored: map[string]string{}, remove: "one", wantOnly: true},
		{name: "the only harness listed twice is still the only one", harnesses: []string{"one", "one"}, stored: map[string]string{}, remove: "one", wantOnly: true},
		{name: "a name ng does not support does not count", harnesses: []string{"gone", "one"}, stored: map[string]string{}, remove: "one", wantOnly: true},
		{name: "a name ng does not support is never the only harness", harnesses: []string{"gone"}, stored: map[string]string{}, remove: "gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remove, keychain, config := removeMac()
			keychain.Stored, config.Harnesses = tt.stored, tt.harnesses
			ask := &fakeRemoveAsker{}

			if _, err := remove.Run(t.Context(), RemoveInput{Harness: tt.remove, Ask: ask}); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(ask.question.Logins, tt.wantLogins) || ask.question.Only != tt.wantOnly {
				t.Errorf("asked %+v, want logins %v and only %t", ask.question, tt.wantLogins, tt.wantOnly)
			}
		})
	}
}

func TestRemove_EveryCopyLeavesTheConfigFile(t *testing.T) {
	remove, _, config := removeMac()
	config.Harnesses = []string{"one", "many", "one"}

	if _, err := remove.Run(t.Context(), RemoveInput{Harness: "one", Yes: true}); err != nil {
		t.Fatal(err)
	}

	if want := []string{"many"}; !slices.Equal(config.Harnesses, want) {
		t.Errorf("harnesses = %v, want %v", config.Harnesses, want)
	}
}

func TestRemove_ANameNgDoesNotSupportOnlyLeavesTheConfigFile(t *testing.T) {
	remove, keychain, config := removeMac()
	before := maps.Clone(keychain.Stored)
	ask := &fakeRemoveAsker{yes: true}

	result, err := remove.Run(t.Context(), RemoveInput{Harness: "gone", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	if ask.question.HarnessID != "gone" || ask.question.Harness != "" || ask.question.Logins != nil {
		t.Errorf("asked %+v, want only the ID gone", ask.question)
	}
	if result.Harness != "" || result.Removed != nil || result.Gone != nil || !result.TakenOut {
		t.Errorf("result = %+v, want only the harness taken out", result)
	}
	if !maps.Equal(keychain.Stored, before) {
		t.Errorf("the Keychain holds %v, want %v", keychain.Stored, before)
	}
	if want := []string{"one", "many"}; !slices.Equal(config.Harnesses, want) {
		t.Errorf("harnesses = %v, want %v", config.Harnesses, want)
	}
}

func TestRemove_ChangesNothing(t *testing.T) {
	tests := []struct {
		name         string
		in           RemoveInput
		hasErr       error
		wantErr      func(error) bool
		wantDeclined bool
	}{
		{name: "saying no", in: RemoveInput{Harness: "many", Ask: &fakeRemoveAsker{}}, wantErr: func(err error) bool { return err == nil }, wantDeclined: true},
		{name: "no one to ask and no yes", in: RemoveInput{Harness: "many"}, wantErr: func(err error) bool { return errors.Is(err, ErrNoOneToAsk) }},
		{
			name: "a harness not added",
			in:   RemoveInput{Harness: "two", Yes: true},
			wantErr: func(err error) bool {
				var name NameError
				return errors.As(err, &name) && slices.Equal(name.Valid, []string{"one", "many", "gone"})
			},
		},
		{name: "no name", in: RemoveInput{Yes: true}, wantErr: func(err error) bool { var name NameError; return errors.As(err, &name) }},
		{
			name:    "a Keychain that does not answer",
			in:      RemoveInput{Harness: "many", Ask: &fakeRemoveAsker{yes: true}},
			hasErr:  errors.New("keychain: look for many.acme: timed out"),
			wantErr: func(err error) bool { return err != nil && errors.Is(err, errKeychainSilent) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remove, keychain, config := removeMac()
			keychain.HasErr = tt.hasErr
			before, listed := maps.Clone(keychain.Stored), slices.Clone(config.Harnesses)

			result, err := remove.Run(t.Context(), tt.in)

			if !tt.wantErr(err) {
				t.Errorf("err = %v", err)
			}
			if result.Removed != nil || result.TakenOut || result.Declined != tt.wantDeclined {
				t.Errorf("result = %+v, want nothing removed and declined %t", result, tt.wantDeclined)
			}
			if !maps.Equal(keychain.Stored, before) || !slices.Equal(config.Harnesses, listed) {
				t.Errorf("the Keychain holds %v and harnesses = %v, want both as they were", keychain.Stored, config.Harnesses)
			}
		})
	}
}

func TestRemove_AConfigFileOneLineCannotChangeReportsTheLoginsRemoved(t *testing.T) {
	remove, keychain, config := removeMac()
	config.RemoveErr = errors.New("set this line above the first table: harnesses = [\"one\"]")

	result, err := remove.Run(t.Context(), RemoveInput{Harness: "many", Yes: true})

	if err == nil {
		t.Fatal("Run returned no error")
	}
	if !slices.Equal(result.Removed, []string{"zeta"}) || result.TakenOut {
		t.Errorf("result = %+v, want zeta removed and the harness still in", result)
	}
	if _, ok := keychain.Stored["many.zeta"]; ok {
		t.Error("the many zeta login is still stored")
	}
}

func TestRemove_SecondRunFinishesWhatAnInterruptedOneLeft(t *testing.T) {
	remove, keychain, config := removeMac()
	config.RemoveErr = errors.New("interrupted")
	if _, err := remove.Run(t.Context(), RemoveInput{Harness: "many", Yes: true}); err == nil {
		t.Fatal("the first run returned no error")
	}
	config.RemoveErr = nil
	ask := &fakeRemoveAsker{yes: true}

	result, err := remove.Run(t.Context(), RemoveInput{Harness: "many", Ask: ask})

	if err != nil {
		t.Fatal(err)
	}
	if ask.question.Logins != nil || result.Removed != nil || !slices.Equal(result.Gone, []string{"acme", "zeta"}) || !result.TakenOut {
		t.Errorf("asked %+v and result = %+v, want no login named, each already gone, and the harness taken out", ask.question, result)
	}
	if want := []string{"one", "gone"}; !slices.Equal(config.Harnesses, want) {
		t.Errorf("harnesses = %v, want %v", config.Harnesses, want)
	}
	if _, ok := keychain.Stored["one.acme"]; !ok {
		t.Error("the one acme login was removed")
	}
}

func TestRemove_SecondRunIsMisuseBecauseTheHarnessIsGone(t *testing.T) {
	remove, _, _ := removeMac()
	if _, err := remove.Run(t.Context(), RemoveInput{Harness: "one", Yes: true}); err != nil {
		t.Fatal(err)
	}

	_, err := remove.Run(t.Context(), RemoveInput{Harness: "one", Yes: true})

	var name NameError
	if !errors.As(err, &name) {
		t.Errorf("err = %v, want a NameError", err)
	}
}

func TestNameError_QuotesANameThatIsNotAPlainID(t *testing.T) {
	err := NameError{What: "an added harness", Name: "two", Valid: []string{"one", "a\x1b[2Jb"}}

	if got, want := err.Error(), `"two" is not an added harness: pick from one, "a\x1b[2Jb"`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestRemove_OnlyTheDefaultHarnessLeavesNoDefault(t *testing.T) {
	tests := []struct {
		name          string
		harness       string
		wantNoDefault bool
		wantDefault   string
	}{
		{name: "the default harness is removed, and no other becomes it", harness: "one", wantNoDefault: true},
		{name: "another harness is removed, and the default stays", harness: "many", wantDefault: "one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remove, _, config := removeMac()

			result, err := remove.Run(t.Context(), RemoveInput{Harness: tt.harness, Yes: true})

			if err != nil {
				t.Fatal(err)
			}
			if result.NoDefault != tt.wantNoDefault || !result.TakenOut {
				t.Errorf("result = %+v, want no default = %t and the harness taken out", result, tt.wantNoDefault)
			}
			if config.DefaultHarness != tt.wantDefault {
				t.Errorf("default harness = %q, want %q", config.DefaultHarness, tt.wantDefault)
			}
		})
	}
}

func TestRemove_ADefaultThatCannotBeEmptiedKeepsTheHarnessAdded(t *testing.T) {
	remove, keychain, config := removeMac()
	config.SetDefaultErr = errors.New("config.toml: read-only")

	result, err := remove.Run(t.Context(), RemoveInput{Harness: "one", Yes: true})

	if err == nil {
		t.Error("Run returned no error")
	}
	if result.TakenOut || result.NoDefault || !slices.Contains(config.Harnesses, "one") || config.DefaultHarness != "one" {
		t.Errorf("result = %+v, harnesses = %v, default = %q, want one still added and the default", result, config.Harnesses, config.DefaultHarness)
	}
	if !slices.Equal(result.Removed, []string{"acme"}) || len(keychain.Stored) != 1 {
		t.Errorf("result = %+v, want the login it removed reported", result)
	}
}
