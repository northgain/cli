package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
)

var (
	harnessPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	harnessKey     = regexp.MustCompile(`^\s*harness\s*=`)
	tableHeader    = regexp.MustCompile(`^\s*\[`)
)

// SetHarness sets the harness key of the settings file to id, and changes no other line.
// The file must be there and readable. A link is followed, so the file it points to is the one that changes.
func (f Files) SetHarness(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("set harness: %w", err)
	}
	if !harnessPattern.MatchString(id) {
		return fmt.Errorf("set harness: %q is not a harness name", id)
	}
	if f.dir == "" {
		return errNoHome
	}
	path := filepath.Join(f.dir, settingsName)
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("set harness: %w", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("set harness: %w", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("set harness: %w", err)
	}
	before, err := parse(path, data)
	if err != nil {
		return err
	}
	changed := withHarness(string(data), id)
	if changed == string(data) {
		return nil
	}
	// Reading the change back is what proves only the one line changed, whatever else the user wrote.
	after, err := parse(path, []byte(changed))
	before.Harness, after.Harness = id, id
	if err != nil || !reflect.DeepEqual(before, after) || !strings.Contains(changed, harnessLine(id)) {
		return fmt.Errorf("%s: ng could not set the harness by changing one line; add this line above the first table: %s", path, strings.TrimSpace(harnessLine(id)))
	}
	return replaceFile(target, []byte(changed), info.Mode().Perm())
}

func harnessLine(id string) string {
	return `harness = "` + id + `"` + "\n"
}

// withHarness returns data with its top-level harness line set to id.
// A file with no such line gets one above its first table and the comments that introduce it, or at its end.
func withHarness(data, id string) string {
	lines := strings.SplitAfter(data, "\n")
	at := len(lines)
	for i, line := range lines {
		if tableHeader.MatchString(line) {
			at = i
			break
		}
		if harnessKey.MatchString(line) {
			lines[i] = harnessLine(id)
			return strings.Join(lines, "")
		}
	}
	if at == len(lines) {
		if data != "" && !strings.HasSuffix(data, "\n") {
			data += "\n"
		}
		return data + harnessLine(id)
	}
	for at > 0 && strings.HasPrefix(strings.TrimSpace(lines[at-1]), "#") {
		at--
	}
	return strings.Join(lines[:at], "") + harnessLine(id) + "\n" + strings.Join(lines[at:], "")
}

// replaceFile puts data at path through a temporary file, so an interrupted write never leaves half a file.
func replaceFile(path string, data []byte, mode os.FileMode) (err error) {
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("set harness: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(temporary.Name()) //nolint:errcheck // the write's own failure is the one worth reporting
		}
	}()
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close() //nolint:errcheck // the write error is the one worth reporting
		return fmt.Errorf("set harness: %w", err)
	}
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close() //nolint:errcheck // the mode error is the one worth reporting
		return fmt.Errorf("set harness: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("set harness: %w", err)
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return fmt.Errorf("set harness: %w", err)
	}
	return nil
}
