// Package git drives the git command line.
package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/northgain/cli/internal/command"
)

type runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// CLI is the git program on this Mac.
type CLI struct {
	runner runner
}

// New returns a CLI that starts git through r.
func New(r runner) CLI {
	return CLI{runner: r}
}

// Origin reports whether anything is at dir, and the address the clone there came from.
// The address is empty when what is there is not the top of a clone with an origin.
func (c CLI) Origin(ctx context.Context, dir string) (origin string, occupied bool, err error) {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", false, nil
	case err != nil:
		if info, statErr := os.Stat(dir); statErr == nil && !info.IsDir() {
			return "", true, nil
		}
		return "", false, fmt.Errorf("look in %s: %w", dir, err)
	case len(entries) == 0:
		return "", false, nil
	}

	// Inside another repo git answers for that repo; only the top of a clone has its .git right here.
	var exit *command.ExitError
	result, err := c.runner.Run(ctx, "git", "-C", dir, "rev-parse", "--git-dir")
	switch {
	case errors.As(err, &exit):
		return "", true, nil
	case err != nil:
		return "", false, fmt.Errorf("git rev-parse: %w", err)
	case strings.TrimSpace(result.Stdout) != ".git":
		return "", true, nil
	}

	result, err = c.runner.Run(ctx, "git", "-C", dir, "config", "--local", "--get", "remote.origin.url")
	switch {
	case errors.As(err, &exit) && exit.Code == 1:
		return "", true, nil
	case err != nil:
		return "", false, failure("config", result, err)
	}
	return strings.TrimSpace(result.Stdout), true, nil
}

// Clone copies repo into dir, which must hold nothing.
func (c CLI) Clone(ctx context.Context, repo, dir string) error {
	// The brain is a private repo, so the directory made for it is the user's alone.
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return fmt.Errorf("make room for the clone: %w", err)
	}
	result, err := c.runner.Run(ctx, "git", "clone", "--quiet", "--", repo, dir)
	if err != nil {
		return failure("clone", result, err)
	}
	return nil
}

// Fetch downloads what origin has and leaves the checkout alone.
func (c CLI) Fetch(ctx context.Context, dir string) error {
	result, err := c.runner.Run(ctx, "git", "-C", dir, "fetch", "--quiet", "origin")
	if err != nil {
		return failure("fetch", result, err)
	}
	return nil
}

// FastForward moves the checkout to what was fetched, and fails without changing it when local work is in the way.
func (c CLI) FastForward(ctx context.Context, dir string) error {
	// Without the advice, the first line git writes is a hint and not the reason.
	result, err := c.runner.Run(ctx, "git", "-C", dir, "-c", "advice.diverging=false", "merge", "--quiet", "--ff-only", "@{upstream}")
	if err != nil {
		return failure("merge --ff-only", result, err)
	}
	return nil
}

// Head returns the commit the clone at dir is on.
func (c CLI) Head(ctx context.Context, dir string) (string, error) {
	result, err := c.runner.Run(ctx, "git", "-C", dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", failure("rev-parse HEAD", result, err)
	}
	return strings.TrimSpace(result.Stdout), nil
}

// failure keeps git's own complaint when it ran and refused, and the cause when it could not run.
func failure(verb string, result command.Result, err error) error {
	var exit *command.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("git %s: %s", verb, result.Complaint(exit))
	}
	return fmt.Errorf("git %s: %w", verb, err)
}
