package keychain

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

// onlyCall is the one run of security, which must be its interactive mode.
func onlyCall(t *testing.T, runner *commandtest.Runner) commandtest.Call {
	t.Helper()
	if len(runner.Calls) != 1 {
		t.Fatalf("security ran %d times, want once", len(runner.Calls))
	}
	got := runner.Calls[0]
	if got.Name != "/usr/bin/security" || strings.Join(got.Args, " ") != "-i" {
		t.Errorf("ran %s %v, want /usr/bin/security -i", got.Name, got.Args)
	}
	return got
}

func noEntry() *command.ExitError {
	return &command.ExitError{Name: "/usr/bin/security", Code: 44}
}

func TestGet_ReturnsAStoredSecretWithoutItsLineEnd(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "sk-value\n"}, nil)}

	got, found, err := New(runner).Get(t.Context(), "some-harness.acme")

	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Reveal() != "sk-value" || !found {
		t.Errorf("got %q, %t, want %q, true", got.Reveal(), found, "sk-value")
	}
	if call := onlyCall(t, runner); call.Options.Input != "find-generic-password -s ng -a some-harness.acme -w\n" {
		t.Errorf("input = %q", call.Options.Input)
	}
}

func TestGet_NotFoundIsConfirmedWithoutReadingTheSecret(t *testing.T) {
	const (
		read = "find-generic-password -s ng -a some-harness.acme -w\n"
		look = "find-generic-password -s ng -a some-harness.acme\n"
	)
	lookFails := commandtest.Response{Result: command.Result{Stderr: "security: User interaction is not allowed.\n"}, Err: &command.ExitError{Name: "/usr/bin/security", Code: 1}}
	tests := []struct {
		name      string
		replies   []commandtest.Response
		wantFound bool
		wantErr   string
		wantRan   []string
	}{
		{name: "no entry either way is no login", replies: []commandtest.Response{{Err: noEntry()}, {Err: noEntry()}}, wantRan: []string{read, look}},
		{name: "a look that fails is an error, not no login", replies: []commandtest.Response{{Err: noEntry()}, lookFails}, wantErr: "keychain: look for some-harness.acme: security: User interaction is not allowed.", wantRan: []string{read, look}},
		{name: "an entry whose secret cannot be read twice is an error, not no login", replies: []commandtest.Response{{Err: noEntry()}, {}, {Err: noEntry()}, {}}, wantErr: "keychain: read some-harness.acme: the entry is there but its secret could not be read", wantRan: []string{read, look, read, look}},
		{name: "an entry removed between the look and the second read is no login", replies: []commandtest.Response{{Err: noEntry()}, {}, {Err: noEntry()}, {Err: noEntry()}}, wantRan: []string{read, look, read, look}},
		{name: "an entry stored between the read and the look is returned", replies: []commandtest.Response{{Err: noEntry()}, {}, {Result: command.Result{Stdout: "tok\n"}}}, wantFound: true, wantRan: []string{read, look, read}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.InOrder(tt.replies...)}

			_, found, err := New(runner).Get(t.Context(), "some-harness.acme")

			if found != tt.wantFound {
				t.Errorf("found = %t, want %t", found, tt.wantFound)
			}
			var gotErr string
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != tt.wantErr {
				t.Errorf("error = %q, want %q", gotErr, tt.wantErr)
			}
			var ran []string
			for _, c := range runner.Calls {
				ran = append(ran, c.Options.Input)
			}
			if !slices.Equal(ran, tt.wantRan) {
				t.Errorf("security ran %q, want %q", ran, tt.wantRan)
			}
		})
	}
}

func TestGet_FailureSaysWhatSecurityComplained(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "security: SecKeychainSearchCopyNext: User interaction is not allowed.\n"}, &command.ExitError{Name: "/usr/bin/security", Code: 1})}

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
			runner := &commandtest.Runner{}

			err := New(runner).Set(t.Context(), "some-harness.acme", ng.NewSecret(tt.secret))

			if err != nil {
				t.Fatalf("Set: %v", err)
			}
			if call := onlyCall(t, runner); call.Options.Input != tt.want {
				t.Errorf("input = %q, want %q", call.Options.Input, tt.want)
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
			runner := &commandtest.Runner{}

			err := New(runner).Set(t.Context(), tt.account, ng.NewSecret(tt.secret))

			if refused := err != nil; refused != tt.refused {
				t.Fatalf("Set error = %v, want refused %t", err, tt.refused)
			}
			if tt.refused && len(runner.Calls) != 0 {
				t.Errorf("security ran %d times for a refused secret", len(runner.Calls))
			}
			if tt.secret != "" && err != nil && strings.Contains(err.Error(), tt.secret) {
				t.Errorf("error %q holds the secret", err)
			}
		})
	}
}

func TestSet_FailureNeverHoldsTheSecret(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "security: unknown command \"sk-secret\"\n"}, &command.ExitError{Name: "/usr/bin/security", Code: 1})}

	err := New(runner).Set(t.Context(), "some-harness.acme", ng.NewSecret("sk-secret"))

	want := `keychain: store some-harness.acme: security: unknown command "[redacted]"`
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestHas(t *testing.T) {
	tests := []struct {
		name      string
		runner    *commandtest.Runner
		wantFound bool
		wantErr   bool
	}{
		{name: "a stored secret is found", runner: &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "keychain: \"login.keychain-db\"\n"}, nil)}, wantFound: true},
		{name: "no entry is not found and not an error", runner: &commandtest.Runner{Reply: commandtest.Always(command.Result{}, noEntry())}},
		{name: "any other failure is an error", runner: &commandtest.Runner{Reply: commandtest.Always(command.Result{}, &command.ExitError{Name: "/usr/bin/security", Code: 1})}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found, err := New(tt.runner).Has(t.Context(), "some-harness.acme")

			if found != tt.wantFound || (err != nil) != tt.wantErr {
				t.Errorf("Has = %t, %v, want %t and an error %t", found, err, tt.wantFound, tt.wantErr)
			}
			// Without -w, security prints the entry's attributes and never the secret.
			if call := onlyCall(t, tt.runner); call.Options.Input != "find-generic-password -s ng -a some-harness.acme\n" {
				t.Errorf("input = %q", call.Options.Input)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	tests := []struct {
		name        string
		runner      *commandtest.Runner
		wantRemoved bool
		wantErr     bool
	}{
		{name: "a stored secret is removed", runner: &commandtest.Runner{}, wantRemoved: true},
		{name: "no entry is already gone, not an error", runner: &commandtest.Runner{Reply: commandtest.Always(command.Result{}, noEntry())}},
		{name: "any other failure is an error", runner: &commandtest.Runner{Reply: commandtest.Always(command.Result{}, &command.ExitError{Name: "/usr/bin/security", Code: 1})}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			removed, err := New(tt.runner).Delete(t.Context(), "some-harness.acme")

			if removed != tt.wantRemoved || (err != nil) != tt.wantErr {
				t.Errorf("Delete = %t, %v, want %t and an error %t", removed, err, tt.wantRemoved, tt.wantErr)
			}
			if call := onlyCall(t, tt.runner); call.Options.Input != "delete-generic-password -s ng -a some-harness.acme\n" {
				t.Errorf("input = %q", call.Options.Input)
			}
		})
	}
}

func TestGet_ProcessThatCannotStartIsAnError(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{}, command.ErrNotFound)}

	_, _, err := New(runner).Get(t.Context(), "some-harness.acme")

	if !errors.Is(err, command.ErrNotFound) {
		t.Errorf("error = %v, want command.ErrNotFound", err)
	}
}
