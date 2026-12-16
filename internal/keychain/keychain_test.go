package keychain

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

type call struct {
	input string
	name  string
	args  []string
}

type reply struct {
	result command.Result
	err    error
}

type fakeRunner struct {
	result command.Result
	err    error
	// look, when set, answers the find without -w that Get runs to confirm a not found.
	look  *reply
	calls []call
}

func (f *fakeRunner) RunWithInput(_ context.Context, input string, name string, args ...string) (command.Result, error) {
	f.calls = append(f.calls, call{input: input, name: name, args: args})
	if f.look != nil && strings.HasPrefix(input, "find-") && !strings.Contains(input, " -w") {
		return f.look.result, f.look.err
	}
	return f.result, f.err
}

func (f *fakeRunner) onlyCall(t *testing.T) call {
	t.Helper()
	if len(f.calls) != 1 {
		t.Fatalf("security ran %d times, want once", len(f.calls))
	}
	got := f.calls[0]
	if got.name != "/usr/bin/security" || strings.Join(got.args, " ") != "-i" {
		t.Errorf("ran %s %v, want /usr/bin/security -i", got.name, got.args)
	}
	return got
}

func noEntry() *command.ExitError {
	return &command.ExitError{Name: "/usr/bin/security", Code: 44}
}

func TestGet(t *testing.T) {
	tests := []struct {
		name      string
		runner    fakeRunner
		wantValue string
		wantFound bool
	}{
		{name: "a stored secret is returned without its line end", runner: fakeRunner{result: command.Result{Stdout: "sk-value\n"}}, wantValue: "sk-value", wantFound: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := New(&tt.runner).Get(t.Context(), "some-harness.acme")

			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.Reveal() != tt.wantValue || found != tt.wantFound {
				t.Errorf("got %q, %t, want %q, %t", got.Reveal(), found, tt.wantValue, tt.wantFound)
			}
			if call := tt.runner.onlyCall(t); call.input != "find-generic-password -s ng -a some-harness.acme -w\n" {
				t.Errorf("input = %q", call.input)
			}
		})
	}
}

func TestGet_NotFoundIsConfirmedWithoutReadingTheSecret(t *testing.T) {
	tests := []struct {
		name    string
		look    reply
		wantErr string
	}{
		{name: "no entry either way is no login", look: reply{err: noEntry()}},
		{name: "a look that fails is an error, not no login", look: reply{result: command.Result{Stderr: "security: User interaction is not allowed.\n"}, err: &command.ExitError{Name: "/usr/bin/security", Code: 1}}, wantErr: "keychain: look for some-harness.acme: security: User interaction is not allowed."},
		{name: "an entry whose secret could not be read is an error, not no login", wantErr: "keychain: read some-harness.acme: the entry is there but its secret could not be read; the Keychain may be locked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{err: noEntry(), look: &tt.look}

			_, found, err := New(runner).Get(t.Context(), "some-harness.acme")

			if found {
				t.Error("found = true, want false")
			}
			var gotErr string
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != tt.wantErr {
				t.Errorf("error = %q, want %q", gotErr, tt.wantErr)
			}
			var inputs []string
			for _, c := range runner.calls {
				inputs = append(inputs, c.input)
			}
			want := []string{"find-generic-password -s ng -a some-harness.acme -w\n", "find-generic-password -s ng -a some-harness.acme\n"}
			if strings.Join(inputs, "|") != strings.Join(want, "|") {
				t.Errorf("security ran %q, want %q", inputs, want)
			}
		})
	}
}

func TestGet_FailureSaysWhatSecurityComplained(t *testing.T) {
	runner := &fakeRunner{
		result: command.Result{Stderr: "security: SecKeychainSearchCopyNext: User interaction is not allowed.\n"},
		err:    &command.ExitError{Name: "/usr/bin/security", Code: 1},
	}

	_, _, err := New(runner).Get(t.Context(), "some-harness.acme")

	want := "keychain: read some-harness.acme: security: SecKeychainSearchCopyNext: User interaction is not allowed."
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestSet_SecretTravelsQuotedOnStandardInput(t *testing.T) {
	tests := []struct {
		name   string
		secret string
		want   string
	}{
		{name: "a plain secret", secret: "sk-ant-abc_123", want: `add-generic-password -U -s ng -a some-harness.acme -w "sk-ant-abc_123"` + "\n"},
		{name: "a space, a quote and a backslash are escaped", secret: `a b"c\d`, want: `add-generic-password -U -s ng -a some-harness.acme -w "a b\"c\\d"` + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{}

			err := New(runner).Set(t.Context(), "some-harness.acme", ng.NewSecret(tt.secret))

			if err != nil {
				t.Fatalf("Set: %v", err)
			}
			if call := runner.onlyCall(t); call.input != tt.want {
				t.Errorf("input = %q, want %q", call.input, tt.want)
			}
		})
	}
}

