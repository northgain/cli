package architecture

import (
	"errors"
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

	"github.com/northgain/cli/internal/command"
)

var (
	versionTag = regexp.MustCompile(`(?:#|//)\s*([a-z0-9][a-z0-9./_-]*):v([0-9][0-9A-Za-z.+-]*)\s*$`)
	digest     = regexp.MustCompile(`@(?:sha256:[0-9a-f]{64}|[0-9a-f]{40})\b`)
	anyVersion = regexp.MustCompile(`[0-9]+\.[0-9]+`)
	// A pin the test can recognise must carry a tag, so no pin leaves the check by losing its tag.
	argVersion = regexp.MustCompile(`^ARG [A-Z_]+_VERSION=`)
	goLine     = regexp.MustCompile(`^go [0-9]`)
	miseTool   = regexp.MustCompile(`^[a-z0-9-]+ = "[0-9]`)
)

type pin struct {
	name, version, file string
	line                int
}

func (p pin) where() string {
	return fmt.Sprintf("%s:%d", p.file, p.line)
}

func TestVersionTagsAgree(t *testing.T) {
	listed, err := command.Runner{}.Run(t.Context(), "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		t.Fatal(listed.Explain(err))
	}
	pins, problems := checkVersions(t, os.DirFS("."), strings.Split(strings.TrimSuffix(listed.Stdout, "\x00"), "\x00"))
	if len(pins) == 0 {
		t.Fatal("found no version tag, so the test did not read the repo")
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}

func TestCheckVersions(t *testing.T) {
	tests := []struct {
		name  string
		files fstest.MapFS
		list  []string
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
				"mise.toml": {Data: []byte("[tools]\ngo = \"1.27.1\" # go:v1.27.1\n")},
				"go.mod":    {Data: []byte("go 1.27.2 // go:v1.27.2\n")},
			},
			want: []string{"go is pinned at more than one version: v1.27.2 in go.mod:1, v1.27.1 in mise.toml:2"},
		},
		{
			name:  "a tag alone on its line names the line below",
			files: fstest.MapFS{"Dockerfile": {Data: []byte("# go:v1.27.1\nCOPY --from=golang:1.27.1 /usr/local/go /usr/local/go\n")}},
		},
		{
			name:  "a tag whose line holds a longer version fails",
			files: fstest.MapFS{"x.yml": {Data: []byte("image: go:1.27.10 # go:v1.27.1\n")}},
			want:  []string{"x.yml:1: the tag says go v1.27.1, but its line does not hold that version"},
		},
		{
			name:  "a tag whose line holds a version with another part fails",
			files: fstest.MapFS{"x.yml": {Data: []byte("image: go:1.27.1.9 # go:v1.27.1\n")}},
			want:  []string{"x.yml:1: the tag says go v1.27.1, but its line does not hold that version"},
		},
		{
			name:  "a tag alone on the last line fails",
			files: fstest.MapFS{"Dockerfile": {Data: []byte("# go:v1.27.1\n")}},
			want:  []string{"Dockerfile:1: the tag says go v1.27.1, but its line does not hold that version"},
		},
		{
			name:  "a pin by digest alone passes",
			files: fstest.MapFS{"ci.yml": {Data: []byte("uses: actions/checkout@" + strings.Repeat("3", 40) + " # actions/checkout:v7.0.1\n")}},
		},
		{
			name:  "a digest does not excuse a line that names another version",
			files: fstest.MapFS{"Dockerfile": {Data: []byte("# go:v1.27.2\nFROM golang:1.27.1-alpine@sha256:" + strings.Repeat("a", 64) + "\n")}},
			want:  []string{"Dockerfile:1: the tag says go v1.27.2, but its line does not hold that version"},
		},
		{
			name:  "a pin by digest without a tag fails",
			files: fstest.MapFS{"Dockerfile": {Data: []byte("FROM golang:1.27.1-alpine@sha256:" + strings.Repeat("a", 64) + "\n")}},
			want:  []string{"Dockerfile:1: a pinned version without a tag"},
		},
		{
			name:  "a version argument without a tag fails",
			files: fstest.MapFS{"install.dockerfile": {Data: []byte("ARG TOOL_VERSION=1.0.0\n")}},
			want:  []string{"install.dockerfile:1: a pinned version without a tag"},
		},
		{
			name:  "a tool mise pins without a tag fails",
			files: fstest.MapFS{"mise.toml": {Data: []byte("go = \"1.27.1\"\n")}},
			want:  []string{"mise.toml:1: a pinned version without a tag"},
		},
		{
			name:  "a nested repo's folder is not read",
			files: fstest.MapFS{"worktree": {Mode: fs.ModeDir}},
			list:  []string{"worktree/"},
		},
		{
			name:  "markdown is not read",
			files: fstest.MapFS{"README.md": {Data: []byte("`# go:v1.0.0`\n`FROM x@sha256:" + strings.Repeat("a", 64) + "`\n")}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			list := tt.list
			if list == nil {
				list = slices.Sorted(maps.Keys(tt.files))
			}
			_, got := checkVersions(t, tt.files, list)

			if !slices.Equal(got, tt.want) {
				t.Errorf("problems = %q, want %q", got, tt.want)
			}
		})
	}
}

