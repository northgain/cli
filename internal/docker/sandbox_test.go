//go:build docker

package docker

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestSandbox_BootRefusesWithoutNetAdmin(t *testing.T) {
	image := baseImage(t)
	network := testNetwork(t)

	container := runContainer(t, image, network, command.Options{}, "SETUID", "SETGID", "SETPCAP")

	if code := waitForExit(t, container); code == "0" {
		t.Fatalf("boot exited 0 without NET_ADMIN")
	}
	if logs := logs(t, container); !strings.Contains(logs, "needs --cap-add NET_ADMIN") {
		t.Errorf("boot did not say it needs NET_ADMIN:\n%s", logs)
	}
}

func TestSandbox_BootRefusesDockersDefaultNetwork(t *testing.T) {
	image := baseImage(t)

	container := runContainer(t, image, "", command.Options{}, containerCapabilities()...)

	if code := waitForExit(t, container); code == "0" {
		t.Fatalf("boot exited 0 on Docker's default network")
	}
	if logs := logs(t, container); !strings.Contains(logs, "run it on a network ng creates") {
		t.Errorf("boot did not say to run it on ng's network:\n%s", logs)
	}
}

func TestSandbox_HarnessGetsTheContainersEnvironment(t *testing.T) {
	image := baseImage(t)
	network := testNetwork(t)
	container := runContainer(t, image, network, command.Options{Env: map[string]string{"NG_TEST_LOGIN": "from-the-mac"}}, containerCapabilities()...)
	waitForLines(t, container, sealedLine, 1)

	commandtest.Docker(t, asAgent(container, "ng-harness", "sleep", "600")...)
	pid := strings.TrimSpace(commandtest.Docker(t, asAgent(container, "tmux", "display-message", "-p", "-t", harnessPane, "#{pane_pid}")...))
	environ := commandtest.Docker(t, asAgent(container, "cat", "/proc/"+pid+"/environ")...)

	if !strings.Contains(environ, "\x00NG_TEST_LOGIN=from-the-mac\x00") {
		t.Errorf("the harness's environment does not hold NG_TEST_LOGIN: %q", environ)
	}
}

func TestSandbox_FirewallAppliedTwiceHasTheSameRules(t *testing.T) {
	container := bootedContainer(t)
	rules := func() string {
		return commandtest.Docker(t, "exec", container, "iptables", "-S") + commandtest.Docker(t, "exec", container, "ip6tables", "-S")
	}
	once := rules()

	commandtest.Docker(t, "exec", container, "/usr/local/lib/ng/firewall")

	if twice := rules(); twice != once {
		t.Errorf("rules changed when applied again:\nonce:\n%s\ntwice:\n%s", once, twice)
	}
}

func TestSandbox_ContainerStopsWhenTheHarnessQuits(t *testing.T) {
	container := bootedContainer(t)

	commandtest.Docker(t, asAgent(container, "ng-harness", "true")...)

	if code := waitForExit(t, container); code != "0" {
		t.Errorf("container exited %s, want 0", code)
	}
}

func TestSandbox_SavesWhatTheHarnessSignals(t *testing.T) {
	container := bootedContainer(t)
	// It signals only once its question is answered, as a harness does, and then stays.
	script := `stty raw -echo; printf '\033]7501;?\033\\'; [ "$(head -c 10 | tr -d '\033')" = ']7501;?\' ] && printf '\033]7501;state=blocked:msg=VGVhPw==\007'; exec sleep 600`
	commandtest.Docker(t, asAgent(container, "ng-harness", "bash", "-c", script)...)

	want := ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea?"}
	waitForActivity(t, container, want)
	commandtest.Docker(t, "stop", container)
	commandtest.Docker(t, "start", container)
	waitForLines(t, container, sealedLine, 2)

	// The question went with the harness that asked it, before another one runs.
	if got, err := New(command.Runner{}).Activity(t.Context(), container); err != nil || got != (ng.Activity{}) {
		t.Errorf("after a restart the agent's activity is %+v, %v, want none", got, err)
	}
}

