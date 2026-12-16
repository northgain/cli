// Package keychain keeps ng's secrets in the macOS login Keychain.
package keychain

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	program = "/usr/bin/security"
	// Every entry ng makes carries this service, so they can be found and removed together.
	service = "ng"
	// security -i reads a command into a buffer this long, and runs whatever does not fit as a second command.
	maxCommand = 4095
	// security exits with this status when no entry matches.
	statusNotFound = 44
)

var errNotPrintable = errors.New("the secret holds a character other than printable ASCII, which the Keychain command line cannot carry")

var accountPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

type runner interface {
	RunWithInput(ctx context.Context, input string, name string, args ...string) (command.Result, error)
}

// Keychain is the login Keychain, reached through the security program.
// The secret always travels on security's standard input, never as an argument.
type Keychain struct {
	runner runner
}

// New returns a Keychain that starts security through r.
func New(r runner) Keychain {
	return Keychain{runner: r}
}

// Get returns the secret stored under account, and false when there is none.
func (k Keychain) Get(ctx context.Context, account string) (ng.Secret, bool, error) {
	if !accountPattern.MatchString(account) {
		return ng.Secret{}, false, fmt.Errorf("keychain: %q is not an account name", account)
	}
	result, err := k.run(ctx, "find-generic-password -s "+service+" -a "+account+" -w")
	var exit *command.ExitError
	switch {
	case errors.As(err, &exit) && exit.Code == statusNotFound:
		return ng.Secret{}, false, nil
	case err != nil:
		return ng.Secret{}, false, failure("read", account, result, err)
	}
	return ng.NewSecret(strings.TrimSuffix(result.Stdout, "\n")), true, nil
}

// Set stores secret under account, in place of any secret already there.
// A secret too large for one entry is an error, and nothing is stored.
func (k Keychain) Set(ctx context.Context, account string, secret ng.Secret) error {
	if !accountPattern.MatchString(account) {
		return fmt.Errorf("keychain: %q is not an account name", account)
	}
	value := secret.Reveal()
	if value == "" || strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r > '~' }) {
		return fmt.Errorf("keychain: store %s: %w", account, errNotPrintable)
	}
	line := "add-generic-password -U -s " + service + " -a " + account + " -w " + quote(value)
	if len(line) > maxCommand {
		return fmt.Errorf("keychain: store %s: the secret is %d bytes, too large for one Keychain entry", account, len(value))
	}
	result, err := k.run(ctx, line)
	if err != nil {
		// security does not repeat the secret when it fails, and the replace makes sure no part of a whole one could show.
		return errors.New(strings.ReplaceAll(failure("store", account, result, err).Error(), value, "[redacted]"))
	}
	return nil
}

// Delete removes the secret stored under account. No secret there is not an error.
func (k Keychain) Delete(ctx context.Context, account string) error {
	if !accountPattern.MatchString(account) {
		return fmt.Errorf("keychain: %q is not an account name", account)
	}
	result, err := k.run(ctx, "delete-generic-password -s "+service+" -a "+account)
	var exit *command.ExitError
	switch {
	case errors.As(err, &exit) && exit.Code == statusNotFound:
		return nil
	case err != nil:
		return failure("delete", account, result, err)
	}
	return nil
}

func (k Keychain) run(ctx context.Context, line string) (command.Result, error) {
	return k.runner.RunWithInput(ctx, line+"\n", program, "-i") //nolint:wrapcheck // each caller says what it was doing
}

// quote makes value one argument to security -i, which splits a line at spaces and reads backslash escapes inside quotes.
func quote(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

func failure(verb, account string, result command.Result, err error) error {
	var exit *command.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("keychain: %s %s: %s", verb, account, result.Complaint(exit))
	}
	return fmt.Errorf("keychain: %s %s: %w", verb, account, err)
}
