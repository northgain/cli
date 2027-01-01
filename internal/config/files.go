// Package config owns the files under ~/.config/ng, and ng's state file.
package config

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/atomicfile"
	"github.com/northgain/cli/internal/ng"
)

const (
	settingsName = "config.toml"
	// shippedName stands where a path would, in an error about the settings ng ships.
	shippedName = "the config ng ships"
)

//go:embed config.toml
var defaultSettings []byte

var errNoHome = errors.New("the home directory is not known, so ng has nowhere to keep its files")

// harnessTable is the table that holds one table of settings for each harness, named by the harness's ID.
const harnessTable = "harness"

// anyHarness stands for a harness's ID in the name of a key every harness has.
const anyHarness = "<id>"

// settings is every key ng knows in the settings file.
type settings struct {
	Harnesses      []string                   `toml:"harnesses"`
	DefaultHarness string                     `toml:"default_harness"`
	DefaultRepos   []string                   `toml:"default_repos"`
	Harness        map[string]harnessSettings `toml:"harness"`
	Agents         agentSettings              `toml:"agents"`
	Brain          brainSettings              `toml:"brain"`
	Git            gitSettings                `toml:"git"`
	Repos          []repoSettings             `toml:"repos"`
	// defaultRepos is what DefaultRepos picks, read with the file, since only its metadata tells an empty list from none at all.
	defaultRepos ng.RepoChoice
}

const reposTable = "repos"

type repoSettings struct {
	URL string `toml:"url"`
}

// repos reads each repo the settings list, once, by the first of its addresses, since a repo listed twice is one repo.
func (s settings) repos() ([]ng.Repo, error) {
	var repos []ng.Repo
	for _, listed := range s.Repos {
		repo, err := ng.ParseRepo(listed.URL)
		if err != nil {
			return nil, fmt.Errorf("url %w", err)
		}
		if _, found := ng.FindRepo(repos, repo); !found {
			repos = append(repos, repo)
		}
	}
	return repos, nil
}

// Files is ng's config directory.
type Files struct {
	dir string
	// harnesses is the ID of each harness ng has, the only ones the settings file may hold settings for.
	harnesses []string
	// ships holds the files ng ships for the user to edit, in a folder for each kind of file.
	ships fs.FS
}

// New returns the config files kept in dir, for an ng that has harnesses. An empty dir means the home directory is not known.
func New(dir string, harnesses []string) Files {
	return Files{dir: dir, harnesses: harnesses, ships: shippedTree}
}

// Find reports where the settings file is and whether it is there, and returns the path also with an error.
// A file that is not TOML, or that has a key ng does not know, is an error.
func (f Files) Find(ctx context.Context) (ng.ConfigFile, error) {
	if err := checkUsable(ctx, f.dir); err != nil {
		return ng.ConfigFile{}, fmt.Errorf("find config: %w", err)
	}
	found := ng.ConfigFile{Path: filepath.Join(f.dir, settingsName)}
	exists, err := isThere(found.Path)
	if err != nil || !exists {
		return found, err
	}
	found.Exists = true
	typed, err := f.read(found.Path)
	if err != nil {
		return found, err
	}
	found.Harnesses, found.DefaultHarness = typed.Harnesses, typed.DefaultHarness
	found.Repos, err = typed.repos()
	if err != nil {
		return found, tableError(found.Path, reposTable, err)
	}
	found.DefaultRepos = typed.defaultRepos
	return found, nil
}

// isThere reports whether a file is at path. Something there that is not a file ng can read is an error.
func isThere(path string) (bool, error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Writing the default would fail on a link to nothing, so say so and leave it alone.
		if _, linkErr := os.Lstat(path); linkErr == nil {
			return false, fmt.Errorf("%s is a link to a file that does not exist", path)
		}
		return false, nil
	case err != nil:
		return false, fmt.Errorf("look for %s: %w", path, err)
	case !info.Mode().IsRegular():
		return false, fmt.Errorf("%s is not a file", path)
	}
	return true, nil
}

// read returns the settings in the file at path, over the ones ng ships for every key the file leaves out.
func (f Files) read(path string) (settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return settings{}, fmt.Errorf("read config: %w", err)
	}
	return f.parse(path, data)
}