func TestSet_RefusesWhatSecurityCannotCarryAndRunsNothing(t *testing.T) {
	// security reads 4095 bytes of the command line, which also holds what comes before the secret and the quotes around it.
	const room = 4095 - len("add-generic-password -U -s ng -a some-harness.acme -w ") - len(`""`)
	tests := []struct {
		name    string
		secret  string
		account string
		refused bool
	}{
		{name: "the longest secret that fits is stored", secret: strings.Repeat("a", room), account: "some-harness.acme"},
		{name: "one byte more is refused", secret: strings.Repeat("a", room+1), account: "some-harness.acme", refused: true},
		{name: "a line end, which would start a second command, is refused", secret: "abc\ndelete-keychain login.keychain", account: "some-harness.acme", refused: true},
		{name: "a character beyond ASCII is refused", secret: "abcé", account: "some-harness.acme", refused: true},
		{name: "an empty secret is refused", secret: "", account: "some-harness.acme", refused: true},
		{name: "an account that is not a plain name is refused", secret: "abc", account: "-a other", refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{}

			err := New(runner).Set(t.Context(), tt.account, ng.NewSecret(tt.secret))

			if refused := err != nil; refused != tt.refused {
				t.Fatalf("Set error = %v, want refused %t", err, tt.refused)
			}
			if tt.refused && len(runner.calls) != 0 {
				t.Errorf("security ran %d times for a refused secret", len(runner.calls))
			}
			if tt.secret != "" && err != nil && strings.Contains(err.Error(), tt.secret) {
				t.Errorf("error %q holds the secret", err)
			}
		})
	}
}

func TestSet_FailureNeverHoldsTheSecret(t *testing.T) {
	runner := &fakeRunner{
		result: command.Result{Stderr: "security: unknown command \"sk-secret\"\n"},
		err:    &command.ExitError{Name: "/usr/bin/security", Code: 1},
	}

	err := New(runner).Set(t.Context(), "some-harness.acme", ng.NewSecret("sk-secret"))

	want := `keychain: store some-harness.acme: security: unknown command "[redacted]"`
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestHas(t *testing.T) {
	tests := []struct {
		name      string
		runner    fakeRunner
		wantFound bool
		wantErr   bool
	}{
		{name: "a stored secret is found", runner: fakeRunner{result: command.Result{Stdout: "keychain: \"login.keychain-db\"\n"}}, wantFound: true},
		{name: "no entry is not found and not an error", runner: fakeRunner{err: noEntry()}},
		{name: "any other failure is an error", runner: fakeRunner{err: &command.ExitError{Name: "/usr/bin/security", Code: 1}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found, err := New(&tt.runner).Has(t.Context(), "some-harness.acme")

			if found != tt.wantFound || (err != nil) != tt.wantErr {
				t.Errorf("Has = %t, %v, want %t and an error %t", found, err, tt.wantFound, tt.wantErr)
			}
			// Without -w, security prints the entry's attributes and never the secret.
			if call := tt.runner.onlyCall(t); call.input != "find-generic-password -s ng -a some-harness.acme\n" {
				t.Errorf("input = %q", call.input)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	tests := []struct {
		name        string
		runner      fakeRunner
		wantRemoved bool
		wantErr     bool
	}{
		{name: "a stored secret is removed", runner: fakeRunner{}, wantRemoved: true},
		{name: "no entry is already gone, not an error", runner: fakeRunner{err: noEntry()}},
		{name: "any other failure is an error", runner: fakeRunner{err: &command.ExitError{Name: "/usr/bin/security", Code: 1}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			removed, err := New(&tt.runner).Delete(t.Context(), "some-harness.acme")

			if removed != tt.wantRemoved || (err != nil) != tt.wantErr {
				t.Errorf("Delete = %t, %v, want %t and an error %t", removed, err, tt.wantRemoved, tt.wantErr)
			}
			if call := tt.runner.onlyCall(t); call.input != "delete-generic-password -s ng -a some-harness.acme\n" {
				t.Errorf("input = %q", call.input)
			}
		})
	}
}

func TestGet_ProcessThatCannotStartIsAnError(t *testing.T) {
	runner := &fakeRunner{err: command.ErrNotFound}

	_, _, err := New(runner).Get(t.Context(), "some-harness.acme")

	if !errors.Is(err, command.ErrNotFound) {
		t.Errorf("error = %v, want command.ErrNotFound", err)
	}
}
