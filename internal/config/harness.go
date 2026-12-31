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

// keyLine is the new line of one key above the first table of the settings file.
type keyLine struct {
	key  *regexp.Regexp
	line string
}

// edit is one change to the settings file: the keys whose lines it replaces or adds, and the tables it adds to its end.
type edit struct {
	keys   []keyLine
	tables []string
}

// AddHarness adds id to the harnesses key of the settings file, names it in the default_harness key when asDefault is set,
// and changes no other line. Both lines go in one write. The file must be there and readable.
// A link is followed, so the file it points to is the one that changes.
func (f Files) AddHarness(ctx context.Context, id string, asDefault bool) error {
	if !ng.IsHarnessID(id) {
		return fmt.Errorf("add the harness: %q is not a harness name", id)
	}
	return f.editLines(ctx, "add the harness", func(s *settings) (edit, error) {
		var change edit
		if !slices.Contains(s.Harnesses, id) {
			s.Harnesses = append(slices.Clone(s.Harnesses), id)
			change.keys = append(change.keys, keyLine{harnessesKey, harnessesLine(s.Harnesses)})
		}
		if asDefault && s.DefaultHarness != id {
			s.DefaultHarness = id
			change.keys = append(change.keys, defaultHarnessLine(id))
		}
		return change, nil
	})
}

// RemoveHarness takes every copy of id out of the harnesses key of the settings file, and changes no other line.
// Any ID the file holds can be removed, also one ng does not support. An ID the file does not hold changes nothing.
func (f Files) RemoveHarness(ctx context.Context, id string) error {
	return f.editLines(ctx, "remove the harness", func(s *settings) (edit, error) {
		if !slices.Contains(s.Harnesses, id) {
			return edit{}, nil
		}
		s.Harnesses = slices.DeleteFunc(slices.Clone(s.Harnesses), func(listed string) bool { return listed == id })
		return edit{keys: []keyLine{{harnessesKey, harnessesLine(s.Harnesses)}}}, nil
	})
}

// SetDefaultHarness sets the default_harness key of the settings file to id, and changes no other line.
// An empty id leaves the file with no default.
func (f Files) SetDefaultHarness(ctx context.Context, id string) error {
	if id != "" && !ng.IsHarnessID(id) {
		return fmt.Errorf("set the default harness: %q is not a harness name", id)
	}
	return f.editLines(ctx, "set the default harness", func(s *settings) (edit, error) {
		if s.DefaultHarness == id {
			return edit{}, nil
		}
		s.DefaultHarness = id
		return edit{keys: []keyLine{defaultHarnessLine(id)}}, nil
	})
}

// editLines changes keys above the first table of the settings file by replacing each one's line, or adding it,
// and adds tables to its end, in one write.
// Change makes the edit in the settings it is given and returns the edit to the file, which is empty when it leaves them as they were,
// and then nothing is written.
func (f Files) editLines(ctx context.Context, doing string, change func(s *settings) (edit, error)) error {
	if err := checkUsable(ctx, f.dir); err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	path := filepath.Join(f.dir, settingsName)
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	want, err := f.parse(path, data)
	if err != nil {
		return err
	}
	wanted, err := change(&want)
	switch {
	case err != nil:
		return fmt.Errorf("%s: %w", doing, err)
	case len(wanted.keys) == 0 && len(wanted.tables) == 0:
		return nil
	}
	changed := string(data)
	for _, key := range wanted.keys {
		changed = withLine(changed, key.key, key.line)
	}
	for _, table := range wanted.tables {
		changed = withEnd(changed) + "\n" + table
	}
	// Reading the change back is what proves only those lines changed, whatever else the user wrote.
	after, err := f.parse(path, []byte(changed))
	if err != nil || !reflect.DeepEqual(want, after) {
		return fmt.Errorf("%s: ng could not %s by %s", path, doing, wanted.byHand())
	}
	if err := replaceFile(path, []byte(changed)); err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	return nil
}

// byHand is how the edit was to be made, and how the user can make it instead.
func (e edit) byHand() string {
	var ways []string
	if len(e.keys) > 0 {
		lines := make([]string, 0, len(e.keys))
		for _, key := range e.keys {
			lines = append(lines, strings.TrimSpace(key.line))
		}
		ways = append(ways, "changing one line; set this line above the first table: "+strings.Join(lines, " and "))
	}
	for _, table := range e.tables {
		ways = append(ways, "adding one table; add it at the end: "+strings.Join(strings.Fields(table), " "))
	}
	return strings.Join(ways, ", and ")
}

func defaultHarnessLine(id string) keyLine {
	return keyLine{defaultHarnessKey, "default_harness = " + strconv.Quote(id) + "\n"}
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
		return withEnd(data) + line
	}
	for at > 0 && strings.HasPrefix(strings.TrimSpace(lines[at-1]), "#") {
		at--
	}
	return strings.Join(lines[:at], "") + line + "\n" + strings.Join(lines[at:], "")
}

// withEnd ends data with a line end, so what is added after it starts a line of its own.
func withEnd(data string) string {
	if data != "" && !strings.HasSuffix(data, "\n") {
		return data + "\n"
	}
	return data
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

// replaceFile replaces the file path leads to, through any link, and keeps its mode, so a link the user made stays a link.
// It writes through a temporary file, so an interrupted write never leaves half a file.
func replaceFile(path string, data []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err //nolint:wrapcheck // the caller says what was being written
	}
	info, err := os.Stat(target)
	if err != nil {
		return err //nolint:wrapcheck // the caller says what was being written
	}
	return writeOver(target, data, info.Mode().Perm())
}

// writeOver puts a file with data and mode at path, in place of anything there, through a temporary file so an interrupted write never leaves half a file.
func writeOver(path string, data []byte, mode os.FileMode) error {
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
