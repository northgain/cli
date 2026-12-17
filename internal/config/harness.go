package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

var (
	harnessesKey      = regexp.MustCompile(`^\s*harnesses\s*=`)
	defaultHarnessKey = regexp.MustCompile(`^\s*default_harness\s*=`)
	tableHeader       = regexp.MustCompile(`^\s*\[`)
	// valueEnd matches a key's line up to the end of a list or a one-line string, which is where a comment may follow.
	valueEnd = regexp.MustCompile(`^[^=]*=\s*(\[[^\]]*\]|"(\\.|[^"\\])*"|'[^']*')`)
)

// AddHarness adds id to the harnesses key of the settings file, and changes no other line.
// The file must be there and readable. A link is followed, so the file it points to is the one that changes.
func (f Files) AddHarness(ctx context.Context, id string) error {
	if !ng.IsHarnessID(id) {
		return fmt.Errorf("add the harness: %q is not a harness name", id)
	}
	return f.editHarnesses(ctx, "add the harness", func(ids []string) []string {
		if slices.Contains(ids, id) {
			return ids
		}
		return append(ids, id)
	})
}

// RemoveHarness takes every copy of id out of the harnesses key of the settings file, and changes no other line.
// Any ID the file holds can be removed, also one ng does not support. An ID the file does not hold changes nothing.
func (f Files) RemoveHarness(ctx context.Context, id string) error {
	return f.editHarnesses(ctx, "remove the harness", func(ids []string) []string {
		return slices.DeleteFunc(ids, func(listed string) bool { return listed == id })
	})
}

// SetDefaultHarness sets the default_harness key of the settings file to id, and changes no other line.
// An empty id leaves the file with no default.
func (f Files) SetDefaultHarness(ctx context.Context, id string) error {
	if id != "" && !ng.IsHarnessID(id) {
		return fmt.Errorf("set the default harness: %q is not a harness name", id)
	}
	return f.editLine(ctx, "set the default harness", defaultHarnessKey, func(s *settings) string {
		if s.DefaultHarness == id {
			return ""
		}
		s.DefaultHarness = id
		return "default_harness = " + strconv.Quote(id) + "\n"
	})
}

func (f Files) editHarnesses(ctx context.Context, doing string, edit func(ids []string) []string) error {
	return f.editLine(ctx, doing, harnessesKey, func(s *settings) string {
		ids := edit(slices.Clone(s.Harnesses))
		if slices.Equal(ids, s.Harnesses) {
			return ""
		}
		s.Harnesses = ids
		return harnessesLine(ids)
	})
}

// editLine changes one key above the first table of the settings file by replacing its one line, or adding it.
// Change makes the edit in the settings it is given and returns the key's new line, or nothing when it leaves them as they were, and then nothing is written.
func (f Files) editLine(ctx context.Context, doing string, key *regexp.Regexp, change func(s *settings) (line string)) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	if f.dir == "" {
		return errNoHome
	}
	path := filepath.Join(f.dir, settingsName)
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	want, err := f.parse(path, data)
	if err != nil {
		return err
	}
	line := change(&want)
	if line == "" {
		return nil
	}
	changed := withLine(string(data), key, line)
	// Reading the change back is what proves only the one line changed, whatever else the user wrote.
	after, err := f.parse(path, []byte(changed))
	if err != nil || !reflect.DeepEqual(want, after) {
		return fmt.Errorf("%s: ng could not %s by changing one line; set this line above the first table: %s", path, doing, strings.TrimSpace(line))
	}
	if err := replaceFile(target, []byte(changed), info.Mode().Perm()); err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	return nil
}

func harnessesLine(ids []string) string {
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		quoted = append(quoted, strconv.Quote(id))
	}
	return "harnesses = [" + strings.Join(quoted, ", ") + "]\n"
}

// withLine puts line in the place of the line key matches.
// A file with no such line gets it above the comments that introduce its first table, where a reader finds it.
func withLine(data string, key *regexp.Regexp, line string) string {
	lines := strings.SplitAfter(data, "\n")
	at := len(lines)
	for i, l := range lines {
		if tableHeader.MatchString(l) {
			at = i
			break
		}
		if key.MatchString(l) {
			lines[i] = withComment(line, l)
			return strings.Join(lines, "")
		}
	}
	if at == len(lines) {
		if data != "" && !strings.HasSuffix(data, "\n") {
			data += "\n"
		}
		return data + line
	}
	for at > 0 && strings.HasPrefix(strings.TrimSpace(lines[at-1]), "#") {
		at--
	}
	return strings.Join(lines[:at], "") + line + "\n" + strings.Join(lines[at:], "")
}

// withComment keeps the comment the user wrote after the value on the line it replaces.
func withComment(line, replaced string) string {
	end := valueEnd.FindStringIndex(replaced)
	if end == nil {
		return line
	}
	rest := strings.TrimRight(replaced[end[1]:], "\n")
	if !strings.HasPrefix(strings.TrimSpace(rest), "#") {
		return line
	}
	return strings.TrimSuffix(line, "\n") + rest + "\n"
}

// replaceFile puts data at path through a temporary file, so an interrupted write never leaves half a file.
func replaceFile(path string, data []byte, mode os.FileMode) error {
	temporary, err := writeTemporary(path, data, mode)
	if err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary) //nolint:errcheck // the rename's own failure is the one worth reporting
		return err               //nolint:wrapcheck // the caller says what was being written
	}
	return nil
}

// writeTemporary writes data to a new file beside path and returns its name, so the caller can move it into place whole.
// It leaves nothing behind when it fails.
func writeTemporary(path string, data []byte, mode os.FileMode) (name string, err error) {
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return "", err //nolint:wrapcheck // the caller says what was being written
	}
	defer func() {
		if err != nil {
			_ = temporary.Close()           //nolint:errcheck // the first failure is the one worth reporting
			_ = os.Remove(temporary.Name()) //nolint:errcheck // the first failure is the one worth reporting
		}
	}()
	if _, err := temporary.Write(data); err != nil {
		return "", err //nolint:wrapcheck // the caller says what was being written
	}
	if err := temporary.Chmod(mode); err != nil {
		return "", err //nolint:wrapcheck // the caller says what was being written
	}
	if err := temporary.Close(); err != nil {
		return "", err //nolint:wrapcheck // the caller says what was being written
	}
	return temporary.Name(), nil
}