func checkVersions(t *testing.T, tree fs.FS, files []string) ([]pin, []string) {
	t.Helper()
	var pins []pin
	var problems []string
	for _, file := range files {
		if path.Ext(file) == ".md" {
			continue
		}
		// git lists a nested repo, such as an agent's worktree, as its folder.
		info, err := fs.Stat(tree, strings.TrimSuffix(file, "/"))
		if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		data, err := fs.ReadFile(tree, file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if strings.ContainsRune(string(data), 0) {
			continue
		}
		found, bad := filePins(file, strings.Split(string(data), "\n"))
		pins = append(pins, found...)
		problems = append(problems, bad...)
	}
	return pins, append(problems, disagreements(pins)...)
}

func filePins(file string, lines []string) ([]pin, []string) {
	var pins []pin
	var problems []string
	tagged := map[int]bool{}
	for i, line := range lines {
		match := versionTag.FindStringSubmatchIndex(line)
		if match == nil {
			continue
		}
		p := pin{name: line[match[2]:match[3]], version: line[match[4]:match[5]], file: file, line: i + 1}
		pinned, at := line[:match[0]], i
		// A Dockerfile has no comment at the end of a line, so its tag sits above the pin.
		if strings.TrimSpace(pinned) == "" {
			pinned, at = "", i+1
			if at < len(lines) {
				pinned = lines[at]
			}
		}
		tagged[at] = true
		visible := digest.ReplaceAllString(pinned, "")
		byDigestAlone := visible != pinned && !anyVersion.MatchString(visible)
		if !holdsVersion(visible, p.version) && !byDigestAlone {
			problems = append(problems, fmt.Sprintf("%s: the tag says %s v%s, but its line does not hold that version", p.where(), p.name, p.version))
		}
		pins = append(pins, p)
	}
	for i, line := range lines {
		if !tagged[i] && isPin(file, line) {
			problems = append(problems, fmt.Sprintf("%s:%d: a pinned version without a tag", file, i+1))
		}
	}
	return pins, problems
}

func isPin(file, line string) bool {
	switch path.Base(file) {
	case "go.mod":
		return goLine.MatchString(line)
	case "mise.toml":
		return miseTool.MatchString(line)
	}
	return digest.MatchString(line) || argVersion.MatchString(line)
}

// holdsVersion reports whether line names version whole, so 1.27.1 is not found in 1.27.10 or 1.27.1.9.
func holdsVersion(line, version string) bool {
	digit := func(s string, i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	for from := 0; ; {
		i := strings.Index(line[from:], version)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(version)
		before := digit(line, start-1) || (start > 0 && line[start-1] == '.')
		after := digit(line, end) || (end < len(line) && line[end] == '.' && digit(line, end+1))
		if !before && !after {
			return true
		}
		from = start + 1
	}
}

func disagreements(pins []pin) []string {
	byName := map[string][]pin{}
	for _, p := range pins {
		byName[p.name] = append(byName[p.name], p)
	}
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		named := byName[name]
		if !slices.ContainsFunc(named, func(p pin) bool { return p.version != named[0].version }) {
			continue
		}
		slices.SortFunc(named, func(a, b pin) int {
			if c := strings.Compare(a.file, b.file); c != 0 {
				return c
			}
			return a.line - b.line
		})
		var each []string
		for _, p := range named {
			each = append(each, fmt.Sprintf("v%s in %s", p.version, p.where()))
		}
		problems = append(problems, fmt.Sprintf("%s is pinned at more than one version: %s", name, strings.Join(each, ", ")))
	}
	return problems
}