// parse is read for the bytes of a file, so a change can be checked before it is written. Path is for errors.
func (f Files) parse(path string, data []byte) (settings, error) {
	typed, err := shipped()
	if err != nil {
		return settings{}, err
	}
	defaults := maps.Clone(typed.Harness)
	meta, err := toml.Decode(string(data), &typed)
	if err != nil {
		return settings{}, fmt.Errorf("%s: %w", path, err)
	}
	typed.defaultRepos = pickOf(meta.IsDefined("default_repos"), typed.DefaultRepos)
	// The module replaces a whole entry of a map, so a harness's table that leaves the key out is given its default back.
	for id, harness := range defaults {
		if !meta.IsDefined(harnessTable, id, "default_model") {
			read := typed.Harness[id]
			read.DefaultModel = harness.DefaultModel
			typed.Harness[id] = read
		}
	}
	for _, key := range meta.Keys() {
		if len(key) > 1 && key[0] == harnessTable && !slices.Contains(f.harnesses, key[1]) {
			return settings{}, f.unknownHarness(path, data, key[1])
		}
	}
	if err := checkKeys(path, meta.Keys(), keys(), knownAs); err != nil {
		return settings{}, err
	}
	for id, harness := range typed.Harness {
		if err := harness.check(); err != nil {
			return settings{}, tableError(path, harnessTable+"."+id, err)
		}
	}
	if err := typed.Agents.check(); err != nil {
		return settings{}, tableError(path, "agents", err)
	}
	if err := typed.Brain.check(); err != nil {
		return settings{}, tableError(path, "brain", err)
	}
	if err := typed.Git.check(); err != nil {
		return settings{}, tableError(path, "git", err)
	}
	if _, err := typed.repos(); err != nil {
		return settings{}, tableError(path, reposTable, err)
	}
	return typed, nil
}

// unknownHarness names the line of the table, so the user finds a harness this ng does not have among the ones it does.
func (f Files) unknownHarness(path string, data []byte, id string) error {
	header := regexp.MustCompile(`^\s*\[\s*` + harnessTable + `\s*\.\s*["']?` + regexp.QuoteMeta(id) + `["']?\s*\]`)
	where := path
	line := 0
	for text := range strings.Lines(string(data)) {
		line++
		if header.MatchString(text) {
			where = fmt.Sprintf("%s: line %d", path, line)
			break
		}
	}
	return fmt.Errorf("%s: [%s] holds settings for %q, and ng has no harness by that name; it has %s",
		where, harnessTable, id, strings.Join(f.harnesses, ", "))
}

// checkUsable is why the files in dir can be neither read nor written now: the run was cancelled, or the home directory is not known.
func checkUsable(ctx context.Context, dir string) error {
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // each caller says what it was doing
	}
	if dir == "" {
		return errNoHome
	}
	return nil
}

// knownAs is the name a settings key is known by: a harness's own table stands for every harness's.
func knownAs(key toml.Key) string {
	if len(key) > 1 && key[0] == harnessTable {
		return strings.Join(slices.Concat([]string{harnessTable, anyHarness}, key[2:]), ".")
	}
	return key.String()
}

// decodeSmall decodes a settings file a repo may ship, wherever this one is from, and names source in its error.
func decodeSmall(source string, data []byte, typed any) (toml.MetaData, error) {
	if len(data) > ng.MostRepoTOML {
		return toml.MetaData{}, fmt.Errorf("%s: larger than %d bytes", source, ng.MostRepoTOML)
	}
	meta, err := toml.Decode(string(data), typed)
	if err != nil {
		return toml.MetaData{}, fmt.Errorf("%s: %w", source, err)
	}
	return meta, nil
}

// decodeStrict decodes a settings file a repo may ship, and refuses a key T has no field for.
func decodeStrict[T any](source string, data []byte) (T, error) {
	var typed T
	meta, err := decodeSmall(source, data, &typed)
	if err != nil {
		return typed, err
	}
	known := map[string]reflect.Kind{}
	addKeys(known, "", reflect.TypeFor[T]())
	if err := checkKeys(source, meta.Keys(), known, toml.Key.String); err != nil {
		return typed, err
	}
	return typed, checkTables(source, meta, reflect.TypeFor[T]())
}

// checkTables refuses a key that holds something other than a table where typed has a map, which the module decodes to an empty map without a word.
func checkTables(source string, meta toml.MetaData, typed reflect.Type) error {
	for _, key := range meta.Keys() {
		if at := typeAt(typed, key); at != nil && at.Kind() == reflect.Map && meta.Type(key...) != "Hash" {
			return fmt.Errorf("%s: %s must be a table", source, key)
		}
	}
	return nil
}

// typeAt is the type key decodes into, from the struct or map at, and nil when key goes deeper than at does.
func typeAt(at reflect.Type, key toml.Key) reflect.Type {
	for _, part := range key {
		switch at.Kind() {
		case reflect.Map:
			at = at.Elem()
		case reflect.Struct:
			field, found := fieldOf(at, part)
			if !found {
				return nil
			}
			at = field.Type
		default:
			return nil
		}
	}
	return at
}

