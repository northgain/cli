package setup

import (
	"errors"
	"reflect"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

// defaultMac adds "one", the default, "two", and "gone", which ng does not support. ng also has "three".
func defaultMac() (MakeDefault, *setuptest.Config) {
	config := &setuptest.Config{Exists: true, Harnesses: []string{"one", "two", "gone"}, DefaultHarness: "one"}
	return MakeDefault{Machine{
		Config:    config,
		Keychain:  &setuptest.Keychain{},
		Harnesses: []ng.Harness{&setuptest.Harness{HarnessID: "one"}, &setuptest.Harness{HarnessID: "two"}, &setuptest.Harness{HarnessID: "three"}},
	}}, config
}

func TestMakeDefault_NamesTheHarnessAsTheDefault(t *testing.T) {
	makeDefault, config := defaultMac()

	result, err := makeDefault.Run(t.Context(), MakeDefaultInput{Harness: "two"})

	if err != nil {
		t.Fatal(err)
	}
	if want := (MakeDefaultResult{HarnessID: "two", Harness: "Harness two", Changed: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if config.DefaultHarness != "two" {
		t.Errorf("default harness = %q, want two", config.DefaultHarness)
	}
}

func TestMakeDefault_SecondRunChangesNothing(t *testing.T) {
	makeDefault, config := defaultMac()
	if _, err := makeDefault.Run(t.Context(), MakeDefaultInput{Harness: "two"}); err != nil {
		t.Fatal(err)
	}
	// A write would fail, so a second run that passes wrote nothing.
	config.SetDefaultErr = errors.New("written twice")

	result, err := makeDefault.Run(t.Context(), MakeDefaultInput{Harness: "two"})

	if want := (MakeDefaultResult{HarnessID: "two", Harness: "Harness two"}); err != nil || result != want {
		t.Errorf("second run = %+v, %v, want %+v", result, err, want)
	}
}

func TestMakeDefault_RefusesAHarnessThatIsNotAddedAndSupported(t *testing.T) {
	tests := []struct {
		name    string
		harness string
	}{
		{name: "no harness named", harness: ""},
		{name: "a harness ng has that is not added", harness: "three"},
		{name: "an added name ng does not support", harness: "gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			makeDefault, config := defaultMac()

			_, err := makeDefault.Run(t.Context(), MakeDefaultInput{Harness: tt.harness})

			want := ng.NameError{What: "an added harness", Name: tt.harness, Valid: []string{"one", "two"}, Empty: "none is added: run ng setup"}
			var got ng.NameError
			if !errors.As(err, &got) || !reflect.DeepEqual(got, want) {
				t.Errorf("error = %v, want %+v", err, want)
			}
			if config.DefaultHarness != "one" {
				t.Errorf("default harness = %q, want it left as one", config.DefaultHarness)
			}
		})
	}
}

func TestMakeDefault_AFileThatCannotBeChangedIsAnError(t *testing.T) {
	makeDefault, config := defaultMac()
	config.SetDefaultErr = errors.New("config.toml: read-only")

	result, err := makeDefault.Run(t.Context(), MakeDefaultInput{Harness: "two"})

	if err == nil || result != (MakeDefaultResult{}) {
		t.Errorf("Run = %+v, %v, want an error and nothing reported as done", result, err)
	}
}
