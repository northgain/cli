package architecture

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

// github is the origin a release is made from. In a test, git reads it as a bare repo beside the clone.
const github = "https://github.com/northgain/cli.git"

// release is a clone whose origin, a bare repo beside it, stands in for GitHub.
// The fakes in testdata/deploy log what they are asked to FAKE_LOG.
type release struct {
	t      *testing.T
	work   string
	origin string
	log    string
	env    map[string]string
}

func newRelease(t *testing.T) *release {
	t.Helper()
	dir := t.TempDir()
	fakes, err := filepath.Abs(filepath.Join("testdata", "deploy"))
	if err != nil {
		t.Fatal(err)
	}
	r := &release{
		t:      t,
		work:   filepath.Join(dir, "work"),
		origin: filepath.Join(dir, "origin.git"),
		log:    filepath.Join(dir, "log"),
	}
	r.env = map[string]string{
		"PATH":                fakes + ":/usr/bin:/bin",
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME":     "Test",
		"GIT_AUTHOR_EMAIL":    "test@example.com",
		"GIT_COMMITTER_NAME":  "Test",
		"GIT_COMMITTER_EMAIL": "test@example.com",
		"FAKE_LOG":            r.log,
		"GIT_CONFIG_COUNT":    "1",
		"GIT_CONFIG_KEY_0":    "url." + r.origin + ".insteadOf",
		"GIT_CONFIG_VALUE_0":  github,
	}
	r.git(dir, "init", "-q", "--bare", "--initial-branch", "main", r.origin)
	r.git(dir, "clone", "-q", github, r.work)
	r.copy(filepath.Join("scripts", "deploy"), 0o755)
	r.copy(".gitignore", 0o644)
	r.git(r.work, "add", ".")
	r.commit()
	r.git(r.work, "push", "-q", "origin", "main")
	return r
}

// copy puts the repo's own file in the clone, so the test runs what a release runs.
func (r *release) copy(path string, mode os.FileMode) {
	r.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	to := filepath.Join(r.work, path)
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(to, data, mode); err != nil {
		r.t.Fatal(err)
	}
}

func (r *release) git(dir string, args ...string) string {
	r.t.Helper()
	result, err := command.Runner{}.RunWithOptions(r.t.Context(), command.Options{Env: r.env}, "git", append([]string{"-C", dir}, args...)...)
	if err != nil {
		r.t.Fatal(result.Explain(err))
	}
	return strings.TrimSpace(result.Stdout)
}

func (r *release) commit() {
	r.t.Helper()
	r.git(r.work, "commit", "-q", "--allow-empty", "-m", "change")
}

// released makes HEAD a published release with this tag, as an earlier run would have.
func (r *release) released(tag string) {
	r.t.Helper()
	r.git(r.work, "tag", tag)
	r.git(r.work, "push", "-q", "origin", "refs/tags/"+tag)
}

func (r *release) deploy(args ...string) (string, int) {
	r.t.Helper()
	result, err := command.Runner{}.RunWithOptions(r.t.Context(), command.Options{Env: r.env}, filepath.Join(r.work, "scripts", "deploy"), args...)
	var exit *command.ExitError
	if err != nil && !errors.As(err, &exit) {
		r.t.Fatal(err)
	}
	code := 0
	if exit != nil {
		code = exit.Code
	}
	return result.Stdout + result.Stderr, code
}

func (r *release) tags(dir string) []string {
	r.t.Helper()
	return strings.Fields(r.git(dir, "tag", "--list"))
}

