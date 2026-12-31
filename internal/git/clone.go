// Package git drives the git command line.
package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/northgain/cli/internal/command"
)

const mergeVerb = "merge --ff-only"

type runner interface {
	RunWithOptions(ctx context.Context, opts command.Options, name string, args ...string) (command.Result, error)
}

// localEnv names the variables that pick the repo git acts on, as git rev-parse --local-env-vars lists them.
// A git hook sets them, and git obeys them over -C.
func localEnv() []string {
	return []string{
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
		"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
		"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX", "GIT_SHALLOW_FILE",
		"GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM",
	}
}

// CLI is the git program on this Mac.
type CLI struct {
	runner runner
}

// New returns a CLI that starts git through r.
func New(r runner) CLI {
	return CLI{runner: r}
}

// run starts git on only the repo its arguments name, and never lets it stop to ask for an HTTPS password.
func (c CLI) run(ctx context.Context, args ...string) (command.Result, error) {
	return c.runWithOptions(ctx, command.Options{}, args...)
}

func (c CLI) runWithOptions(ctx context.Context, opts command.Options, args ...string) (command.Result, error) {
	opts.Env, opts.Unset = map[string]string{"GIT_TERMINAL_PROMPT": "0"}, localEnv()
	return c.runner.RunWithOptions(ctx, opts, "git", args...) //nolint:wrapcheck // each caller says which git command failed
}

// Origin reports whether anything is at dir, and the address the clone there came from.
// The address is empty when what is there is not the top of a clone with an origin.
func (c CLI) Origin(ctx context.Context, dir string) (origin string, occupied bool, err error) {
	// Only the top of a clone has its .git right here.
	return c.origin(ctx, dir, top{args: []string{"--git-dir", "--is-bare-repository"}, want: ".git\nfalse"})
}

// CheckoutOrigin is Origin for the top of a clone or of a worktree, whose .git is a file naming the clone's.
// Its caller knows a checkout is there, so git refusing to read it, as it does one another user owns, is an error.
func (c CLI) CheckoutOrigin(ctx context.Context, dir string) (origin string, occupied bool, err error) {
	// Only the top of a work tree is in one with no prefix.
	return c.origin(ctx, dir, top{args: []string{"--is-inside-work-tree", "--show-prefix"}, want: "true", mustRead: true})
}

// MirrorOrigin is Origin for a mirror, which is a bare repo with no checkout.
func (c CLI) MirrorOrigin(ctx context.Context, dir string) (origin string, occupied bool, err error) {
	// Only the top of a bare repo is its own git directory.
	return c.origin(ctx, dir, top{args: []string{"--git-dir", "--is-bare-repository"}, want: ".\ntrue"})
}

// top is how origin asks git rev-parse whether dir is the top it should be: with args, which git answers with want there,
// since inside another repo git answers for that repo. With mustRead, git refusing to answer is an error, not "no clone".
type top struct {
	args     []string
	want     string
	mustRead bool
}

func (c CLI) origin(ctx context.Context, dir string, t top) (origin string, occupied bool, err error) {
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

	var exit *command.ExitError
	result, err := c.run(ctx, append([]string{"-C", dir, "rev-parse"}, t.args...)...)
	switch {
	case errors.As(err, &exit) && t.mustRead:
		return "", true, fmt.Errorf("git rev-parse: %w", result.Explain(err))
	case errors.As(err, &exit):
		return "", true, nil
	case err != nil:
		return "", false, fmt.Errorf("git rev-parse: %w", err)
	case strings.TrimSpace(result.Stdout) != t.want:
		return "", true, nil
	}

	origin, err = c.configValue(ctx, dir, "remote.origin.url", "--local")
	if err != nil {
		return "", false, err
	}
	return origin, true, nil
}

// configValue is key as git config reads it in dir with the scope flags, such as --local or --global, and is empty when that config does not set it,
// which git says by exiting 1.
func (c CLI) configValue(ctx context.Context, dir, key string, scope ...string) (string, error) {
	args := slices.Concat([]string{"-C", dir, "config"}, scope, []string{"--get", key})
	result, err := c.run(ctx, args...)
	var exit *command.ExitError
	switch {
	case errors.As(err, &exit) && exit.Code == 1:
		return "", nil
	case err != nil:
		return "", failure("config", result, err)
	}
	return strings.TrimSpace(result.Stdout), nil
}

// Clone copies repo into dir, which must hold nothing. The clone is the user's alone to read.
func (c CLI) Clone(ctx context.Context, repo, dir string) error {
	return c.clone(ctx, repo, dir)
}