func TestSandbox_HarnessSeesTheWindowsSizeAndItsChanges(t *testing.T) {
	container := bootedContainer(t)
	commandtest.Docker(t, asAgent(container, "ng-harness", "bash", "-c", `trap 'stty size > /tmp/size' WINCH; stty size > /tmp/size; while :; do sleep 0.1; done`)...)
	sized := func(want string) {
		t.Helper()
		commandtest.Docker(t, asAgent(container, "timeout", "10", "sh", "-c", `until [ "$(cat /tmp/size)" = "`+want+`" ]; do sleep 0.1; done`)...)
	}

	sized("24 80")
	commandtest.Docker(t, asAgent(container, tmuxPath, "resize-window", "-t", harnessPane, "-x", "101", "-y", "37")...)

	sized("37 101")
}

func TestSandbox_ContainerStopsWhenAQuitHarnessLeftAProcessOnItsTerminal(t *testing.T) {
	container := bootedContainer(t)

	commandtest.Docker(t, asAgent(container, "ng-harness", "bash", "-c", "trap '' HUP; sleep 600 & exit")...)

	if code := waitForExit(t, container); code != "0" {
		t.Errorf("container exited %s, want 0", code)
	}
}

func TestSandbox_AgentCannotKeepItsContainerFromStartingAgain(t *testing.T) {
	container := bootedContainer(t)
	commandtest.Docker(t, asAgent(container, "mkfifo", ng.ActivityFile)...)

	commandtest.Docker(t, "stop", container)
	commandtest.Docker(t, "start", container)

	waitForLines(t, container, sealedLine, 2)
}

func TestSandbox_WatchingTellsOfEachChange(t *testing.T) {
	container := bootedContainer(t)
	tests := []struct {
		name   string
		watch  func(context.Context, func()) error
		change func()
	}{
		{
			name: "an agent's status, from before it has one",
			watch: func(ctx context.Context, changed func()) error {
				return New(command.Runner{}).WatchActivity(ctx, container, changed)
			},
			change: func() { replaceActivity(t, container) },
		},
		{
			name:   "a container",
			watch:  New(command.Runner{}).WatchAgents,
			change: func() { commandtest.Docker(t, "container", "pause", container) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			told := make(chan struct{}, 1000)
			ended := make(chan error, 1)
			go func() { ended <- tt.watch(ctx, func() { told <- struct{}{} }) }()
			// It tells once by itself: of the file it opens, or of the container's own start.
			waitUntilQuiet(t, told, ended)

			tt.change()

			select {
			case <-told:
			case err := <-ended:
				t.Fatalf("the watch ended with %v, want it to tell of the change", err)
			}
			cancel()
			if err := <-ended; !errors.Is(err, context.Canceled) {
				t.Errorf("the watch ended with %v, want context.Canceled", err)
			}
		})
	}
}

func TestSandbox_EachStatusIsToldOfWithinASecond(t *testing.T) {
	container := bootedContainer(t)
	// Before the watch, which tells of a file it finds in another way than of one made later.
	replaceActivity(t, container)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	told := make(chan struct{}, 1000)
	ended := make(chan error, 1)
	go func() {
		ended <- New(command.Runner{}).WatchActivity(ctx, container, func() { told <- struct{}{} })
	}()
	waitUntilQuiet(t, told, ended)

	// Several, since the first ones come while tail still looks often.
	for i := range 6 {
		replaceActivity(t, container)
		select {
		case <-told:
		case err := <-ended:
			t.Fatalf("the watch ended with %v, want it to tell of the change", err)
		case <-time.After(time.Second):
			t.Fatalf("change %d is not told of within a second", i+1)
		}
	}
}

