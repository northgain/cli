package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

const brainTable = "brain"

// Brain is the [brain] table of the settings file.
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
	var brain Brain
	source := "the default config"
	if err := brain.read(source, defaultSettings); err != nil {
		return Brain{}, err
	}
	if f.dir != "" {
		path := filepath.Join(f.dir, settingsName)
		data, err := os.ReadFile(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return Brain{}, fmt.Errorf("read config: %w", err)
		default:
			source = path
			if err := brain.read(path, data); err != nil {
				return Brain{}, err
			}
		}
	}
	if err := brain.check(); err != nil {
		return Brain{}, fmt.Errorf("%s: [brain] %w", source, err)
	}
	if err := brain.resolveDir(home); err != nil {
		return Brain{}, fmt.Errorf("%s: [brain] %w", source, err)
	}
	return brain, nil
}

func (b *Brain) read(source string, data []byte) error {
	table, err := readTable(data, brainTable)
	if err != nil {
		return fmt.Errorf("%s %w", source, err)
	}
	for _, value := range table {
		var err error
		switch value.key {
		case "repo":
			b.Repo, err = value.text()
		case "dir":
			b.Dir, err = value.text()
		case "fetch_minutes":
			b.FetchMinutes, err = value.number()
		case "fade_min_days":
			b.Fade.MinDays, err = value.number()
		case "fade_max_days":
			b.Fade.MaxDays, err = value.number()
		default:
			err = errors.New("is not a key ng knows")
		}
		if err != nil {
			return fmt.Errorf("%s line %d: %s %w", source, value.line, value.key, err)
		}
	}
	return nil
}

func (b *Brain) check() error {
	switch {
	case b.Repo == "" || strings.HasPrefix(b.Repo, "-"):
		return fmt.Errorf("repo must be the address of a git repo, not %q", b.Repo)
	case holdsCredentials(b.Repo):
		return errors.New("repo must not hold a user name, password or token; git's credential helper supplies them")
	// Git records a relative path as an absolute one, so the clone would never match its own setting again.
	case !strings.Contains(b.Repo, ":") && !filepath.IsAbs(b.Repo):
		return fmt.Errorf("repo must be a URL or an absolute path, not %q", b.Repo)
	case b.FetchMinutes < 1:
		return fmt.Errorf("fetch_minutes must be 1 or more, not %d", b.FetchMinutes)
	case b.Fade.MinDays < 0:
		return fmt.Errorf("fade_min_days (%d) and fade_max_days (%d) must not be negative", b.Fade.MinDays, b.Fade.MaxDays)
	case b.Fade.MinDays > b.Fade.MaxDays:
		return fmt.Errorf("fade_min_days (%d) must not be greater than fade_max_days (%d)", b.Fade.MinDays, b.Fade.MaxDays)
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

func (b *Brain) resolveDir(home string) error {
	if rest, underHome := strings.CutPrefix(b.Dir, "~/"); underHome {
		if home == "" {
			return fmt.Errorf("dir is %q and the home directory is not known", b.Dir)
		}
		b.Dir = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(b.Dir) {
		return fmt.Errorf("dir must be an absolute path or start with ~/, not %q", b.Dir)
	}
	b.Dir = filepath.Clean(b.Dir)
	return nil
}

type setting struct {
	key    string
	raw    string
	quoted bool
	line   int
}

func (s setting) text() (string, error) {
	if !s.quoted {
		return "", fmt.Errorf("must be text in quotes, not %s", s.raw)
	}
	return s.raw, nil
}

func (s setting) number() (int, error) {
	n, err := strconv.Atoi(s.raw)
	if s.quoted || err != nil {
		return 0, fmt.Errorf("must be a whole number, not %q", s.raw)
	}
	return n, nil
}

// readTable reads the keys of one table of a TOML file, in the order they were written.
// It knows single-line text and whole numbers, which is all ng's settings use, and refuses any other value in that table.
func readTable(data []byte, name string) ([]setting, error) {
	var found []setting
	inTable := false
	number := 0
	for line := range strings.Lines(string(data)) {
		number++
		line = strings.TrimSpace(line)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "["):
			header, _, _ := strings.Cut(line, "#")
			header = strings.TrimSpace(header)
			switch {
			case strings.HasSuffix(header, "]"):
				inTable = strings.TrimSpace(header[1:len(header)-1]) == name
			case inTable:
				return nil, fmt.Errorf("line %d: the table name has no closing ]", number)
			}
			// In another table a line that opens with [ may be a row of a list, which is not ng's to judge.
			continue
		case !inTable:
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("line %d: want key = value", number)
		}
		if slices.ContainsFunc(found, func(earlier setting) bool { return earlier.key == key }) {
			return nil, fmt.Errorf("line %d: %s is set twice", number, key)
		}
		read, err := readValue(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("line %d: %s %w", number, key, err)
		}
		read.key, read.line = key, number
		found = append(found, read)
	}
	return found, nil
}

func readValue(value string) (setting, error) {
	var read setting
	rest := ""
	switch {
	case strings.HasPrefix(value, `"`):
		quoted, err := strconv.QuotedPrefix(value)
		if err != nil {
			return setting{}, errors.New("has text with no closing quote")
		}
		if read.raw, err = strconv.Unquote(quoted); err != nil {
			return setting{}, errors.New("has text ng cannot read")
		}
		read.quoted, rest = true, value[len(quoted):]
	case strings.HasPrefix(value, "'"):
		end := strings.Index(value[1:], "'")
		if end < 0 {
			return setting{}, errors.New("has text with no closing quote")
		}
		read.raw, read.quoted, rest = value[1:end+1], true, value[end+2:]
	default:
		bare, _, _ := strings.Cut(value, "#")
		read.raw = strings.TrimSpace(bare)
	}
	if rest = strings.TrimSpace(rest); rest != "" && !strings.HasPrefix(rest, "#") {
		return setting{}, fmt.Errorf("has %q after its value", rest)
	}
	return read, nil
}
