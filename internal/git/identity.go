package git

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// outsideRepos is where git reads the global config from, so an includeIf that matches a repo or branch matches the same whatever folder ng runs in.
const outsideRepos = "/"

// Identity is the name and email of this Mac's global git config, and of the files it includes, either empty when it sets none.
func (c CLI) Identity(ctx context.Context) (ng.GitIdentity, error) {
	name, err := c.configValue(ctx, outsideRepos, ng.GitNameKey, "--global", "--includes")
	if err != nil {
		return ng.GitIdentity{}, err
	}
	email, err := c.configValue(ctx, outsideRepos, ng.GitEmailKey, "--global", "--includes")
	if err != nil {
		return ng.GitIdentity{}, err
	}
	return ng.GitIdentity{Name: name, Email: email}, nil
}