func TestSandbox_WatchingNeverReadsWhatTheAgentWrote(t *testing.T) {
	container := bootedContainer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	told := make(chan struct{}, 100000)
	ended := make(chan error, 1)
	go func() {
		ended <- New(command.Runner{}).WatchActivity(ctx, container, func() { told <- struct{}{} })
	}()
	waitUntilQuiet(t, told, ended)

	commandtest.Docker(t, asAgent(container, "sh", "-c", `yes | head -n 50000 >"$1.new" && mv "$1.new" "$1"`, "sh", ng.ActivityFile)...)
	// The file's own lines would come right behind the notice of it.
	time.AfterFunc(2*time.Second, cancel)
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("the watch ended with %v, want context.Canceled", err)
	}

	if lines := len(told); lines == 0 || lines > 5 {
		t.Errorf("told %d times of one file of 50000 lines, want a few", lines)
	}
}

func replaceActivity(t *testing.T, container string) {
	t.Helper()
	commandtest.Docker(t, asAgent(container, "sh", "-c", `echo new >"$1.new" && mv "$1.new" "$1"`, "sh", ng.ActivityFile)...)
}

func waitUntilQuiet(t *testing.T, told <-chan struct{}, ended <-chan error) {
	t.Helper()
	quiet := time.NewTimer(20 * time.Second)
	defer quiet.Stop()
	for first := true; ; first = false {
		select {
		case <-told:
			quiet.Reset(500 * time.Millisecond)
		case err := <-ended:
			t.Fatalf("the watch ended with %v before it told of anything", err)
		case <-quiet.C:
			if first {
				t.Fatal("the watch told of nothing")
			}
			return
		}
	}
}

func waitForActivity(t *testing.T, container string, want ng.Activity) {
	t.Helper()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	late := time.After(10 * time.Second)
	for {
		got, err := New(command.Runner{}).Activity(t.Context(), container)
		if err != nil {
			t.Fatalf("Activity: %v", err)
		}
		if got == want {
			return
		}
		select {
		case <-poll.C:
		case <-late:
			t.Fatalf("the agent's activity is %+v, want %+v", got, want)
		}
	}
}

func TestSandbox_StopEndsTheSessionCleanly(t *testing.T) {
	container := bootedContainer(t)
	commandtest.Docker(t, asAgent(container, "ng-harness", "sleep", "600")...)

	commandtest.Docker(t, "stop", container)

	if code := waitForExit(t, container); code != "0" {
		t.Errorf("a stopped container exited %s, want 0:\n%s", code, logs(t, container))
	}
}

func TestSandbox_BootsAgainAfterAStop(t *testing.T) {
	container := bootedContainer(t)
	commandtest.Docker(t, asAgent(container, "ng-harness", "sleep", "600")...)
	commandtest.Docker(t, "stop", container)

	commandtest.Docker(t, "start", container)

	waitForLines(t, container, sealedLine, 2)
	commandtest.Docker(t, asAgent(container, "ng-harness", "sleep", "600")...)
}

func TestSandbox_BootRunsNothingTheAgentPlanted(t *testing.T) {
	container := bootedContainer(t)
	planted := `mkdir -p ~/.local/bin && for tool in setpriv tmux iptables bash sh; do printf '#!/bin/sh\ntouch /tmp/planted-ran-as-$(id -u)\nexec /usr/bin/'$tool' "$@"\n' > ~/.local/bin/$tool && chmod +x ~/.local/bin/$tool; done && ` +
		`for conf in ~/.tmux.conf ~/.config/tmux/tmux.conf; do mkdir -p "$(dirname $conf)" && echo 'run-shell "touch /tmp/planted-ran-from-config"' > $conf; done`
	commandtest.Docker(t, asAgent(container, "sh", "-c", planted)...)
	commandtest.Docker(t, "stop", container)

	commandtest.Docker(t, "start", container)
	waitForLines(t, container, sealedLine, 2)

	if ran := commandtest.Docker(t, "exec", container, "sh", "-c", "ls /tmp | grep planted-ran || true"); ran != "" {
		t.Errorf("boot ran what the agent planted: %s", ran)
	}
}

