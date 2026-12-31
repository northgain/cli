package macfile

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

// paths names each file read, by its checkout and its path there.
func paths(tree ng.CheckoutsFound) map[string][]string {
	got := map[string][]string{}
	for _, checkout := range tree.Checkouts {
		for _, file := range checkout.Files {
			got[checkout.Repo.Name] = append(got[checkout.Repo.Name], file.Path)
		}
	}
	return got
}

func link(t *testing.T, target, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, at); err != nil {
		t.Fatal(err)
	}
}

func TestNgFiles_ReadsEveryNgFileByItsCheckout(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".ng/services/redis-8/service.toml"), "image = 'redis:8'")
	write(t, filepath.Join(root, "README.md"), "not settings")
	write(t, filepath.Join(root, "repos/cli/.git/HEAD"), "ref: refs/heads/main")
	write(t, filepath.Join(root, "repos/cli/apps/api/.ng/services/redis-8/ng-service"), "#!/bin/sh")
	write(t, filepath.Join(root, "repos/cli/apps/api/main.go"), "package main")
	write(t, filepath.Join(root, "repos/web/.git"), "gitdir: /elsewhere")
	write(t, filepath.Join(root, "repos/web/.ng/trackers/github-projects/web.toml"), "prefix = 'web'")

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string][]string{
		".":         {".ng/services/redis-8/service.toml"},
		"repos/cli": {"apps/api/.ng/services/redis-8/ng-service"},
		"repos/web": {".ng/trackers/github-projects/web.toml"},
	}
	if got := paths(tree); !reflect.DeepEqual(got, want) || len(tree.Unread) > 0 {
		t.Errorf("NgFiles() read %v, could not read %v, want %v", got, tree.Unread, want)
	}
	if data := string(tree.Checkouts[0].Files[0].Data); data != "image = 'redis:8'" {
		t.Errorf("NgFiles() read %q", data)
	}
	top := realTempDir(t, root)
	wantTops := map[string]string{".": "", "repos/cli": filepath.Join(top, "repos/cli"), "repos/web": filepath.Join(top, "repos/web")}
	if got := tops(tree); !reflect.DeepEqual(got, wantTops) {
		t.Errorf("NgFiles() tops = %v, want %v", got, wantTops)
	}
}

func tops(tree ng.CheckoutsFound) map[string]string {
	got := map[string]string{}
	for _, c := range tree.Checkouts {
		got[c.Repo.Name] = c.Top
	}
	return got
}

// realTempDir is dir with its links followed, since the Mac's temporary folder is reached through one.
func realTempDir(t *testing.T, dir string) string {
	t.Helper()
	followed, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return followed
}

func TestNgFiles_AFolderInsideACloneIsOfThatClone(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".git/HEAD"), "ref: refs/heads/main")
	write(t, filepath.Join(root, "apps/api/.ng/services/redis-8/service.toml"), "image = 'redis:8'")

	tree, err := Files{}.NgFiles(t.Context(), filepath.Join(root, "apps"))
	if err != nil {
		t.Fatal(err)
	}

	if got, want := tops(tree), map[string]string{".": realTempDir(t, root)}; !reflect.DeepEqual(got, want) {
		t.Errorf("NgFiles() tops = %v, want %v", got, want)
	}
}

func TestNgFiles_ListsACheckoutWhoseOnlyNgPlaceCannotBeRead(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "cli/.git/HEAD"), "ref: refs/heads/main")
	link(t, root, filepath.Join(root, "cli/.ng"))

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := tops(tree), map[string]string{"cli": filepath.Join(realTempDir(t, root), "cli")}; !reflect.DeepEqual(got, want) {
		t.Errorf("NgFiles() tops = %v, want %v", got, want)
	}
}

func TestCheckoutTop(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "cli/.git/HEAD"), "ref: refs/heads/main")
	write(t, filepath.Join(root, "cli/apps/api/main.go"), "package main")
	write(t, filepath.Join(root, "cli/tools/.git"), "gitdir: /elsewhere")
	write(t, filepath.Join(root, "notes/todo.md"), "nothing")
	if err := os.Mkdir(filepath.Join(root, "cli/empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(root, "cli/apps"), filepath.Join(root, "notes/apps"))
	tests := []struct {
		name string
		dir  string
		want string
	}{
		{name: "the top itself", dir: "cli", want: "cli"},
		{name: "a folder below it", dir: "cli/apps/api", want: "cli"},
		{name: "an empty folder below it", dir: "cli/empty", want: "cli"},
		{name: "a worktree inside a clone", dir: "cli/tools", want: "cli/tools"},
		{name: "a folder reached through a link", dir: "notes/apps/api", want: "cli"},
		{name: "a folder in no clone", dir: "notes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Files{}.CheckoutTop(t.Context(), filepath.Join(root, tt.dir))
			want := ""
			if tt.want != "" {
				want = filepath.Join(realTempDir(t, root), tt.want)
			}
			if err != nil || got != want {
				t.Errorf("CheckoutTop(%s) = %q, %v, want %q", tt.dir, got, err, want)
			}
		})
	}
}