// Mirror is Clone for a mirror: a bare copy of every branch and tag, with no checkout, that agents clone from.
func (c CLI) Mirror(ctx context.Context, repo, dir string) error {
	return c.clone(ctx, repo, dir, "--mirror")
}

func (c CLI) clone(ctx context.Context, repo, dir string, flags ...string) (err error) {
	// A link to an empty directory is cloned into where it points, and the link stays.
	if target, err := filepath.EvalSymlinks(dir); err == nil {
		dir = target
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("make room for the clone: %w", err)
	}
	// A clone that is cut short must not be left where the next run would take it for a whole one.
	unfinished, err := os.MkdirTemp(parent, "."+filepath.Base(dir)+".clone-*")
	if err != nil {
		return fmt.Errorf("make room for the clone: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(unfinished) //nolint:errcheck // the clone's own failure is the one worth reporting
		}
	}()
	args := slices.Concat([]string{"clone", "--quiet"}, flags, []string{"--", repo, unfinished})
	if result, err := c.run(ctx, args...); err != nil {
		return failure("clone", result, err)
	}
	// Rename refuses a directory that is there, and removing it fails unless it is empty.
	if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("put the clone in place: %w", err)
	}
	if err := os.Rename(unfinished, dir); err != nil {
		return fmt.Errorf("put the clone in place: %w", err)
	}
	return nil
}

// Fetch downloads what origin has and leaves the checkout alone. A branch origin deleted is deleted here too.
func (c CLI) Fetch(ctx context.Context, dir string) error {
	result, err := c.run(ctx, "-C", dir, "fetch", "--quiet", "--prune", "origin")
	if err != nil {
		return failure("fetch", result, err)
	}
	return nil
}

// FastForward moves the checkout to what was fetched, and changes nothing when it cannot.
// Refusal is git's reason when local commits or edits are in the way; any other failure is the error.
func (c CLI) FastForward(ctx context.Context, dir string) (refusal string, err error) {
	// Without the advice, the first line git writes is a hint and not the reason.
	merged, err := c.run(ctx, "-C", dir, "-c", "advice.diverging=false", "merge", "--quiet", "--ff-only", "@{upstream}")
	var exit *command.ExitError
	switch {
	case err == nil:
		return "", nil
	case !errors.As(err, &exit):
		return "", failure(mergeVerb, merged, err)
	}
	// The files git names come after its first line, so the reason is all of what it wrote.
	reason := strings.Join(strings.Fields(merged.Stderr), " ")
	if reason == "" {
		reason = exit.Error()
	}
	inTheWay, err := c.localWorkInTheWay(ctx, dir)
	switch {
	case err != nil:
		return "", err
	case inTheWay:
		return reason, nil
	}
	return "", fmt.Errorf("git %s: %s", mergeVerb, reason)
}

// localWorkInTheWay reports whether the clone has a commit upstream lacks, or an edit to a file upstream changed.
func (c CLI) localWorkInTheWay(ctx context.Context, dir string) (bool, error) {
	result, err := c.run(ctx, "-C", dir, "merge-base", "--is-ancestor", "HEAD", "@{upstream}")
	var exit *command.ExitError
	switch {
	case errors.As(err, &exit) && exit.Code == 1:
		return true, nil
	case err != nil:
		return false, failure("merge-base", result, err)
	}
	edited, err := c.changedFiles(ctx, dir, "HEAD")
	if err != nil {
		return false, err
	}
	// An edit that was staged and then undone in the checkout shows only against the index.
	staged, err := c.changedFiles(ctx, dir, "--cached", "HEAD")
	if err != nil {
		return false, err
	}
	incoming, err := c.changedFiles(ctx, dir, "HEAD", "@{upstream}")
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(append(edited, staged...), func(file string) bool { return slices.Contains(incoming, file) }), nil
}

func (c CLI) changedFiles(ctx context.Context, dir string, commits ...string) ([]string, error) {
	// A rename is listed under both names, since an edit to either one is in the way.
	args := append([]string{"-C", dir, "diff", "--name-only", "--no-renames"}, commits...)
	result, err := c.run(ctx, args...)
	if err != nil {
		return nil, failure("diff", result, err)
	}
	var files []string
	for line := range strings.Lines(result.Stdout) {
		if file := strings.TrimRight(line, "\r\n"); file != "" {
			files = append(files, file)
		}
	}
	return files, nil
}

// Head returns the commit the clone at dir is on.
func (c CLI) Head(ctx context.Context, dir string) (string, error) {
	result, err := c.run(ctx, "-C", dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", failure("rev-parse HEAD", result, err)
	}
	return strings.TrimSpace(result.Stdout), nil
}

func failure(verb string, result command.Result, err error) error {
	return fmt.Errorf("git %s: %w", verb, result.Explain(err))
}