func TestSandbox_HarnessRefusesToStartBeforeBoot(t *testing.T) {
	image := baseImage(t)
	name := uniqueName(t)
	commandtest.Docker(t, "run", "--detach", "--name", name, "--label", "ng.test=1", "--init", "--entrypoint", "sleep", image.Tag(), "600")
	t.Cleanup(func() { cleanup(t, "rm", "--force", name) })

	_, err := command.Runner{}.Run(t.Context(), "docker", asAgent(name, "ng-harness", "sleep", "600")...)

	if err == nil {
		t.Error("ng-harness started a harness with no sealedLine sandbox to run in")
	}
}

// testBaseRepository names the test's ng-base, so a real ng start in another package, which removes older ng-base images, leaves it alone.
const testBaseRepository = "ng-test-base"

// baseImage builds ng-base with no harness, which is all the sandbox needs, and reuses it while its files are unchanged.
func baseImage(t *testing.T) ng.Image {
	t.Helper()
	image := testBase(nil)
	exists, err := New(command.Runner{}).ImageExists(t.Context(), image)
	if err != nil {
		t.Fatalf("ImageExists: %v", err)
	}
	if !exists {
		build(t, image)
	}
	return image
}

// testNetwork is laid out as a hub's, so a container on it boots with the hub's address in NG_HUB, as an agent does.
func testNetwork(t *testing.T) string {
	t.Helper()
	name := uniqueName(t)
	if err := New(command.Runner{}).CreateHubNetwork(t.Context(), ng.Hub{Container: name, Network: name}); err != nil {
		t.Fatalf("CreateHubNetwork: %v", err)
	}
	t.Cleanup(func() { cleanup(t, "network", "rm", name) })
	return name
}

// An empty network leaves the container on Docker's default one.
func runContainer(t *testing.T, image ng.Image, network string, opts command.Options, caps ...string) string {
	t.Helper()
	return runContainerWith(t, image, network, opts, nil, caps...)
}

// runContainerWith is runContainer with more flags for docker run, such as a mount.
func runContainerWith(t *testing.T, image ng.Image, network string, opts command.Options, flags []string, caps ...string) string {
	t.Helper()
	name := uniqueName(t)
	args := []string{
		"run", "--detach", "--name", name, "--label", "ng.test=1", "--init",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		// Docker Desktop names the Mac this way; elsewhere the test does the same.
		"--add-host", "host.docker.internal:host-gateway",
	}
	args = append(args, flags...)
	for _, c := range caps {
		args = append(args, "--cap-add", c)
	}
	if network != "" {
		laid, err := New(command.Runner{}).layOut(t.Context(), network)
		if err != nil {
			t.Fatalf("lay out %s: %v", network, err)
		}
		args = append(args, "--network", network, "--env", ng.HubEnv+"="+laid.Hub.String())
	}
	// Each variable reaches the container by name, as an agent's login does.
	for name := range opts.Env {
		args = append(args, "--env", name)
	}
	args = append(args, image.Tag())
	if result, err := (command.Runner{}).RunWithOptions(t.Context(), opts, "docker", args...); err != nil {
		t.Fatalf("docker run: %v", result.Explain(err))
	}
	t.Cleanup(func() { cleanup(t, "rm", "--force", name) })
	return name
}

func bootedContainer(t *testing.T) string {
	t.Helper()
	container := runContainer(t, baseImage(t), testNetwork(t), command.Options{}, containerCapabilities()...)
	waitForLines(t, container, sealedLine, 1)
	return container
}

func waitForLines(t *testing.T, container, line string, count int) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	seen := 0
	var output strings.Builder
	opts := command.Options{Output: func(got command.Line) {
		output.WriteString(got.Text + "\n")
		if got.Text == line {
			if seen++; seen == count {
				stop()
			}
		}
	}}
	_, err := command.Runner{}.RunWithOptions(ctx, opts, "docker", "logs", "--follow", container)
	if seen < count {
		t.Fatalf("container never logged %q %d times (%v):\n%s", line, count, err, output.String())
	}
}

func waitForExit(t *testing.T, container string) string {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	result, err := command.Runner{}.Run(ctx, "docker", "wait", container)
	if err != nil {
		t.Fatalf("docker wait %s: %v", container, result.Explain(err))
	}
	return strings.TrimSpace(result.Stdout)
}

