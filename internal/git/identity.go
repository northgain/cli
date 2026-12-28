package git

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// Identity is the name and email of this Mac's global git config, and of the files it includes, either empty when it sets none.
func (c CLI) Identity(ctx context.Context) (ng.GitIdentity, error) {
	name, err := c.configValue(ctx, "--global", ng.GitNameKey)
	if err != nil {
		return ng.GitIdentity{}, err
	}
	email, err := c.configValue(ctx, "--global", ng.GitEmailKey)
	if err != nil {
		return ng.GitIdentity{}, err
	}
	return ng.GitIdentity{Name: name, Email: email}, nil
}
