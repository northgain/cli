package config

import (
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// gitSettings is the name and email agents that clone a repo commit with. This Mac's git config gives either one left out.
type gitSettings struct {
	Name  string `toml:"name"`
	Email string `toml:"email"`
}

func (g gitSettings) check() error {
	for _, field := range []struct{ key, value string }{{"name", g.Name}, {"email", g.Email}} {
		if !ng.IsGitIdentityText(strings.TrimSpace(field.value)) {
			return fmt.Errorf("%s must be one line of text, with no control characters", field.key)
		}
	}
	return nil
}