func (r *release) logged() string {
	r.t.Helper()
	data, err := os.ReadFile(r.log)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

func TestDeploy_PublishesTheNextVersion(t *testing.T) {
	tests := []struct {
		name  string
		part  string
		tags  []string
		setup func(r *release)
		want  string
	}{
		{name: "patch", part: "patch", tags: []string{"v1.2.3"}, want: "v1.2.4"},
		{name: "minor", part: "minor", tags: []string{"v1.2.3"}, want: "v1.3.0"},
		{name: "major", part: "major", tags: []string{"v1.2.3"}, want: "v2.0.0"},
		{name: "a version past nine sorts as a number", part: "patch", tags: []string{"v1.10.0", "v1.9.9"}, want: "v1.10.1"},
		{name: "a pre-release is not a version", part: "patch", tags: []string{"v1.2.3", "v1.3.0-rc1"}, want: "v1.2.4"},
		{name: "the first release", part: "minor", want: "v0.1.0"},
		{
			name: "a tag only GitHub has counts", part: "patch", tags: []string{"v1.2.3"}, want: "v1.2.4",
			setup: func(r *release) { r.git(r.work, "tag", "-d", "v1.2.3") },
		},
		{
			name: "tags a killed run left on the Mac do not count", part: "patch", want: "v0.0.1",
			setup: func(r *release) {
				r.git(r.work, "tag", "v0.0.2", "HEAD~1")
				r.git(r.work, "tag", "v0.0.1")
			},
		},
		{
			name: "a Mac that signs tags", part: "patch", want: "v0.0.1",
			setup: func(r *release) {
				r.env["GIT_CONFIG_COUNT"] = "2"
				r.env["GIT_CONFIG_KEY_1"] = "tag.gpgSign"
				r.env["GIT_CONFIG_VALUE_1"] = "true"
				r.env["GIT_EDITOR"] = "false"
			},
		},
		{
			name: "a pre-release on main's last commit is not a release", part: "patch", want: "v0.0.1",
			setup: func(r *release) { r.released("v0.1.0-rc1") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRelease(t)
			for _, tag := range tt.tags {
				r.released(tag)
				r.commit()
			}
			if len(tt.tags) == 0 {
				r.commit()
			}
			r.git(r.work, "push", "-q", "origin", "main")
			if tt.setup != nil {
				tt.setup(r)
			}
			head := r.git(r.work, "rev-parse", "HEAD")

			out, code := r.deploy(tt.part)

			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			if got := r.git(r.origin, "rev-parse", "refs/tags/"+tt.want+"^{commit}"); got != head {
				t.Errorf("origin's %s is on %s, want HEAD %s", tt.want, got, head)
			}
			dist := filepath.Join("dist", tt.want)
			wantRelease := "gh release create " + tt.want + " --repo northgain/cli --target " + head + " --title ng " + tt.want +
				" --generate-notes " + filepath.Join(dist, "ng-darwin-arm64") + " " + filepath.Join(dist, "checksums.txt")
			if log := r.logged(); !strings.Contains(log, wantRelease) {
				t.Errorf("the release was not created with the binary and checksums:\n%s\nwant a line:\n%s", log, wantRelease)
			}
		})
	}
}

func TestDeploy_BuildsAStaticAppleSiliconBinaryWithItsChecksum(t *testing.T) {
	r := newRelease(t)

	if out, code := r.deploy("patch"); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}

	log := r.logged()
	if !strings.Contains(log, "mise which go") {
		t.Errorf("the build did not use the Go that mise.toml pins:\n%s", log)
	}
	if !strings.Contains(log, "CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath") {
		t.Errorf("the build was not a static Apple silicon build:\n%s", log)
	}
	dist := filepath.Join(r.work, "dist", "v0.0.1")
	binary, err := os.ReadFile(filepath.Join(dist, "ng-darwin-arm64"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(binary)
	checksums, err := os.ReadFile(filepath.Join(dist, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if want := hex.EncodeToString(sum[:]) + "  ng-darwin-arm64\n"; string(checksums) != want {
		t.Errorf("checksums.txt is %q, want %q", checksums, want)
	}
}

func TestDeploy_RefusesAndPublishesNothing(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		setup    func(r *release)
		wantCode int
		want     string
		// asked is whether the script got as far as asking GitHub for the release.
		asked bool
	}{
		{name: "no part", wantCode: 2, want: "usage: scripts/deploy major|minor|patch"},
		{name: "an unknown part", args: []string{"huge"}, wantCode: 2, want: "usage: scripts/deploy major|minor|patch"},
		{name: "two parts", args: []string{"patch", "minor"}, wantCode: 2, want: "usage: scripts/deploy major|minor|patch"},
		{
			name: "origin is another repo", args: []string{"patch"}, wantCode: 1,
			want:  "origin is git@github.com:someone/cli.git, not northgain/cli",
			setup: func(r *release) { r.git(r.work, "remote", "set-url", "origin", "git@github.com:someone/cli.git") },
		},
		{
			name: "another branch", args: []string{"patch"}, wantCode: 1, want: "deploy releases main, and this is on topic",
			setup: func(r *release) { r.git(r.work, "switch", "-q", "-c", "topic") },
		},
		{
			name: "a changed file", args: []string{"patch"}, wantCode: 1, want: "main has changes no commit holds",
			setup: func(r *release) {
				if err := os.WriteFile(filepath.Join(r.work, "notes.txt"), []byte("draft\n"), 0o644); err != nil {
					r.t.Fatal(err)
				}
			},
		},
		{
			name: "an unpushed commit", args: []string{"patch"}, wantCode: 1, want: "main is not the same commit as origin/main",
			setup: func(r *release) { r.commit() },
		},
		{
			name: "a commit only GitHub has", args: []string{"patch"}, wantCode: 1, want: "main is not the same commit as origin/main",
			setup: func(r *release) {
				r.commit()
				r.git(r.work, "push", "-q", "origin", "main")
				r.git(r.work, "reset", "-q", "--hard", "HEAD~1")
			},
		},
		{
			name: "CI failed", args: []string{"patch"}, wantCode: 1, want: "CI has not passed on main's last commit: failure",
			setup: func(r *release) { r.env["FAKE_RUNS"] = `[{"status":"completed","conclusion":"failure"}]` },
		},
		{
			name: "CI is still running", args: []string{"patch"}, wantCode: 1, want: "CI has not passed on main's last commit: still running",
			setup: func(r *release) { r.env["FAKE_RUNS"] = `[{"status":"in_progress","conclusion":""}]` },
		},
		{
			name: "CI never ran", args: []string{"patch"}, wantCode: 1, want: "CI has not passed on main's last commit: never ran",
			setup: func(r *release) { r.env["FAKE_RUNS"] = `[]` },
		},
		{
			name: "main is already released", args: []string{"patch"}, wantCode: 1, want: "main's last commit is already released as v1.2.3",
			setup: func(r *release) { r.released("v1.2.3") },
		},
		{
			name: "the binary prints another version", args: []string{"patch"}, wantCode: 1,
			want:  "the binary says \"ng v9.9.9\", not \"ng v0.0.1\"",
			setup: func(r *release) { r.env["FAKE_STAMP"] = "v9.9.9" },
		},
		{
			name: "GitHub refuses the release", args: []string{"patch"}, wantCode: 1, want: "HTTP 422: Validation Failed",
			setup: func(r *release) { r.env["FAKE_RELEASE_FAILS"] = "1" },
			asked: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRelease(t)
			if tt.setup != nil {
				tt.setup(r)
			}
			before := r.tags(r.work)

			out, code := r.deploy(tt.args...)

			if code != tt.wantCode {
				t.Errorf("exit %d, want %d", code, tt.wantCode)
			}
			if !strings.Contains(out, tt.want) {
				t.Errorf("output:\n%s\nwant it to say: %s", out, tt.want)
			}
			if got := r.tags(r.work); !slices.Equal(got, before) {
				t.Errorf("the clone's tags are %v, want them unchanged: %v", got, before)
			}
			if got := r.tags(r.origin); !slices.Equal(got, before) {
				t.Errorf("origin's tags are %v, want them unchanged: %v", got, before)
			}
			if asked := strings.Contains(r.logged(), "gh release create"); asked != tt.asked {
				t.Errorf("asked GitHub for a release: %t, want %t:\n%s", asked, tt.asked, r.logged())
			}
		})
	}
}

func TestDeploy_SecondRunPublishesNothing(t *testing.T) {
	r := newRelease(t)
	if out, code := r.deploy("patch"); code != 0 {
		t.Fatalf("first run: exit %d:\n%s", code, out)
	}

	out, code := r.deploy("patch")

	if code != 1 || !strings.Contains(out, "already released as v0.0.1") {
		t.Errorf("second run: exit %d:\n%s\nwant exit 1, saying main is already released as v0.0.1", code, out)
	}

	if got := strings.Count(r.logged(), "gh release create"); got != 1 {
		t.Errorf("created %d releases, want 1", got)
	}
}