func TestNgFiles_SkipsHiddenAndDependencyFolders(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{".cache", "web/node_modules/pkg"} {
		write(t, filepath.Join(root, folder, ".ng/services/redis-8/service.toml"), "x")
	}

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	if got := paths(tree); len(got) > 0 || len(tree.Unread) > 0 {
		t.Errorf("NgFiles() read %v, could not read %v, want nothing", got, tree.Unread)
	}
}

func TestNgFiles_FollowsNoLink(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	write(t, filepath.Join(elsewhere, "app/.ng/services/redis-8/service.toml"), "x")
	link(t, filepath.Join(elsewhere, "app"), filepath.Join(root, "linked-app"))
	link(t, filepath.Join(elsewhere, "app/.ng/services/redis-8/service.toml"), filepath.Join(root, ".ng/services/redis-8/service.toml"))

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	want := []ng.Unread{{Repo: ng.Repo{Name: "."}, Path: ".ng/services/redis-8/service.toml", Why: "it is a link, which is not followed"}}
	if got := paths(tree); len(got) > 0 || !reflect.DeepEqual(tree.Unread, want) {
		t.Errorf("NgFiles() read %v, could not read %v, want only %v unread", got, tree.Unread, want)
	}
}

func TestNgFiles_SaysAFileOverTheLimitIsNotRead(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".ng/services/redis-8/service.toml"), strings.Repeat("x", ng.MostNgFile+1))
	write(t, filepath.Join(root, ".ng/services/redis-8/ng-service"), strings.Repeat("x", ng.MostNgFile))

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	unread := len(tree.Unread) == 1 && tree.Unread[0].Path == ".ng/services/redis-8/service.toml" && strings.Contains(tree.Unread[0].Why, "over")
	if got := paths(tree); !reflect.DeepEqual(got, map[string][]string{".": {".ng/services/redis-8/ng-service"}}) || !unread {
		t.Errorf("NgFiles() read %v, could not read %v", got, tree.Unread)
	}
}

func TestNgFiles_GoesOnPastAFolderItMayNotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may read anywhere")
	}
	root := t.TempDir()
	write(t, filepath.Join(root, "locked/.ng/services/redis-8/service.toml"), "x")
	write(t, filepath.Join(root, "open/.ng/services/redis-8/service.toml"), "x")
	if err := os.Chmod(filepath.Join(root, "locked"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "locked"), 0o700) }) //nolint:errcheck // only so the folder can be removed

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	unread := len(tree.Unread) == 1 && tree.Unread[0].Path == "locked"
	if got := paths(tree); !reflect.DeepEqual(got, map[string][]string{".": {"open/.ng/services/redis-8/service.toml"}}) || !unread {
		t.Errorf("NgFiles() read %v, could not read %v", got, tree.Unread)
	}
}

func TestNgFiles_FailsWhenTheFolderIsNotThere(t *testing.T) {
	if _, err := (Files{}).NgFiles(t.Context(), filepath.Join(t.TempDir(), "gone")); err == nil {
		t.Error("NgFiles() gave no error")
	}
}

func TestNgFiles_WalksAFolderReachedThroughALink(t *testing.T) {
	target, links := t.TempDir(), t.TempDir()
	write(t, filepath.Join(target, ".ng/services/redis-8/service.toml"), "x")
	link(t, target, filepath.Join(links, "src"))

	tree, err := Files{}.NgFiles(t.Context(), filepath.Join(links, "src"))
	if err != nil {
		t.Fatal(err)
	}

	if got := paths(tree); !reflect.DeepEqual(got, map[string][]string{".": {".ng/services/redis-8/service.toml"}}) {
		t.Errorf("NgFiles() read %v, could not read %v", got, tree.Unread)
	}
}

func TestNgFiles_SaysANgFolderThatIsALinkIsNotRead(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	write(t, filepath.Join(elsewhere, ".ng/services/redis-8/service.toml"), "x")
	link(t, filepath.Join(elsewhere, ".ng"), filepath.Join(root, "apps/api/.ng"))

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	want := []ng.Unread{{Repo: ng.Repo{Name: "."}, Path: "apps/api/.ng", Why: "it is a link, which is not followed"}}
	if got := paths(tree); len(got) > 0 || !reflect.DeepEqual(tree.Unread, want) {
		t.Errorf("NgFiles() read %v, could not read %v, want only %v unread", got, tree.Unread, want)
	}
}

func TestNgFiles_ReadsEveryFolderInsideANg(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".ng/services/pg-18/vendor/init.sql"), "x")

	tree, err := Files{}.NgFiles(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}

	if got := paths(tree); !reflect.DeepEqual(got, map[string][]string{".": {".ng/services/pg-18/vendor/init.sql"}}) {
		t.Errorf("NgFiles() read %v, could not read %v", got, tree.Unread)
	}
}
