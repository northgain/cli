package cli

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup"
	"github.com/northgain/cli/internal/setup/setuptest"
)

const (
	cliRepoURL    = "git@github.com:northgain/cli.git"
	cliRepoMirror = setuptest.MirrorsDir + "/github.com/northgain/cli.git"
)

// repoMac is a Mac whose config file lists the repos at urls, and has no mirror.
func repoMac(urls ...string) (setup.Repos, *setuptest.Config, *setuptest.Git) {
	config := &setuptest.Config{Exists: true, Repos: urls}
	git := &setuptest.Git{}
	return setup.Repos{Config: config, Git: git, Dir: setuptest.MirrorsDir}, config, git
}

func TestRun_RepoAdd(t *testing.T) {
	added := func() (setup.Repos, *setuptest.Config, *setuptest.Git) {
		repos, config, git := repoMac(cliRepoURL)
		git.Origins = map[string]string{cliRepoMirror: cliRepoURL}
		return repos, config, git
	}
	tests := []struct {
		name     string
		args     []string
		mac      func() (setup.Repos, *setuptest.Config, *setuptest.Git)
		wantCode int
	}{
		{name: "a new repo is mirrored then added", args: []string{"repo", "add", cliRepoURL}, mac: func() (setup.Repos, *setuptest.Config, *setuptest.Git) { return repoMac() }, wantCode: exitOK},
		{name: "a new repo as JSON", args: []string{"repo", "add", cliRepoURL, "--json"}, mac: func() (setup.Repos, *setuptest.Config, *setuptest.Git) { return repoMac() }, wantCode: exitOK},
		{name: "an added repo by another address is fetched", args: []string{"repo", "add", "https://github.com/northgain/cli"}, mac: added, wantCode: exitOK},
		{name: "an added repo as JSON", args: []string{"repo", "add", cliRepoURL, "--json"}, mac: added, wantCode: exitOK},
		{name: "an address holding a token is refused and not repeated", args: []string{"repo", "add", "https://ghp_abc123@github.com/northgain/cli"}, mac: func() (setup.Repos, *setuptest.Config, *setuptest.Git) { return repoMac() }, wantCode: exitError},
		{name: "a refused address as JSON has the diagnostic", args: []string{"repo", "add", "/srv/git/cli.git", "--json"}, mac: func() (setup.Repos, *setuptest.Config, *setuptest.Git) { return repoMac() }, wantCode: exitError},
		{name: "add needs a url", args: []string{"repo", "add"}, mac: func() (setup.Repos, *setuptest.Config, *setuptest.Git) { return repoMac() }, wantCode: exitError},
		{name: "repo with no subcommand prints its help", args: []string{"repo"}, mac: func() (setup.Repos, *setuptest.Config, *setuptest.Git) { return repoMac() }, wantCode: exitOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repos, _, _ := tt.mac()
			stdout, stderr, code := runRepoNg(t, repos, tt.args...)

			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if strings.Contains(stdout.String()+stderr.String(), "ghp_abc123") {
				t.Error("ng repeated the token")
			}
			golden(t, "stdout", stdout.Bytes())
			golden(t, "stderr", stderr.Bytes())
		})
	}
}

func TestRun_RepoAddThatFailsAfterTheMirrorSaysTheMirrorWasMade(t *testing.T) {
	repos, config, _ := repoMac()
	config.AddRepoErr = errors.New("config.toml: permission denied")

	stdout, stderr, code := runRepoNg(t, repos, "repo", "add", cliRepoURL)

	if code != exitError {
		t.Errorf("exit code = %d, want %d", code, exitError)
	}
	if want := "Mirrored github.com/northgain/cli into " + cliRepoMirror + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if want := "ng: repo add: list the repo: config.toml: permission denied\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func runRepoNg(t *testing.T, repos setup.Repos, args ...string) (stdout, stderr *bytes.Buffer, code int) {
	t.Helper()
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	app := App{Stdout: stdout, Stderr: stderr, Setup: setup.Setup{Repos: repos}}
	return stdout, stderr, app.Run(t.Context(), args)
}

func TestRun_SetupMenuListsTheReposAndAddsOne(t *testing.T) {
	repos, config, git := repoMac("https://github.com/northgain/monorepo")
	p, code := startSetupWithRepos(t, repos, config)

	screen := p.readUntil(t, whatNext)
	p.typeKeys(t, "2\r")
	screen += p.readUntil(t, menuPrompt)
	p.typeKeys(t, "1\r")
	screen += p.readUntil(t, menuPrompt)
	p.typeKeys(t, cliRepoURL+"\r")
	screen += p.readUntil(t, menuPrompt)
	p.typeKeys(t, "2\r")
	screen += p.readUntil(t, menuPrompt)
	p.typeKeys(t, "3\r")

	// The monorepo has no mirror, so setup ends with that check open.
	if got := within(t, "setup to end", func() int { return <-code }); got != exitError {
		t.Errorf("exit code = %d, want %d", got, exitError)
	}
	if want := []string{"https://github.com/northgain/monorepo", cliRepoURL}; !slices.Equal(config.Repos, want) {
		t.Errorf("config lists %v, want %v", config.Repos, want)
	}
	if want := []string{cliRepoMirror}; !slices.Equal(git.Mirrored, want) {
		t.Errorf("mirrored %v, want %v", git.Mirrored, want)
	}
	golden(t, "screen", []byte(strings.ReplaceAll(screen, "\r", "")))
}

func TestRun_SetupMenuShowsARefusedAddressAndAnEmptyAnswerGoesBack(t *testing.T) {
	repos, config, git := repoMac()
	p, code := startSetupWithRepos(t, repos, config)
	p.readUntil(t, whatNext)
	for _, key := range []string{"2", "1"} {
		p.typeKeys(t, key+"\r")
		p.readUntil(t, menuPrompt)
	}

	p.typeKeys(t, "/srv/git/cli.git\r")
	refused := p.readUntil(t, menuPrompt)
	p.typeKeys(t, "1\r")
	p.readUntil(t, menuPrompt)
	p.typeKeys(t, "\r")
	back := p.readUntil(t, menuPrompt)

	if want := "ng cannot use that address as a repo\r\n  a repo's address must be an https or ssh address"; !strings.Contains(refused, want) {
		t.Errorf("screen = %q, want it to say why the address was refused", refused)
	}
	if want := "Repos\r\n  No repo is added yet.\r\n\r\n  1. Add a repo\r\n  2. Back" + menuPrompt; !strings.HasSuffix(refused, want) || !strings.HasSuffix(back, want) {
		t.Errorf("screens = %q and %q, want the Repos page after each", refused, back)
	}
	if len(config.Repos) > 0 || len(git.Mirrored) > 0 {
		t.Errorf("listed %v, mirrored %v, want nothing changed", config.Repos, git.Mirrored)
	}
	p.typeKeys(t, "\x03")
	within(t, "setup to end", func() int { return <-code })
}

// startSetupWithRepos runs ng setup on a terminal, with every program working, one harness added and logged in, and repos,
// whose settings file is config.
func startSetupWithRepos(t *testing.T, repos setup.Repos, config *setuptest.Config) (prompt, <-chan int) {
	t.Helper()
	keychain := &setuptest.Keychain{Stored: map[string]string{"fake.acme": "tok-stored"}}
	config.Harnesses, config.DefaultHarness = []string{"fake"}, "fake"
	return startNgWith(t, setup.Machine{Config: config, Keychain: keychain, Harnesses: []ng.Harness{ngtest.Harness{}}}, repos, "setup")
}