// docker logs splits what the container wrote between its own two streams.
func logs(t *testing.T, container string) string {
	t.Helper()
	result, err := command.Runner{}.Run(t.Context(), "docker", "logs", container)
	if err != nil {
		t.Fatalf("docker logs %s: %v", container, result.Explain(err))
	}
	return result.Stdout + result.Stderr
}

// cleanup runs after the test's context is done, so it has its own.
func cleanup(t *testing.T, args ...string) {
	t.Helper()
	result, err := command.Runner{}.Run(context.Background(), "docker", args...)
	if err != nil {
		t.Errorf("docker %s: %v", strings.Join(args, " "), result.Explain(err))
	}
}

func uniqueName(t *testing.T) string {
	t.Helper()
	return "ng-test-" + strings.ToLower(rand.Text()[:10])
}

// Docker's ancestor and reference filters are what keep an image in use; only a real Docker shows they do.
// The older ng-base is the one the other tests share, so it is built again at the end.
func TestCLI_RemoveOlderImagesKeepsAnImageInUse(t *testing.T) {
	older := baseImage(t)
	t.Cleanup(func() {
		if err := New(command.Runner{}).BuildImage(context.Background(), older, func(string) {}); err != nil {
			t.Errorf("build %s again: %v", older.Tag(), err)
		}
	})
	newer := testBase([]string{"RUN true\n"})
	t.Cleanup(func() { cleanup(t, "image", "rm", "--force", newer.Tag()) })
	name := uniqueName(t)
	commandtest.Docker(t, "create", "--name", name, "--label", "ng.test=1", older.Tag())
	build(t, newer)

	removeOlder(t, newer)
	kept, err := New(command.Runner{}).ImageExists(t.Context(), older)
	commandtest.Docker(t, "rm", name)
	removeOlder(t, newer)
	gone, goneErr := New(command.Runner{}).ImageExists(t.Context(), older)

	if err != nil || !kept {
		t.Errorf("%s was removed while a container was made from it (%v)", older.Tag(), err)
	}
	if goneErr != nil || gone {
		t.Errorf("%s is still there with no container made from it (%v)", older.Tag(), goneErr)
	}
}

func testBase(installs []string) ng.Image {
	image := BaseImage(installs)
	image.Repository = testBaseRepository
	return image
}

func removeOlder(t *testing.T, image ng.Image) {
	t.Helper()
	if err := New(command.Runner{}).RemoveOlderImages(t.Context(), image); err != nil {
		t.Fatalf("RemoveOlderImages: %v", err)
	}
}

func build(t *testing.T, image ng.Image) {
	t.Helper()
	var output strings.Builder
	if err := New(command.Runner{}).BuildImage(t.Context(), image, func(line string) { output.WriteString(line + "\n") }); err != nil {
		t.Fatalf("BuildImage: %v\n%s", err, output.String())
	}
}

func TestSandbox_TheAgentOwnsADroppedZipAndCanUnzipIt(t *testing.T) {
	container := bootedContainer(t)
	folder := ng.AgentHome + "/drops/20261228-101804.000000000"

	err := New(command.Runner{}).WriteHome(t.Context(), container, folder, []ng.AgentFile{{Path: "drops/20261228-101804.000000000/src.zip", Content: zipOf(t, "notes.txt", "marmalade")}})
	if err != nil {
		t.Fatal(err)
	}

	got := asAgentOutput(t, container, "sh", "-c", "cd "+folder+" && unzip -q src.zip && stat -c %U notes.txt src.zip && cat notes.txt")
	if want := "agent\nagent\nmarmalade"; got != want {
		t.Errorf("the agent saw %q, want %q", got, want)
	}
}

func zipOf(t *testing.T, name, content string) string {
	t.Helper()
	var archive strings.Builder
	w := zip.NewWriter(&archive)
	f, err := w.Create(name)
	if err == nil {
		_, err = f.Write([]byte(content))
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return archive.String()
}
