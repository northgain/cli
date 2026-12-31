package git

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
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
	if !reflect.DeepEqual(got.Files, want) {
		t.Errorf("ReadFiles = %q, want %q", got.Files, want)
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
	if !reflect.DeepEqual(got.Files, want) {
		t.Errorf("ReadFiles = %q, want %q", got.Files, want)
	}
}

func TestReadFiles_NamesWhatItDidNotReadBesideTheFilesItDid(t *testing.T) {
	r := newRemote(t)
	most := strings.Repeat("#", ng.MostRepoFile)
	commitFiles(t, r, map[string]string{
		".ng/app.toml":       most,
		"large/.ng/app.toml": most + "#",
		"link/.ng/notes.md":  "notes\n",
	})
	if err := os.Symlink("../../.ng/app.toml", filepath.Join(r.work, "link/.ng/app.toml")); err != nil {
		t.Fatal(err)
	}
	commitFiles(t, r, nil)
	dir := mirrored(t, r)
	want := ng.FilesRead{
		Files:    []ng.RepoFile{{Path: ".ng/app.toml", Data: []byte(most)}},
		NotFiles: []string{"link/.ng/app.toml"},
		TooLarge: []string{"large/.ng/app.toml"},
	}

	for name, pathspecs := range map[string][]string{
		"a pattern":  {ng.AppPathspec},
		"each alone": {ng.LiteralPathspec(".ng/app.toml"), ng.LiteralPathspec("large/.ng/app.toml"), ng.LiteralPathspec("link/.ng/app.toml")},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := New(command.Runner{}).ReadFiles(t.Context(), dir, pathspecs...)

			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("ReadFiles read %d files, not files %q and too large %q, %v, want one of each",
					len(got.Files), got.NotFiles, got.TooLarge, err)
			}
		})
	}
}

func TestReadFiles_ReadsMoreThanARunKeepsByDefault(t *testing.T) {
	r := newRemote(t)
	files := map[string]string{}
	for i := range 20 {
		files[fmt.Sprintf(".ng/trackers/linear/t%02d.toml", i)] = strings.Repeat(fmt.Sprintf("%02d", i), ng.MostRepoFile/2)
	}
	commitFiles(t, r, files)
	dir := mirrored(t, r)

	got, err := New(command.Runner{}).ReadFiles(t.Context(), dir, ng.TrackerPathspec)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Files) != len(files) {
		t.Fatalf("ReadFiles read %d files, want %d", len(got.Files), len(files))
	}
	for _, file := range got.Files {
		if want := files[file.Path]; string(file.Data) != want {
			t.Errorf("%s holds %d bytes, want the %d committed", file.Path, len(file.Data), len(want))
		}
	}
}

func TestReadFiles_OfAMirrorWithNoCommitsReadsNone(t *testing.T) {
	isolateGit(t)
	dir := filepath.Join(t.TempDir(), "empty.git")
	run(t, t.TempDir(), "init", "--quiet", "--bare", dir)

	read, err := New(command.Runner{}).ReadFiles(t.Context(), dir, ng.TrackerPathspec)

	if err != nil || len(read.Files) != 0 {
		t.Errorf("ReadFiles = %v, %v, want no files and no error", read, err)
	}
}

func TestReadFiles_OfAMirrorWhoseDefaultBranchIsMissingFails(t *testing.T) {
	r := newRemote(t)
	commitFiles(t, r, map[string]string{"README.md": "Hello.\n"})
	dir := mirrored(t, r)
	run(t, dir, "symbolic-ref", "HEAD", "refs/heads/gone")

	_, err := New(command.Runner{}).ReadFiles(t.Context(), dir, ng.TrackerPathspec)

	if err == nil {
		t.Error("ReadFiles returned no error")
	}
}

func TestReadFiles_RefusesAPatternThatMatchesMoreFilesThanARunKeeps(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: strings.Repeat("x", command.MaxCapture)}, nil)}

	_, err := New(runner).ReadFiles(t.Context(), "/mirror", ng.TrackerPathspec)

	if err == nil || !strings.Contains(err.Error(), "more files match than ng can read") {
		t.Errorf("ReadFiles = %v, want the listing refused", err)
	}
	if runner.Last().Options.KeepAll {
		t.Error("the listing was kept whole, want it capped")
	}
}

func TestReadFolder_ReadsEveryFileOfTheFolderWhateverItsSize(t *testing.T) {
	r := newRemote(t)
	large := strings.Repeat("\x00large\n", command.MaxCapture/4)
	commitFiles(t, r, map[string]string{
		"a*/.ng/agents/worker/Dockerfile":  "ARG BASE\n",
		"a*/.ng/agents/worker/large.bin":   large,
		"a*/.ng/agents/worker/tools/lint":  "#!/bin/sh\n",
		"a*/.ng/agents/worker-2/other.txt": "another kind\n",
		"ab/.ng/agents/worker/other.txt":   "another app\n",
	})
	if err := os.Chmod(filepath.Join(r.work, "a*/.ng/agents/worker/tools/lint"), 0o700); err != nil { //nolint:gosec // the test commits a script
		t.Fatal(err)
	}
	commitFiles(t, r, nil)
	dir := mirrored(t, r)

	got, err := New(command.Runner{}).ReadFolder(t.Context(), dir, "a*/.ng/agents/worker/")
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]ng.ImageFile{
		"Dockerfile": {Text: "ARG BASE\n"},
		"large.bin":  {Text: large},
		"tools/lint": {Text: "#!/bin/sh\n", Executable: true},
	}
	if !maps.Equal(got, want) {
		t.Errorf("ReadFolder read %d files %v, want the folder's %d as committed", len(got), slices.Sorted(maps.Keys(got)), len(want))
	}
}

func TestReadFolder_RefusesALinkByName(t *testing.T) {
	r := newRemote(t)
	commitFiles(t, r, map[string]string{".ng/agents/worker/Dockerfile": "ARG BASE\n"})
	if err := os.Symlink("/etc/hosts", filepath.Join(r.work, ".ng/agents/worker/hosts")); err != nil {
		t.Fatal(err)
	}
	commitFiles(t, r, nil)
	dir := mirrored(t, r)

	_, err := New(command.Runner{}).ReadFolder(t.Context(), dir, ".ng/agents/worker/")

	if err == nil || !strings.Contains(err.Error(), ".ng/agents/worker/hosts is a link") {
		t.Errorf("ReadFolder = %v, want the link refused by name", err)
	}
}
