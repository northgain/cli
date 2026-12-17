// Package claudecode is the Claude Code harness.
package claudecode

import (
	_ "embed"
	"regexp"

	"github.com/northgain/cli/internal/ng"
)

//go:embed directions/anthropic.txt
var directions string

var tokenRest = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9_-]+$`)

// Harness is Claude Code.
type Harness struct{}

// ID names Claude Code in config.toml and in the Keychain.
func (Harness) ID() string { return "claude-code" }

// Name is how Claude Code is shown to the user.
func (Harness) Name() string { return "Claude Code" }

// Providers is Anthropic alone. Only a token claude setup-token gives is taken, so agents run on the user's Claude plan.
func (Harness) Providers() []ng.Provider {
	return []ng.Provider{{
		ID:         "anthropic",
		Directions: directions,
		Credential: "a token claude setup-token gives",
		Prefix:     "sk-ant-oat",
		Rest:       tokenRest,
	}}
}
