// Package claudecode is the Claude Code harness.
package claudecode

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"

	"github.com/northgain/cli/internal/ng"
)

const (
	id   = "claude-code"
	name = "Claude Code"
	// Claude Code logs in to Anthropic only.
	provider = "anthropic"
)

// Only a token claude setup-token gives is taken, so agents run on the user's Claude plan.
var tokenPattern = regexp.MustCompile(`^sk-ant-oat[0-9]+-[A-Za-z0-9_-]+$`)

// The embed directive binds only a package-level variable, and nothing writes to it.
//
//go:embed directions/anthropic.txt
var directions string

// Harness is Claude Code.
type Harness struct{}

// ID names Claude Code in config.toml and in the Keychain.
func (Harness) ID() string { return id }

// Name is how Claude Code is shown to the user.
func (Harness) Name() string { return name }

// Providers is the one provider Claude Code logs in to.
func (Harness) Providers() []string { return []string{provider} }

// Directions says how to make the token claude setup-token gives.
func (Harness) Directions(p string) (string, error) {
	if err := checkProvider(p); err != nil {
		return "", err
	}
	return directions, nil
}

// CheckCredential says why credential is not a token claude setup-token gives.
func (Harness) CheckCredential(p string, credential ng.Secret) error {
	if err := checkProvider(p); err != nil {
		return err
	}
	if !tokenPattern.MatchString(credential.Reveal()) {
		return errors.New("the token is not one claude setup-token gives: it starts with sk-ant-oat and holds only letters, digits, - and _")
	}
	return nil
}

func checkProvider(p string) error {
	if p != provider {
		return fmt.Errorf("%s has no provider %q, only %s", name, p, provider)
	}
	return nil
}
