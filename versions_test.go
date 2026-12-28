package architecture

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

var (
	versionTag = regexp.MustCompile(`(?:#|//)\s*([a-z0-9][a-z0-9./_-]*):v([0-9][0-9A-Za-z.+-]*)\s*$`)
	digest     = regexp.MustCompile(`\b[0-9a-f]{40}\b|sha256:[0-9a-f]{64}`)
)

type pin struct {
	name, version, where string
}

func TestVersionTagsAgree(t *testing.T) {
	pins, problems := checkVersions(t, os.DirFS("."))
	if len(pins) == 0 {
		t.Fatal("found no version tag, so the walk did not read the repo")
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}

func TestCheckVersions(t *testing.T) {
	tests := []struct {
		name  string
		files fstest.MapFS
		want  []string
	}{
		{
			name: "tags of one name that agree pass",
			files: fstest.MapFS{
				"mise.toml": {Data: []byte("go = \"1.27.1\" # go:v1.27.1\n")},
				"go.mod":    {Data: []byte("go 1.27.1 // go:v1.27.1\n")},
			},
		},
		{
			name: "tags of one name that disagree fail",
			files: fstest.MapFS{
				"mise.toml": {Data: []byte("go = \"1.27.1\" # go:v1.27.1\n")},
				"go.mod":    {Data: []byte("go 1.27.2 // go:v1.27.2\n")},
			},
			want: []string{"go is pinned at more than one version: v1.27.2 in go.mod:1, v1.27.1 in mise.toml:1"},
		},
		{
			name:  "a tag alone on its line names the line below",
			files: fstest.MapFS{"Dockerfile": {Data: []byte("# go:v1.27.1\nCOPY --from=golang:1.27.1 /usr/local/go /usr/local/go\n")}},
		},
		{
			name:  "a tag whose line holds another version fails",
			files: fstest.MapFS{"mise.toml": {Data: []byte("go = \"1.27.10\" # go:v1.27.1\n")}},
			want:  []string{"mise.toml:1: the tag says go v1.27.1, but its line does not hold that version"},
		},
		{
			name:  "a tag alone on the last line fails",
			files: fstest.MapFS{"Dockerfile": {Data: []byte("# go:v1.27.1\n")}},
			want:  []string{"Dockerfile:1: the tag says go v1.27.1, but its line does not hold that version"},
		},
		{
			name:  "a pin by digest alone passes",
			files: fstest.MapFS{"ci.yml": {Data: []byte("uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # actions/checkout:v7.0.1\n")}},
		},
		{
			name:  "markdown is not read",
			files: fstest.MapFS{"README.md": {Data: []byte("`# go:v1.0.0`\n")}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, got := checkVersions(t, tt.files)

			if !slices.Equal(got, tt.want) {
				t.Errorf("problems = %q, want %q", got, tt.want)
			}
		})
	}
}

func checkVersions(t *testing.T, tree fs.FS) ([]pin, []string) {
	t.Helper()
	var pins []pin
	var problems []string
	err := fs.WalkDir(tree, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); name == ".git" || name == "testdata" || file == "bin" || file == "dist" {
				return fs.SkipDir
			}
			return nil
		}
		if path.Ext(file) == ".md" {
			return nil
		}
		data, err := fs.ReadFile(tree, file)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		if bytes.IndexByte(data, 0) >= 0 {
			return nil
		}
		found, bad := filePins(file, strings.Split(string(data), "\n"))
		pins = append(pins, found...)
		problems = append(problems, bad...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return pins, append(problems, disagreements(pins)...)
}

func filePins(file string, lines []string) ([]pin, []string) {
	var pins []pin
	var problems []string
	for i, line := range lines {
		match := versionTag.FindStringSubmatchIndex(line)
		if match == nil {
			continue
		}
		p := pin{name: line[match[2]:match[3]], version: line[match[4]:match[5]], where: fmt.Sprintf("%s:%d", file, i+1)}
		pinned := line[:match[0]]
		// A Dockerfile has no comment at the end of a line, so its tag sits above the pin.
		if strings.TrimSpace(pinned) == "" {
			pinned = ""
			if i+1 < len(lines) {
				pinned = lines[i+1]
			}
		}
		if !holdsVersion(pinned, p.version) && !digest.MatchString(pinned) {
			problems = append(problems, fmt.Sprintf("%s: the tag says %s v%s, but its line does not hold that version", p.where, p.name, p.version))
		}
		pins = append(pins, p)
	}
	return pins, problems
}

func holdsVersion(line, version string) bool {
	return regexp.MustCompile(`(^|[^0-9.])v?` + regexp.QuoteMeta(version) + `($|[^0-9])`).MatchString(line)
}

func disagreements(pins []pin) []string {
	versions := map[string][]pin{}
	for _, p := range pins {
		versions[p.name] = append(versions[p.name], p)
	}
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(versions)) {
		named := versions[name]
		if slices.ContainsFunc(named, func(p pin) bool { return p.version != named[0].version }) {
			slices.SortFunc(named, func(a, b pin) int { return strings.Compare(a.where, b.where) })
			var each []string
			for _, p := range named {
				each = append(each, fmt.Sprintf("v%s in %s", p.version, p.where))
			}
			problems = append(problems, fmt.Sprintf("%s is pinned at more than one version: %s", name, strings.Join(each, ", ")))
		}
	}
	return problems
}
