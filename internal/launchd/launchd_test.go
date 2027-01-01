package launchd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

// fakeLaunchd is launchd with the agents loaded, which still has one it was told to unload for the next lingers looks.
type fakeLaunchd struct {
	loaded  map[string]bool
	lingers int
	// refuses is launchctl's words for why it loads nothing, and unsure is the agent it cannot say whether it has.
	refuses string
	unsure  string
	// did is each launchctl command that changes something, with how the agent's file stood then.
	did []string
	// file is looked at as each command runs.
	file string
}

func (f *fakeLaunchd) reply(call commandtest.Call) (command.Result, error) {
	verb, label := call.Args[0], filepath.Base(call.Args[len(call.Args)-1])
	if verb != "print" {
		_, err := os.Stat(f.file)
		f.did = append(f.did, map[bool]string{true: verb + " with a file", false: verb}[err == nil])
	}
	switch verb {
	case "bootstrap":
		if f.refuses != "" {
			return command.Result{Stderr: f.refuses}, &command.ExitError{Name: call.Name, Code: 5}
		}
		f.loaded[strings.TrimSuffix(label, suffix)] = true
	case "bootout":
		if f.lingers == 0 {
			delete(f.loaded, label)
		}
	case "print":
		if label == f.unsure {
			return command.Result{Stderr: "Input/output error"}, &command.ExitError{Name: call.Name, Code: 5}
		}
		there := f.loaded[label]
		if slices.ContainsFunc(f.did, func(did string) bool { return strings.HasPrefix(did, "bootout") }) && f.lingers > 0 {
			if f.lingers--; f.lingers == 0 {
				delete(f.loaded, label)
			}
		}
		if !there {
			return command.Result{}, &command.ExitError{Name: call.Name, Code: 113}
		}
	}
	return command.Result{}, nil
}

// newMac is a Mac with no LaunchAgent, and the one the ng at a path with a space wants.
func newMac(t *testing.T) (CLI, *fakeLaunchd, ng.LaunchAgent) {
	t.Helper()
	home := t.TempDir()
	where := ng.LaunchAgentPlace{Dir: filepath.Join(home, "Library", "LaunchAgents"), Logs: filepath.Join(home, "logs"), UID: 501}
	agent := where.For(ng.BuildHub, "/tmp/R&D builds/ng")
	agent.SearchPath = "/opt/homebrew/bin:/usr/bin"
	fake := &fakeLaunchd{loaded: map[string]bool{}, file: agent.File}
	return New(&commandtest.Runner{Reply: fake.reply}, where), fake, agent
}

func find(t *testing.T, launchd CLI, agent ng.LaunchAgent) ng.LaunchAgentState {
	t.Helper()
	found, err := launchd.Find(t.Context(), agent)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	return found
}

func TestInstall_WritesAFileAndLoadsIt(t *testing.T) {
	launchd, fake, agent := newMac(t)
	before := find(t, launchd, agent)

	_, err := launchd.Install(t.Context(), agent)

	if err != nil || before.There() {
		t.Fatalf("Install() = %v on a Mac that held %+v", err, before)
	}
	if got := find(t, launchd, agent); got != (ng.LaunchAgentState{File: ng.LaunchAgentCurrent, Loaded: true}) {
		t.Errorf("found %+v after, want the file current and loaded", got)
	}
	if want := []string{"bootstrap with a file"}; !slices.Equal(fake.did, want) {
		t.Errorf("launchctl did %q, want %q", fake.did, want)
	}
	for path, mode := range map[string]os.FileMode{agent.File: 0o644, agent.Log: 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v, want mode %v", path, info, err, mode)
		}
	}
	content, err := os.ReadFile(agent.File)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<string>/tmp/R&amp;D builds/ng</string>\n\t\t<string>run</string>",
		"<key>PATH</key>\n\t\t<string>/opt/homebrew/bin:/usr/bin</string>",
		"<key>SuccessfulExit</key>\n\t\t<false/>",
		"<key>RunAtLoad</key>\n\t<true/>",
	} {
		if !strings.Contains(string(content), want) {
			t.Errorf("the file lacks %q:\n%s", want, content)
		}
	}
}

func TestInstall_AnotherProgramsFileIsReplacedOnceTheLoadedOneIsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		launchd, fake, agent := newMac(t)
		if _, err := launchd.Install(t.Context(), agent); err != nil {
			t.Fatal(err)
		}
		fake.did, fake.lingers = nil, 3
		agent.SearchPath = "/usr/bin"
		before := find(t, launchd, agent)

		_, err := launchd.Install(t.Context(), agent)

		if err != nil || before.File != ng.LaunchAgentOutdated {
			t.Fatalf("Install() = %v over %+v, want it to replace an outdated file", err, before)
		}
		if want := []string{"bootout with a file", "bootstrap with a file"}; !slices.Equal(fake.did, want) || fake.lingers != 0 {
			t.Errorf("launchctl did %q with the old one still there for %d looks, want %q once it is gone", fake.did, fake.lingers, want)
		}
		if got := find(t, launchd, agent); got.File != ng.LaunchAgentCurrent || !got.Loaded {
			t.Errorf("found %+v after, want the new one loaded", got)
		}
	})
}

func TestInstall_CutShortWhileTheOldOneEndsLeavesTheOldFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		launchd, fake, agent := newMac(t)
		if _, err := launchd.Install(t.Context(), agent); err != nil {
			t.Fatal(err)
		}
		fake.lingers = 1 << 20
		agent.SearchPath = "/usr/bin"
		ctx, cancel := context.WithTimeout(t.Context(), 2*betweenLooks)
		defer cancel()

		wrote, err := launchd.Install(ctx, agent)

		if wrote || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Install() = %t, %v, want it cut short with nothing written", wrote, err)
		}
		if got := find(t, launchd, agent); got.File != ng.LaunchAgentOutdated {
			t.Errorf("found %+v, want the file still the old one, so the next setup installs it", got)
		}
	})
}

