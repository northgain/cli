package git

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

func commitFiles(t *testing.T, r remote, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(r.work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, content)
	}
	run(t, r.work, "add", "--all")
	run(t, r.work, "commit", "--quiet", "-m", "add files")
	run(t, r.work, "push", "--quiet", "origin", "HEAD:main")
}

func TestReadFiles_ReadsTheTrackerFilesOnTheDefaultBranch(t *testing.T) {
	r := newRemote(t)
	commitFiles(t, r, map[string]string{
		".ng/trackers/github-projects/api.toml":          "prefix = \"api\"\n",
		"apps/web/.ng/trackers/github-projects/web.toml": "prefix = \"web\"\n",
		".ng/trackers/github-projects/notes.md":          "notes\n",
		".ng/trackers/github-projects/sub/x.toml":        "prefix = \"x\"\n",
	})
	if err := os.Symlink("api.toml", filepath.Join(r.work, ".ng/trackers/github-projects/link.toml")); err != nil {
		t.Fatal(err)
	}
	run(t, r.work, "add", "--all")
	run(t, r.work, "commit", "--quiet", "-m", "add a link")
	run(t, r.work, "push", "--quiet", "origin", "HEAD:main")
	run(t, r.work, "switch", "--quiet", "--create", "other")
	commitFile(t, r.work, ".ng/trackers/github-projects/api.toml", "prefix = \"other\"\n")
	run(t, r.work, "push", "--quiet", "origin", "other")
	dir := mirrored(t, r)

	got, err := New(command.Runner{}).ReadFiles(t.Context(), dir, ng.TrackerPathspec)
	if err != nil {
		t.Fatal(err)
	}

	want := []ng.RepoFile{
		{Path: ".ng/trackers/github-projects/api.toml", Data: []byte("prefix = \"api\"\n")},
		{Path: "apps/web/.ng/trackers/github-projects/web.toml", Data: []byte("prefix = \"web\"\n")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadFiles = %q, want %q", got, want)
	}
}

func TestReadFiles_ReadsEachLiteralPathThatIsThere(t *testing.T) {
	r := newRemote(t)
	commitFiles(t, r, map[string]string{
		"apps/a*/.ng/agents/worker/prompt.md": "star\n",
		"apps/ab/.ng/agents/worker/prompt.md": "ab\n",
		".ng/agents/worker/prompt.md":         "root\n",
		".ng/agents/worker/agent.toml":        "description = \"x\"\n",
	})
	dir := mirrored(t, r)

	got, err := New(command.Runner{}).ReadFiles(t.Context(), dir,
		ng.LiteralPathspec("apps/a*/.ng/agents/worker/prompt.md"),
		ng.LiteralPathspec("apps/missing/.ng/agents/worker/prompt.md"),
		ng.LiteralPathspec(".ng/agents/worker/prompt.md"))
	if err != nil {
		t.Fatal(err)
	}

	want := []ng.RepoFile{
		{Path: ".ng/agents/worker/prompt.md", Data: []byte("root\n")},
		{Path: "apps/a*/.ng/agents/worker/prompt.md", Data: []byte("star\n")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadFiles = %q, want %q", got, want)
	}
}

func TestReadFiles_RefusesAFileTooLargeToBeSettings(t *testing.T) {
	r := newRemote(t)
	commitFiles(t, r, map[string]string{".ng/trackers/github-projects/api.toml": strings.Repeat("#", maxRepoFile+1)})
	dir := mirrored(t, r)

	_, err := New(command.Runner{}).ReadFiles(t.Context(), dir, ng.TrackerPathspec)

	if err == nil || !strings.Contains(err.Error(), "api.toml: larger than") {
		t.Errorf("ReadFiles = %v, want an error saying api.toml is too large", err)
	}
}

func TestReadFiles_ReadsMoreThanOneRunOfGitCanHold(t *testing.T) {
	r := newRemote(t)
	files := map[string]string{}
	for i := range 20 {
		files[fmt.Sprintf(".ng/trackers/linear/t%02d.toml", i)] = strings.Repeat(fmt.Sprintf("%02d", i), maxRepoFile/2)
	}
	commitFiles(t, r, files)
	dir := mirrored(t, r)

	got, err := New(command.Runner{}).ReadFiles(t.Context(), dir, ng.TrackerPathspec)
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != len(files) {
		t.Fatalf("ReadFiles read %d files, want %d", len(got), len(files))
	}
	for _, file := range got {
		if want := files[file.Path]; string(file.Data) != want {
			t.Errorf("%s holds %d bytes, want the %d committed", file.Path, len(file.Data), len(want))
		}
	}
}

func TestReadFiles_OfAnEmptyMirrorFails(t *testing.T) {
	isolateGit(t)
	dir := filepath.Join(t.TempDir(), "empty.git")
	run(t, t.TempDir(), "init", "--quiet", "--bare", dir)

	_, err := New(command.Runner{}).ReadFiles(t.Context(), dir, ng.TrackerPathspec)

	if err == nil {
		t.Error("ReadFiles returned no error")
	}
}