func fieldOf(fields reflect.Type, name string) (reflect.StructField, bool) {
	for field := range fields.Fields() {
		if field.IsExported() && field.Tag.Get("toml") == name {
			return field, true
		}
	}
	return reflect.StructField{}, false
}

// checkKeys is an error naming each of keys that known does not hold under the name as gives it.
func checkKeys(source string, keys []toml.Key, known map[string]reflect.Kind, as func(toml.Key) string) error {
	var unknown []string
	for _, key := range keys {
		if !isKnown(known, as(key)) {
			unknown = append(unknown, key.String())
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("%s: ng does not know the key %s", source, strings.Join(unknown, ", "))
	}
	return nil
}

// isKnown reports whether name is a key in known, a table of one, or a key of a table whose keys the user names.
// The module matches a key to a field whatever its case, so the name is compared here, exactly.
func isKnown(known map[string]reflect.Kind, name string) bool {
	if _, isKey := known[name]; isKey {
		return true
	}
	for key := range known {
		if strings.HasPrefix(key, name+".") || (known[key] == reflect.Map && strings.HasPrefix(name, key+".")) {
			return true
		}
	}
	return false
}

// shipped is the settings file ng writes, over the defaults of the keys it leaves out.
func shipped() (settings, error) {
	typed := settings{Agents: agentSettings{ReadySeconds: defaultReadySeconds, MaxWorkers: defaultMaxWorkers}}
	if _, err := toml.Decode(string(defaultSettings), &typed); err != nil {
		return settings{}, fmt.Errorf("%s: %w", shippedName, err)
	}
	return typed, nil
}

func tableError(source, table string, err error) error {
	return fmt.Errorf("%s: [%s] %w", source, table, err)
}

// keys returns the name of every key ng knows, with the type of its value. A key in a table is named table.key,
// and a key every harness has is named with <id> where the harness's ID goes.
func keys() map[string]reflect.Kind {
	known := map[string]reflect.Kind{}
	addKeys(known, "", reflect.TypeFor[settings]())
	return known
}

func addKeys(known map[string]reflect.Kind, table string, fields reflect.Type) {
	for field := range fields.Fields() {
		if !field.IsExported() {
			continue
		}
		name := table + field.Tag.Get("toml")
		kind := field.Type.Kind()
		switch {
		case kind == reflect.Struct:
			addKeys(known, name+".", field.Type)
		case kind == reflect.Map && field.Type.Elem().Kind() == reflect.Struct:
			addKeys(known, name+"."+anyHarness+".", field.Type.Elem())
		case kind == reflect.Slice && field.Type.Elem().Kind() == reflect.Struct:
			addKeys(known, name+".", field.Type.Elem())
		default:
			known[name] = field.Type.Kind()
		}
	}
}

// WriteDefault writes the settings file ng ships. It reports false, and changes nothing, when a file is already there.
func (f Files) WriteDefault(ctx context.Context) (written bool, err error) {
	if err := checkUsable(ctx, f.dir); err != nil {
		return false, fmt.Errorf("write default config: %w", err)
	}
	written, err = writeNew(filepath.Join(f.dir, settingsName), defaultSettings, 0o600)
	if err != nil {
		return false, fmt.Errorf("write default config: %w", err)
	}
	return written, nil
}

// writeNew writes data to a new file at path with mode, making the directories above it.
// It reports false, and changes nothing, when something is already there.
func writeNew(path string, data []byte, mode fs.FileMode) (written bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err //nolint:wrapcheck // the caller says what was being written
	}
	temporary, err := atomicfile.Stage(path, data, mode)
	if err != nil {
		return false, err //nolint:wrapcheck // the caller says what was being written
	}
	defer func() {
		if removeErr := os.Remove(temporary); removeErr != nil && err == nil {
			err = removeErr
		}
	}()
	// A link fails when the name is taken, so a file written since the snapshot is never replaced.
	err = os.Link(temporary, path)
	switch {
	case errors.Is(err, fs.ErrExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("link it into place: %w", err)
	}
	return true, nil
}

// pickOf is what a default_repos key picks: nothing said when the file leaves it out, no repo when it is empty, and otherwise the repos it names.
func pickOf(defined bool, names []string) ng.RepoChoice {
	switch {
	case !defined:
		return ng.RepoChoice{}
	case len(names) == 0:
		return ng.RepoChoice{Pick: ng.ReposNone}
	}
	return ng.RepoChoice{Pick: ng.ReposNamed, Names: names}
}
