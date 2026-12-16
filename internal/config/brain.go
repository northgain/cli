package config

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// brainSettings is the [brain] table as the settings file writes it.
type brainSettings struct {
	Repo         string `toml:"repo"`
	Dir          string `toml:"dir"`
	FetchMinutes int    `toml:"fetch_minutes"`
	FadeMinDays  int    `toml:"fade_min_days"`
	FadeMaxDays  int    `toml:"fade_max_days"`
}

// Brain is the brain's settings, ready to use.
type Brain struct {
	// Repo is the address the brain is cloned from.
	Repo string
	// Dir is the absolute path of the clone.
	Dir          string
	FetchMinutes int
	Fade         ng.Fade
}

// Brain reads the brain's settings. A key the settings file does not set keeps the value of the file ng ships.
// A dir under ~ is under home.
func (f Files) Brain(ctx context.Context, home string) (Brain, error) {
	if err := ctx.Err(); err != nil {
		return Brain{}, fmt.Errorf("read config: %w", err)
	}
	source, typed, err := f.settings()
	if err != nil {
		return Brain{}, err
	}
	dir, err := resolveDir(typed.Brain.Dir, home)
	if err != nil {
		return Brain{}, brainError(source, err)
	}
	return Brain{
		Repo:         typed.Brain.Repo,
		Dir:          dir,
		FetchMinutes: typed.Brain.FetchMinutes,
		Fade:         ng.Fade{MinDays: typed.Brain.FadeMinDays, MaxDays: typed.Brain.FadeMaxDays},
	}, nil
}

// settings returns the user's settings and where they came from, or the ones ng ships when there is no file.
func (f Files) settings() (source string, typed settings, err error) {
	if f.dir != "" {
		path := filepath.Join(f.dir, settingsName)
		exists, err := isThere(path)
		switch {
		case err != nil:
			return "", settings{}, err
		case exists:
			typed, err := read(path)
			return path, typed, err
		}
	}
	typed, err = shipped()
	return shippedName, typed, err
}

func brainError(source string, err error) error {
	return fmt.Errorf("%s: [brain] %w", source, err)
}

// check never repeats a value it refuses: a mistyped address is where a pasted token ends up.
func (b brainSettings) check() error {
	switch {
	case b.Repo == "" || b.Repo != strings.TrimSpace(b.Repo) || strings.HasPrefix(b.Repo, "-"):
		return errors.New("repo must be the address of a git repo")
	case holdsCredentials(b.Repo):
		return errors.New("repo must not hold a password or token; git's credential helper supplies them")
	// Git records a relative path as an absolute one, so the clone would never match its own setting again.
	case !strings.Contains(b.Repo, ":") && !filepath.IsAbs(b.Repo):
		return errors.New("repo must be a URL, an ssh address or an absolute path")
	case !strings.HasPrefix(b.Dir, "~/") && !filepath.IsAbs(b.Dir):
		return errors.New("dir must be an absolute path or start with ~/")
	case b.FetchMinutes < 1:
		return fmt.Errorf("fetch_minutes must be 1 or more, not %d", b.FetchMinutes)
	case b.FadeMinDays < 0:
		return fmt.Errorf("fade_min_days (%d) and fade_max_days (%d) must not be negative", b.FadeMinDays, b.FadeMaxDays)
	case b.FadeMinDays > b.FadeMaxDays:
		return fmt.Errorf("fade_min_days (%d) must not be greater than fade_max_days (%d)", b.FadeMinDays, b.FadeMaxDays)
	}
	return nil
}

// An address is printed and passed to git as an argument, where any user of this Mac can read it.
// It is read as text, because an address a URL parser refuses can still carry a password.
func holdsCredentials(address string) bool {
	scheme, rest, isURL := strings.Cut(address, "://")
	if !isURL {
		scheme, rest = "ssh", address
	}
	at := strings.LastIndex(rest, "@")
	if at < 0 || filepath.IsAbs(address) {
		return false
	}
	// Over ssh the part before @ is a user name, such as git, unless it also holds a password.
	return !strings.Contains(strings.ToLower(scheme), "ssh") || strings.Contains(rest[:at], ":")
}

func resolveDir(dir, home string) (string, error) {
	rest, underHome := strings.CutPrefix(dir, "~/")
	switch {
	case !underHome:
		return filepath.Clean(dir), nil
	case home == "":
		return "", errors.New("dir is under ~ and the home directory is not known")
	}
	return filepath.Join(home, rest), nil
}
