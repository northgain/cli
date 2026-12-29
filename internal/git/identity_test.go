package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

func TestIdentity_ReadsTheNameAndEmailOfTheGlobalConfig(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   ng.GitIdentity
	}{
		{name: "both set", config: "[user]\n\tname = Dev Eloper\n\temail = dev@example.com\n", want: ng.GitIdentity{Name: "Dev Eloper", Email: "dev@example.com"}},
		{name: "only a name", config: "[user]\n\tname = Dev\n", want: ng.GitIdentity{Name: "Dev"}},
		{name: "neither", config: "[core]\n\tautocrlf = false\n"},
		{name: "in a file the global config includes", config: "[include]\n\tpath = included\n", want: ng.GitIdentity{Name: "Dev Eloper", Email: "dev@example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateGit(t)
			global := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(global, []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			included := "[user]\n\tname = Dev Eloper\n\temail = dev@example.com\n"
			if err := os.WriteFile(filepath.Join(filepath.Dir(global), "included"), []byte(included), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", global)

			got, err := New(command.Runner{}).Identity(t.Context())

			if err != nil || got != tt.want {
				t.Errorf("Identity() = %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}

func TestIdentity_NoGlobalConfigIsNoIdentity(t *testing.T) {
	isolateGit(t)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "missing"))

	got, err := New(command.Runner{}).Identity(t.Context())

	if err != nil || got != (ng.GitIdentity{}) {
		t.Errorf("Identity() = %+v, %v, want nothing", got, err)
	}
}

func TestIdentity_ReturnsAConfigGitCannotRead(t *testing.T) {
	isolateGit(t)
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[user\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	if _, err := New(command.Runner{}).Identity(t.Context()); err == nil {
		t.Error("Identity() succeeded on a config git cannot read")
	}
}

func TestIdentity_IsTheSameWhicheverRepoNgRunsIn(t *testing.T) {
	isolateGit(t)
	dir := t.TempDir()
	work := filepath.Join(dir, "work")
	run(t, dir, "init", "--quiet", work)
	global := filepath.Join(dir, "gitconfig")
	config := "[user]\n\tname = Personal\n\temail = me@example.com\n[includeIf \"gitdir:" + work + "/\"]\n\tpath = work.inc\n"
	if err := os.WriteFile(global, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "work.inc"), []byte("[user]\n\tname = Work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Chdir(work)

	got, err := New(command.Runner{}).Identity(t.Context())

	if want := (ng.GitIdentity{Name: "Personal", Email: "me@example.com"}); err != nil || got != want {
		t.Errorf("Identity() in a repo an includeIf matches = %+v, %v, want %+v", got, err, want)
	}
}
