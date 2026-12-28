package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// Identity is the name and email of this Mac's global git config, either empty when it sets none.
func (c CLI) Identity(ctx context.Context) (ng.GitIdentity, error) {
	name, err := c.globalValue(ctx, "user.name")
	if err != nil {
		return ng.GitIdentity{}, err
	}
	email, err := c.globalValue(ctx, "user.email")
	if err != nil {
		return ng.GitIdentity{}, err
	}
	return ng.GitIdentity{Name: name, Email: email}, nil
}

// globalValue is empty when the global config does not set key, which git config says by exiting 1.
func (c CLI) globalValue(ctx context.Context, key string) (string, error) {
	result, err := c.run(ctx, "config", "--global", "--get", key)
	var exit *command.ExitError
	switch {
	case errors.As(err, &exit) && exit.Code == 1:
		return "", nil
	case err != nil:
		return "", fmt.Errorf("read %s from the global git config: %w", key, result.Explain(err))
	}
	return strings.TrimSuffix(result.Stdout, "\n"), nil
}
