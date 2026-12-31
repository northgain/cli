package checkout

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/northgain/cli/internal/checkout/checkouttest"
	"github.com/northgain/cli/internal/ng"
)

const (
	apiRedis  = "apps/api/.ng/services/redis-8/service.toml"
	webRedis  = "apps/web/.ng/services/redis-8/service.toml"
	apiScript = "apps/api/.ng/services/redis-8/ng-service"
	webScript = "apps/web/.ng/services/redis-8/ng-service"
)

func tree(checkouts ...ng.CheckoutFiles) *checkouttest.Tree {
	return &checkouttest.Tree{Found: ng.CheckoutsFound{Checkouts: checkouts}}
}

func states(checks []ng.Check) map[string]ng.CheckState {
	got := map[string]ng.CheckState{}
	for _, check := range checks {
		got[check.Group+"/"+check.Name] = check.State
	}
	return got
}

func TestCheck_Run(t *testing.T) {
	file := checkouttest.File
	tests := []struct {
		name     string
		tree     *checkouttest.Tree
		settings checkouttest.Settings
		trackers checkouttest.Trackers
		want     map[string]ng.CheckState
	}{
		{
			name: "identical copies of a service pass",
			tree: tree(checkouttest.Checkout(".", file(apiRedis, "redis:8"), file(apiScript, "s"), file(webRedis, "redis:8"), file(webScript, "s"))),
			want: map[string]ng.CheckState{"Services/redis-8": ng.CheckOK, "/Trackers": ng.CheckOK},
		},
		{
			name: "differing copies of a service fail",
			tree: tree(checkouttest.Checkout(".", file(apiRedis, "redis:8"), file(apiScript, "s"), file(webRedis, "redis:8.2"), file(webScript, "s"))),
			want: map[string]ng.CheckState{"Services/redis-8": ng.CheckBroken, "/Trackers": ng.CheckOK},
		},
		{
			name: "copies that differ only in a file ng service start does not read pass",
			tree: tree(checkouttest.Checkout(".", file(apiRedis, "redis:8"), file(apiScript, "s"), file("apps/api/.ng/services/redis-8/README.md", "mine"), file(webRedis, "redis:8"), file(webScript, "s"))),
			want: map[string]ng.CheckState{"Services/redis-8": ng.CheckOK, "/Trackers": ng.CheckOK},
		},
		{
			name:     "a copy whose service.toml ng service start refuses fails",
			tree:     tree(checkouttest.Checkout(".", file(apiRedis, "redis:8"), file(apiScript, "s"), file(webRedis, "redis:8"), file(webScript, "s"))),
			settings: checkouttest.Settings{Problems: map[string]error{webRedis: errors.New("unknown key \"imgae\"")}},
			want:     map[string]ng.CheckState{"Services/redis-8": ng.CheckBroken, "/Trackers": ng.CheckOK},
		},
		{
			name: "a copy with no ng-service fails",
			tree: tree(checkouttest.Checkout(".", file(apiRedis, "redis:8"), file(apiScript, "s"), file(webRedis, "redis:8"))),
			want: map[string]ng.CheckState{"Services/redis-8": ng.CheckBroken, "/Trackers": ng.CheckOK},
		},
		{
			name: "no services pass",
			tree: tree(),
			want: map[string]ng.CheckState{"/Services": ng.CheckOK, "/Trackers": ng.CheckOK},
		},
		{
			name: "a prefix two checkouts define fails",
			tree: tree(
				checkouttest.Checkout("repos/cli", file(".ng/trackers/github-projects/api.toml", "api")),
				checkouttest.Checkout("repos/web", file(".ng/trackers/github-projects/web.toml", "api")),
			),
			want: map[string]ng.CheckState{"/Services": ng.CheckOK, "Trackers/api": ng.CheckBroken},
		},
		{
			name: "tracker files that cannot be read fail, and the other checkouts are still checked",
			tree: tree(
				checkouttest.Checkout("repos/cli", file(".ng/trackers/github-projects/cli.toml", "cli")),
				checkouttest.Checkout("repos/web", file(".ng/trackers/github-projects/web.toml", "web")),
			),
			trackers: checkouttest.Trackers{Problems: map[string]error{"repos/web": errors.New("repos/web/.ng/trackers/github-projects/web.toml: has no prefix")}},
			want:     map[string]ng.CheckState{"/Services": ng.CheckOK, "Trackers/cli": ng.CheckOK, "Tracker files/repos/web/": ng.CheckBroken},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Check{Tree: tt.tree, Settings: tt.settings, Trackers: tt.trackers, Git: &checkouttest.Git{}}.Run(t.Context(), CheckInput{Root: checkouttest.Root})
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(states(got.Checks), tt.want) {
				t.Errorf("Run() = %v, want %v", states(got.Checks), tt.want)
			}
		})
	}
}

func TestCheck_SecondRunFindsTheSame(t *testing.T) {
	found := tree(checkouttest.Checkout(".", checkouttest.File(apiRedis, "a"), checkouttest.File(webRedis, "b")))
	check := Check{Tree: found, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: &checkouttest.Git{}}

	first, err := check.Run(t.Context(), CheckInput{Root: checkouttest.Root})
	if err != nil {
		t.Fatal(err)
	}
	second, err := check.Run(t.Context(), CheckInput{Root: checkouttest.Root})
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(first, second) || found.Reads != 2 {
		t.Errorf("second Run() = %v after %v, with %d reads", second, first, found.Reads)
	}
}

