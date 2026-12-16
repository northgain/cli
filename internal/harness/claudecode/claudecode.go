// Package claudecode is the Claude Code harness.
package claudecode

import (
	"context"
	"errors"
	"io"
	"regexp"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	id      = "claude-code"
	name    = "Claude Code"
	program = "claude"
	// Claude Code sets this in its own sessions, and its sign-in refuses to run where it is set.
	sessionVariable = "CLAUDECODE"
	// Output that has been quiet this long is a whole screen, so what it says can be read.
	settle = 300 * time.Millisecond
)

// tokenShape is the shape of a token claude setup-token gives.
const tokenShape = `sk-ant-oat[0-9]+-[A-Za-z0-9_-]+`

var (
	tokenPattern      = regexp.MustCompile(tokenShape)
	credentialPattern = regexp.MustCompile(`^` + tokenShape + `$`)
)

type runner interface {
	StartTerminal(ctx context.Context, unset command.Unset, name string, args ...string) (*command.Terminal, error)
}

type terminal interface {
	io.ReadWriter
	Wait() error
}

// Harness is Claude Code.
type Harness struct {
	start  func(ctx context.Context) (terminal, error)
	settle time.Duration
}

// New returns the Claude Code harness, which starts its programs through r.
func New(r runner) Harness {
	return Harness{
		start: func(ctx context.Context) (terminal, error) {
			started, err := r.StartTerminal(ctx, command.Unset{sessionVariable}, program, "setup-token")
			if err != nil {
				return nil, err //nolint:wrapcheck // SignIn says what was being done
			}
			return started, nil
		},
		settle: settle,
	}
}

// ID names Claude Code in config.toml and in the Keychain.
func (Harness) ID() string { return id }

// Name is how Claude Code is shown to the user.
func (Harness) Name() string { return name }

// CheckCredential says why credential is not a token claude setup-token gives.
func (Harness) CheckCredential(credential ng.Secret) error {
	if !credentialPattern.MatchString(credential.Reveal()) {
		return errors.New("the stored token is not one claude setup-token gives: it starts with sk-ant-oat and holds only letters, digits, - and _")
	}
	return nil
}
