// Package brain keeps this Mac's copy of the shared brain.
package brain

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// Git is the git program, acting on the clone at dir.
type Git interface {
	// Origin reports whether anything is at dir, and the address it was cloned from, empty when it is no clone.
	Origin(ctx context.Context, dir string) (origin string, occupied bool, err error)
	Clone(ctx context.Context, repo, dir string) error
	Fetch(ctx context.Context, dir string) error
	// FastForward's refusal is git's reason when local commits or edits are in the way, and nothing changed.
	FastForward(ctx context.Context, dir string) (refusal string, err error)
	Head(ctx context.Context, dir string) (commit string, err error)
}

// Sync brings the clone of the brain up to date with the shared repo.
type Sync struct {
	Git Git
}

// SyncInput is where the brain comes from and where its clone lives.
type SyncInput struct {
	Repo string
	Dir  string
}

// SyncResult is one run of sync.
type SyncResult struct {
	Repo   string
	Dir    string
	Cloned bool
	// Before is the commit the clone was at, and is empty when this run cloned it.
	Before string
	After  string
	// Diagnostics is why the clone was left as it was, and is empty when it was synced.
	Diagnostics []ng.Diagnostic
}

// Run clones the brain when in.Dir holds nothing, and otherwise fetches and fast-forwards the clone there.
// A clone it must not touch is a diagnostic in the result; the error is for a failure it cannot explain.
func (s Sync) Run(ctx context.Context, in SyncInput) (SyncResult, error) {
	if in.Repo == "" || in.Dir == "" {
		return SyncResult{}, errors.New("sync: the brain's repo and directory are not set")
	}
	result := SyncResult{Repo: in.Repo, Dir: in.Dir}
	origin, occupied, err := s.Git.Origin(ctx, in.Dir)
	if err != nil {
		return SyncResult{}, fmt.Errorf("sync: %w", err)
	}
	switch {
	case !occupied:
		if err := s.Git.Clone(ctx, in.Repo, in.Dir); err != nil {
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		}
		result.Cloned = true
	case origin != in.Repo:
		result.Diagnostics = []ng.Diagnostic{notAClone(in, origin)}
		return result, nil
	default:
		if result.Before, err = s.Git.Head(ctx, in.Dir); err != nil {
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		}
		if err := s.Git.Fetch(ctx, in.Dir); err != nil {
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		}
		refusal, err := s.Git.FastForward(ctx, in.Dir)
		switch {
		case err != nil:
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		case refusal != "":
			result.After = result.Before
			result.Diagnostics = []ng.Diagnostic{localWorkInTheWay(in.Dir, refusal)}
			return result, nil
		}
	}
	if result.After, err = s.Git.Head(ctx, in.Dir); err != nil {
		return SyncResult{}, fmt.Errorf("sync: %w", err)
	}
	return result, nil
}

func notAClone(in SyncInput, origin string) ng.Diagnostic {
	detail := "it is not a git clone with an origin"
	if origin != "" {
		detail = "it is a clone of " + withoutCredentials(origin)
	}
	return ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  in.Dir + " is not a clone of " + in.Repo,
		Detail:   detail,
	}
}

func localWorkInTheWay(dir, refusal string) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  dir + " has local changes and cannot be fast-forwarded",
		Detail:   refusal,
		Fix:      "git -C " + shellWord(dir) + " pull --rebase --autostash",
	}
}

// withoutCredentials drops the password or token a hand-made clone may carry in its address, so it is never printed.
// Over ssh the part before @ is a user name, such as git, and stays unless it also holds a password.
func withoutCredentials(address string) string {
	scheme, rest, isURL := strings.Cut(address, "://")
	prefix := scheme + "://"
	if !isURL {
		scheme, rest, prefix = "ssh", address, ""
	}
	at := strings.LastIndex(rest, "@")
	if at < 0 || strings.HasPrefix(address, "/") {
		return address
	}
	if strings.Contains(strings.ToLower(scheme), "ssh") && !strings.Contains(rest[:at], ":") {
		return address
	}
	return prefix + rest[at+1:]
}

func shellWord(text string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+=:,@", r)
	}
	if text != "" && !strings.ContainsFunc(text, func(r rune) bool { return !plain(r) }) {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}
