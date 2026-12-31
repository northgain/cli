package cli

import (
	"bytes"
	"errors"
	"testing"

	"github.com/northgain/cli/internal/checkout"
	"github.com/northgain/cli/internal/checkout/checkouttest"
	"github.com/northgain/cli/internal/ng"
)

func TestRun_Check(t *testing.T) {
	file, at := checkouttest.File, checkouttest.Checkout
	alike := ng.CheckoutsFound{Checkouts: []ng.CheckoutFiles{
		at(".", file("apps/api/.ng/services/redis-8/service.toml", "redis:8"), file("apps/api/.ng/services/redis-8/ng-service", "s"),
			file("apps/web/.ng/services/redis-8/service.toml", "redis:8"), file("apps/web/.ng/services/redis-8/ng-service", "s")),
		at("repos/cli", file(".ng/trackers/github-projects/cli.toml", "cli")),
	}}
	differ := ng.CheckoutsFound{Checkouts: []ng.CheckoutFiles{
		at(".", file("apps/api/.ng/services/redis-8/service.toml", "redis:8"), file("apps/api/.ng/services/redis-8/ng-service", "s"),
			file("apps/web/.ng/services/redis-8/service.toml", "redis:8.2"), file("apps/web/.ng/services/redis-8/ng-service", "s")),
	}}
	unusable := ng.CheckoutsFound{Checkouts: []ng.CheckoutFiles{
		at(".", file("apps/api/.ng/services/redis-8/service.toml", "redis:8"), file("apps/api/.ng/services/redis-8/ng-service", "s"),
			file("apps/web/.ng/services/redis-8/service.toml", "redis:8")),
	}}
	unread := ng.CheckoutsFound{Unread: []ng.Unread{{Repo: ng.Repo{Name: "."}, Path: "private", Why: "open /home/dev/src/private: permission denied"}}}
	tests := []struct {
		name     string
		args     []string
		tree     *checkouttest.Tree
		problem  error
		wantCode int
		wantRead bool
	}{
		{name: "identical copies pass and exit 0", args: []string{"check"}, tree: &checkouttest.Tree{Found: alike}, wantCode: exitOK, wantRead: true},
		{name: "differing copies fail naming both folders and exit 1", args: []string{"check"}, tree: &checkouttest.Tree{Found: differ}, wantCode: exitError, wantRead: true},
		{name: "a copy ng service start cannot use fails and exits 1", args: []string{"check"}, tree: &checkouttest.Tree{Found: unusable}, wantCode: exitError, wantRead: true},
		{name: "nothing found passes", args: []string{"check"}, tree: &checkouttest.Tree{}, wantCode: exitOK, wantRead: true},
		{name: "a place not read is a warning and exits 0", args: []string{"check"}, tree: &checkouttest.Tree{Found: unread}, wantCode: exitOK, wantRead: true},
		{name: "a pass as JSON carries the same facts", args: []string{"check", "--json"}, tree: &checkouttest.Tree{Found: alike}, wantCode: exitOK, wantRead: true},
		{name: "a failure as JSON carries the diagnostic and exits 1", args: []string{"check", "--json"}, tree: &checkouttest.Tree{Found: differ}, wantCode: exitError, wantRead: true},
		{name: "a folder that cannot be walked fails and prints nothing", args: []string{"check"}, tree: &checkouttest.Tree{Err: errors.New("lstat /home/dev/src: no such file or directory")}, wantCode: exitError, wantRead: true},
		{name: "a folder ng cannot find fails before reading", args: []string{"check"}, tree: &checkouttest.Tree{}, problem: errors.New("find the folder ng runs in: getwd: no such file or directory"), wantCode: exitError},
		{name: "check takes no argument", args: []string{"check", "apps"}, tree: &checkouttest.Tree{}, wantCode: exitError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			app := App{Stdout: &stdout, Stderr: &stderr, Checkouts: Checkouts{
				Check: checkout.Check{Tree: tt.tree, Settings: checkouttest.Settings{}, Trackers: checkouttest.Trackers{}, Git: &checkouttest.Git{}}, Dir: checkouttest.Root, Problem: tt.problem,
			}}

			code := app.Run(t.Context(), tt.args)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if read := tt.tree.Reads > 0; read != tt.wantRead {
				t.Errorf("the folders were read = %t, want %t", read, tt.wantRead)
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}
