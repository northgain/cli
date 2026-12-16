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
	harnessesKey = regexp.MustCompile(`^\s*harnesses\s*=`)
	tableHeader  = regexp.MustCompile(`^\s*\[`)
)

// AddHarness adds id to the harnesses key of the settings file, and changes no other line.
// The file must be there and readable. A link is followed, so the file it points to is the one that changes.
func (f Files) AddHarness(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("add harness: %w", err)
	}
	if !ng.IsHarnessID(id) {
		return fmt.Errorf("add harness: %q is not a harness name", id)
	}
	if f.dir == "" {
		return errNoHome
	}
	path := filepath.Join(f.dir, settingsName)
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("add harness: %w", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("add harness: %w", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("add harness: %w", err)
	}
	before, err := parse(path, data)
	if err != nil {
		return err
	}
	if slices.Contains(before.Harnesses, id) {
		return nil
	}
	line := harnessesLine(append(slices.Clone(before.Harnesses), id))
	changed := withHarnesses(string(data), line)
	// Reading the change back is what proves only the one line changed, whatever else the user wrote.
	after, err := parse(path, []byte(changed))
	before.Harnesses = append(before.Harnesses, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		return fmt.Errorf("%s: ng could not add the harness by changing one line; set this line above the first table: %s", path, strings.TrimSpace(line))
	}
	return replaceFile(target, []byte(changed), info.Mode().Perm())
}

func harnessesLine(ids []string) string {
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		quoted = append(quoted, strconv.Quote(id))
	}
	return "harnesses = [" + strings.Join(quoted, ", ") + "]\n"
}

// A file with no harnesses line gets one above the comments that introduce its first table, where a reader finds it.
func withHarnesses(data, line string) string {
	lines := strings.SplitAfter(data, "\n")
	at := len(lines)
	for i, l := range lines {
		if tableHeader.MatchString(l) {
			at = i
			break
		}
		if harnessesKey.MatchString(l) {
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

// withComment keeps the comment the user wrote after the list on the line it replaces.
func withComment(line, replaced string) string {
	end := strings.Index(replaced, "]")
	if end < 0 {
		return line
	}
	rest := strings.TrimRight(replaced[end+1:], "\n")
	if !strings.HasPrefix(strings.TrimSpace(rest), "#") {
		return line
	}
	return strings.TrimSuffix(line, "\n") + rest + "\n"
}

// replaceFile puts data at path through a temporary file, so an interrupted write never leaves half a file.
func replaceFile(path string, data []byte, mode os.FileMode) (err error) {
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(temporary.Name()) //nolint:errcheck // the write's own failure is the one worth reporting
		}
	}()
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close() //nolint:errcheck // the write error is the one worth reporting
		return fmt.Errorf("write config: %w", err)
	}
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close() //nolint:errcheck // the mode error is the one worth reporting
		return fmt.Errorf("write config: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}
