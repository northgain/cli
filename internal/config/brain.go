package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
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
	source := "the config ng ships"
	typed, err := shipped()
	if err != nil {
		return Brain{}, err
	}
	if f.dir != "" {
		path := filepath.Join(f.dir, settingsName)
		if _, statErr := os.Stat(path); !errors.Is(statErr, fs.ErrNotExist) {
			source = path
			if typed, err = read(path); err != nil {
				return Brain{}, err
			}
		}
	}
	dir, err := resolveDir(typed.Brain.Dir, home)
	if err != nil {
		return Brain{}, fmt.Errorf("%s: [brain] %w", source, err)
	}
	return Brain{
		Repo:         typed.Brain.Repo,
		Dir:          dir,
		FetchMinutes: typed.Brain.FetchMinutes,
		Fade:         ng.Fade{MinDays: typed.Brain.FadeMinDays, MaxDays: typed.Brain.FadeMaxDays},
	}, nil
}

func (b brainSettings) check() error {
	switch {
	case b.Repo == "" || strings.HasPrefix(b.Repo, "-"):
		return fmt.Errorf("repo must be the address of a git repo, not %q", b.Repo)
	case holdsCredentials(b.Repo):
		return errors.New("repo must not hold a user name, password or token; git's credential helper supplies them")
	// Git records a relative path as an absolute one, so the clone would never match its own setting again.
	case !strings.Contains(b.Repo, ":") && !filepath.IsAbs(b.Repo):
		return fmt.Errorf("repo must be a URL or an absolute path, not %q", b.Repo)
	case !strings.HasPrefix(b.Dir, "~/") && !filepath.IsAbs(b.Dir):
		return fmt.Errorf("dir must be an absolute path or start with ~/, not %q", b.Dir)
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
	for _, scheme := range []string{"http://", "https://"} {
		if rest, ok := strings.CutPrefix(strings.ToLower(address), scheme); ok {
			host, _, _ := strings.Cut(rest, "/")
			return strings.Contains(host, "@")
		}
	}
	return false
}

func resolveDir(dir, home string) (string, error) {
	rest, underHome := strings.CutPrefix(dir, "~/")
	switch {
	case !underHome:
		return filepath.Clean(dir), nil
	case home == "":
		return "", fmt.Errorf("dir is %q and the home directory is not known", dir)
	}
	return filepath.Join(home, rest), nil
}