func TestCheck_FailsWhenTheTreeCannotBeRead(t *testing.T) {
	walk := errors.New("lstat /home/dev/src: no such file or directory")
	check := Check{Tree: &checkouttest.Tree{Err: walk}, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: &checkouttest.Git{}}

	if _, err := check.Run(t.Context(), CheckInput{Root: checkouttest.Root}); !errors.Is(err, walk) {
		t.Errorf("Run() = %v, want %v", err, walk)
	}
}

func TestCheck_TwoClonesOfOneRepoDoNotClash(t *testing.T) {
	file := checkouttest.File
	found := tree(
		checkouttest.Checkout("cli", file(".ng/trackers/github-projects/api.toml", "api")),
		checkouttest.Checkout("cli-2", file(".ng/trackers/github-projects/api.toml", "api")),
		checkouttest.Checkout("docs", file("README.md", "no tracker files")),
	)
	git := &checkouttest.Git{Origins: map[string]string{
		checkouttest.Root + "/cli":   "git@github.com:northgain/cli.git",
		checkouttest.Root + "/cli-2": "https://github.com/northgain/cli",
	}}

	got, err := Check{Tree: found, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: git}.Run(t.Context(), CheckInput{Root: checkouttest.Root})
	if err != nil {
		t.Fatal(err)
	}

	if states(got.Checks)["Trackers/api"] != ng.CheckOK || !reflect.DeepEqual(git.Asked, []string{checkouttest.Root + "/cli", checkouttest.Root + "/cli-2"}) {
		t.Errorf("Run() = %v after asking git of %v, want api passing after asking of the two clones only", states(got.Checks), git.Asked)
	}
}

func TestCheck_ACloneGitCannotPlaceIsAWarning(t *testing.T) {
	found := tree(checkouttest.Checkout("cli", checkouttest.File(".ng/trackers/github-projects/api.toml", "api")))
	git := &checkouttest.Git{Err: errors.New(`git rev-parse: exec: "git": executable file not found in $PATH`)}

	got, err := Check{Tree: found, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: git}.Run(t.Context(), CheckInput{Root: checkouttest.Root})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]ng.CheckState{"/Services": ng.CheckOK, "Checkouts/cli/": ng.CheckBroken, "Trackers/api": ng.CheckOK}
	if !reflect.DeepEqual(states(got.Checks), want) || len(ng.OpenChecks(got.Checks)) > 0 {
		t.Errorf("Run() = %v, want %v with only a warning open", states(got.Checks), want)
	}
}

func TestCheck_FailsWhenCancelled(t *testing.T) {
	found := tree(checkouttest.Checkout("cli", checkouttest.File(".ng/trackers/github-projects/api.toml", "api")))
	git := &checkouttest.Git{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := Check{Tree: found, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: git}.Run(ctx, CheckInput{Root: checkouttest.Root})

	if !errors.Is(err, context.Canceled) || len(git.Asked) > 0 {
		t.Errorf("Run() = %v after asking git of %v, want %v before asking", err, git.Asked, context.Canceled)
	}
}

func TestCheck_ACloneWithATokenInItsOriginIsOneWithItsRepo(t *testing.T) {
	file := checkouttest.File
	found := tree(
		checkouttest.Checkout("cli", file(".ng/trackers/github-projects/api.toml", "api")),
		checkouttest.Checkout("cli-2", file(".ng/trackers/github-projects/api.toml", "api")),
	)
	git := &checkouttest.Git{Origins: map[string]string{
		checkouttest.Root + "/cli":   "https://github.com/northgain/cli",
		checkouttest.Root + "/cli-2": "https://x-access-token:abc@github.com/northgain/cli",
	}}

	got, err := Check{Tree: found, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: git}.Run(t.Context(), CheckInput{Root: checkouttest.Root})
	if err != nil {
		t.Fatal(err)
	}

	if states(got.Checks)["Trackers/api"] != ng.CheckOK {
		t.Errorf("Run() = %v, want api passing", states(got.Checks))
	}
}

func TestCheck_FailsWhenCancelledWhileGitRuns(t *testing.T) {
	found := tree(checkouttest.Checkout("cli", checkouttest.File(".ng/trackers/github-projects/api.toml", "api")))
	ctx, cancel := context.WithCancel(t.Context())
	git := &cancellingGit{cancel: cancel}

	_, err := Check{Tree: found, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: git}.Run(ctx, CheckInput{Root: checkouttest.Root})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run() = %v, want %v", err, context.Canceled)
	}
}

// cancellingGit is git cut short by a cancel while it runs.
type cancellingGit struct{ cancel context.CancelFunc }

func (g *cancellingGit) CheckoutOrigin(context.Context, string) (string, bool, error) {
	g.cancel()
	return "", false, fmt.Errorf("git rev-parse: %w", context.Canceled)
}

func TestCheck_AFolderThatIsNoCloneIsNotAskedOf(t *testing.T) {
	folder := checkouttest.Checkout(".", checkouttest.File("apps/api/.ng/trackers/github-projects/api.toml", "api"))
	folder.Top = ""
	git := &checkouttest.Git{Err: errors.New("fatal: not a git repository")}

	got, err := Check{Tree: tree(folder), Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: git}.Run(t.Context(), CheckInput{Root: checkouttest.Root})
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]ng.CheckState{"/Services": ng.CheckOK, "Trackers/api": ng.CheckOK}
	if !reflect.DeepEqual(states(got.Checks), want) || len(git.Asked) > 0 {
		t.Errorf("Run() = %v after asking git of %v, want %v without asking", states(got.Checks), git.Asked, want)
	}
}
