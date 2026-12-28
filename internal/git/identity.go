package git

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// Identity is the name and email of this Mac's global git config, and of the files it includes, either empty when it sets none.
func (c CLI) Identity(ctx context.Context) (ng.GitIdentity, error) {
	name, _, err := c.configValue(ctx, "config", "--global", "--includes", "--get", ng.GitNameKey)
	if err != nil {
		return ng.GitIdentity{}, err
	}
	email, _, err := c.configValue(ctx, "config", "--global", "--includes", "--get", ng.GitEmailKey)
	if err != nil {
		return ng.GitIdentity{}, err
	}
	return ng.GitIdentity{Name: name, Email: email}, nil
}