func TestInstall_SaysWhyLaunchdRefusedIt(t *testing.T) {
	launchd, fake, agent := newMac(t)
	fake.refuses = "Bootstrap failed: 125: Domain does not support specified action\n"

	wrote, err := launchd.Install(t.Context(), agent)

	if !wrote || err == nil || !strings.Contains(err.Error(), "Domain does not support specified action") {
		t.Errorf("Install() = %t, %v, want the file written, and launchctl's own words", wrote, err)
	}
	if got := find(t, launchd, agent); got.File != ng.LaunchAgentCurrent || got.Loaded {
		t.Errorf("found %+v, want a file that is not loaded, which the next setup loads", got)
	}
}

func TestRemove_TakesAwayAllThereIsAndASecondChangesNothing(t *testing.T) {
	launchd, fake, agent := newMac(t)
	if _, err := launchd.Install(t.Context(), agent); err != nil {
		t.Fatal(err)
	}

	err := launchd.Remove(t.Context(), agent)

	if err != nil || find(t, launchd, agent).There() {
		t.Errorf("Remove() = %v leaving %+v, want nothing left", err, find(t, launchd, agent))
	}
	if _, err := os.Stat(agent.Log); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the log: %v, want it gone", err)
	}
	fake.did = nil
	if err := launchd.Remove(t.Context(), agent); err != nil || len(fake.did) != 0 {
		t.Errorf("a second Remove() = %v, doing %q, want nothing done", err, fake.did)
	}
}

func TestRemove_KeepsTheFileOfOneLaunchdMayStillHave(t *testing.T) {
	launchd, fake, agent := newMac(t)
	if _, err := launchd.Install(t.Context(), agent); err != nil {
		t.Fatal(err)
	}
	fake.unsure = agent.Label

	err := launchd.Remove(t.Context(), agent)

	if err == nil || !strings.Contains(err.Error(), "Input/output error") {
		t.Errorf("Remove() = %v, want launchctl's own words", err)
	}
	if _, err := os.Stat(agent.File); err != nil {
		t.Errorf("the file: %v, want it kept", err)
	}
}

func TestInstalled_ListsTheRestBesideOneLaunchdCannotAnswerFor(t *testing.T) {
	launchd, fake, agent := newMac(t)
	release := launchd.where.For(ng.ReleaseHub, "/usr/local/bin/ng")
	for _, each := range []ng.LaunchAgent{agent, release} {
		if _, err := launchd.Install(t.Context(), each); err != nil {
			t.Fatal(err)
		}
	}
	fake.unsure = release.Label

	got, err := launchd.Installed(t.Context())

	if err == nil || len(got) != 1 || got[0].Label != agent.Label {
		t.Errorf("Installed() = %+v, %v, want the build's, and an error for the release's", got, err)
	}
}

func TestStart_StartsItInPlaceOfOneThatRuns(t *testing.T) {
	runner := &commandtest.Runner{}
	where := ng.LaunchAgentPlace{Dir: "/a", Logs: "/b", UID: 501}

	err := New(runner, where).Start(t.Context(), where.For(ng.ReleaseHub, "/ng"))

	if want := []string{"launchctl", "kickstart", "-k", "gui/501/com.northgain.ng"}; err != nil || !slices.Equal(runner.Last().Command(), want) {
		t.Errorf("Start() = %v after %q, want %q", err, runner.Last().Command(), want)
	}
}

func TestSearchPath_IsTheInstalledFiles(t *testing.T) {
	launchd, _, agent := newMac(t)
	if got := launchd.SearchPath(agent); len(got) != 0 {
		t.Errorf("SearchPath() = %q with no file, want none", got)
	}
	if _, err := launchd.Install(t.Context(), agent); err != nil {
		t.Fatal(err)
	}

	if got := launchd.SearchPath(agent); !slices.Equal(got, []string{"/opt/homebrew/bin", "/usr/bin"}) {
		t.Errorf("SearchPath() = %q, want the file's two folders", got)
	}
}

func TestInstalled_IsEachNgsWithItsProgram(t *testing.T) {
	launchd, fake, agent := newMac(t)
	none, err := launchd.Installed(t.Context())
	if err != nil || len(none) != 0 {
		t.Fatalf("Installed() = %+v, %v with no folder, want none", none, err)
	}
	if _, err := launchd.Install(t.Context(), agent); err != nil {
		t.Fatal(err)
	}
	unread := launchd.where.For(ng.ReleaseHub, "/tmp/other/ng")
	for _, file := range []string{unread.File, filepath.Join(launchd.where.Dir, "com.northgain.ng.notahash.plist"), filepath.Join(launchd.where.Dir, "com.example.plist")} {
		if err := os.WriteFile(file, []byte("not a plist"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	delete(fake.loaded, unread.Label)

	got, err := launchd.Installed(t.Context())

	slices.SortFunc(got, func(a, b ng.InstalledLaunchAgent) int { return strings.Compare(b.Program, a.Program) })
	want := []ng.InstalledLaunchAgent{{Label: agent.Label, Program: agent.Program, Loaded: true}, {Label: unread.Label}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Installed() = %+v, %v, want %+v", got, err, want)
	}
}

func TestFind_WithNoHomeDirectoryIsAnError(t *testing.T) {
	where := ng.LaunchAgentPlace{Dir: "Library/LaunchAgents", Logs: "logs"}

	_, err := New(&commandtest.Runner{}, where).Find(t.Context(), where.For(ng.ReleaseHub, "/ng"))

	if err == nil {
		t.Error("Find() found a LaunchAgent in the folder ng runs in")
	}
}
