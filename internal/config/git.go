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

// identity is the name and email as an agent commits with them. Blank space alone is no name, as in this Mac's git config, which git trims.
func (g gitSettings) identity() ng.GitIdentity {
	return ng.GitIdentity{Name: strings.TrimSpace(g.Name), Email: strings.TrimSpace(g.Email)}
}

func (g gitSettings) check() error {
	identity := g.identity()
	for _, field := range []struct{ key, value string }{{"name", identity.Name}, {"email", identity.Email}} {
		if !ng.IsGitIdentityText(field.value) {
			return fmt.Errorf("%s must be one line of text, with no control characters", field.key)
		}
	}
	return nil
}
