package gh

import (
	"context"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// Token is the token gh signs in to host with. host must have a repo host's shape, so it cannot read as an option.
func (c CLI) Token(ctx context.Context, host string) (ng.Secret, error) {
	result, err := c.runner.Run(ctx, "gh", "auth", "token", "--hostname", host)
	if err != nil {
		return ng.Secret{}, fmt.Errorf("read the gh token for %s: %w", host, result.Explain(err))
	}
	token := strings.TrimSpace(result.Stdout)
	if token == "" {
		return ng.Secret{}, fmt.Errorf("read the gh token for %s: gh printed none", host)
	}
	return ng.NewSecret(token), nil
}
