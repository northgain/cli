//go:build docker

package docker

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
)

const (
	sealed = "ng-boot: the sandbox is sealed"
	noCaps = "0000000000000000"
)

func containerCaps() []string {
	return []string{"NET_ADMIN", "SETUID", "SETGID", "SETPCAP", "KILL"}
}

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

	container := runContainer(t, image, "", command.Options{}, containerCaps()...)

	if code := waitForExit(t, container); code == "0" {
		t.Fatalf("boot exited 0 on Docker's default network")
	}
	if logs := logs(t, container); !strings.Contains(logs, "run it on a network ng creates") {
		t.Errorf("boot did not say to run it on ng's network:\n%s", logs)
	}
}

func TestSandbox_HarnessInTmuxRunsAsAgentWithNoCapabilities(t *testing.T) {
	container := bootedContainer(t)

	docker(t, "exec", "-u", "agent", container, "ng-harness", "sleep", "600")
	pid := strings.TrimSpace(docker(t, "exec", "-u", "agent", container, "tmux", "display-message", "-p", "-t", "agent", "#{pane_pid}"))
	status := docker(t, "exec", container, "cat", "/proc/"+pid+"/status")

	if !strings.Contains(status, "\nUid:\t1000\t1000\t1000\t1000\n") {
		t.Errorf("the harness does not run as agent:\n%s", status)
	}
	for _, set := range []string{"CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"} {
		if !strings.Contains(status, "\n"+set+":\t"+noCaps+"\n") {
			t.Errorf("the harness holds capabilities in %s:\n%s", set, status)
		}
	}
}

func TestSandbox_HarnessGetsTheContainersEnvironment(t *testing.T) {
	image := baseImage(t)
	network := testNetwork(t)
	container := runContainer(t, image, network, command.Options{Env: map[string]string{"NG_TEST_LOGIN": "from-the-mac"}}, containerCaps()...)
	waitForLines(t, container, sealed, 1)

	docker(t, "exec", "-u", "agent", container, "ng-harness", "sleep", "600")
	pid := strings.TrimSpace(docker(t, "exec", "-u", "agent", container, "tmux", "display-message", "-p", "-t", "agent", "#{pane_pid}"))
	environ := docker(t, "exec", "-u", "agent", container, "cat", "/proc/"+pid+"/environ")

	if !strings.Contains(environ, "\x00NG_TEST_LOGIN=from-the-mac\x00") {
		t.Errorf("the harness's environment does not hold NG_TEST_LOGIN: %q", environ)
	}
}

func TestSandbox_FirewallBlocksTheMacAndMetadataAndAllowsTheInternet(t *testing.T) {
	container := bootedContainer(t)
	curl := func(url string) error {
		_, err := command.Runner{}.Run(t.Context(), "docker", "exec", "-u", "agent", container, "curl", "-sS", "-o", "/dev/null", "--max-time", "10", url)
		return err //nolint:wrapcheck // the test says which address it tried
	}

	for _, blocked := range []string{"http://host.docker.internal/", "http://169.254.169.254/", "http://192.168.0.1/"} {
		// curl's 7 is a refused connection; any other failure is a broken container, not the firewall.
		var exit *command.ExitError
		if err := curl(blocked); !errors.As(err, &exit) || exit.Code != 7 {
			t.Errorf("curl %s = %v, want it refused (exit 7)", blocked, err)
		}
	}
	// The one real network service a test may reach: without it, a firewall that blocks everything would pass.
	if err := curl("https://example.com/"); err != nil {
		t.Errorf("curl https://example.com/: %v", err)
	}
}

func TestSandbox_FirewallAppliedTwiceHasTheSameRules(t *testing.T) {
	container := bootedContainer(t)
	rules := func() string {
		return docker(t, "exec", container, "iptables", "-S") + docker(t, "exec", container, "ip6tables", "-S")
	}
	once := rules()

	docker(t, "exec", container, "/usr/local/lib/ng/firewall")

	if twice := rules(); twice != once {
		t.Errorf("rules changed when applied again:\nonce:\n%s\ntwice:\n%s", once, twice)
	}
}

func TestSandbox_ContainerStopsWhenTheHarnessQuits(t *testing.T) {
	container := bootedContainer(t)

	docker(t, "exec", "-u", "agent", container, "ng-harness", "true")

	if code := waitForExit(t, container); code != "0" {
		t.Errorf("container exited %s, want 0", code)
	}
}

func TestSandbox_StopEndsTheSessionCleanly(t *testing.T) {
	container := bootedContainer(t)
	docker(t, "exec", "-u", "agent", container, "ng-harness", "sleep", "600")

	docker(t, "stop", container)

	if code := waitForExit(t, container); code != "0" {
		t.Errorf("a stopped container exited %s, want 0:\n%s", code, logs(t, container))
	}
}

func TestSandbox_BootsAgainAfterAStop(t *testing.T) {
	container := bootedContainer(t)
	docker(t, "exec", "-u", "agent", container, "ng-harness", "sleep", "600")
	docker(t, "stop", container)

	docker(t, "start", container)

	waitForLines(t, container, sealed, 2)
	docker(t, "exec", "-u", "agent", container, "ng-harness", "sleep", "600")
}

func TestSandbox_BootRunsNothingTheAgentPlanted(t *testing.T) {
	container := bootedContainer(t)
	planted := `mkdir -p ~/.local/bin && for tool in setpriv tmux iptables bash sh; do printf '#!/bin/sh\ntouch /tmp/planted-ran-as-$(id -u)\nexec /usr/bin/'$tool' "$@"\n' > ~/.local/bin/$tool && chmod +x ~/.local/bin/$tool; done && ` +
		`for conf in ~/.tmux.conf ~/.config/tmux/tmux.conf; do mkdir -p "$(dirname $conf)" && echo 'run-shell "touch /tmp/planted-ran-from-config"' > $conf; done`
	docker(t, "exec", "-u", "agent", container, "sh", "-c", planted)
	docker(t, "stop", container)

	docker(t, "start", container)
	waitForLines(t, container, sealed, 2)

	if ran := docker(t, "exec", container, "sh", "-c", "ls /tmp | grep planted-ran || true"); ran != "" {
		t.Errorf("boot ran what the agent planted: %s", ran)
	}
}

func TestSandbox_HarnessRefusesToStartBeforeBoot(t *testing.T) {
	image := baseImage(t)
	name := uniqueName(t)
	docker(t, "run", "--detach", "--name", name, "--label", "ng.test=1", "--init", "--entrypoint", "sleep", image.Tag(), "600")
	t.Cleanup(func() { cleanup(t, "rm", "--force", name) })

	_, err := command.Runner{}.Run(t.Context(), "docker", "exec", "-u", "agent", name, "ng-harness", "sleep", "600")

	if err == nil {
		t.Error("ng-harness started a harness with no sealed sandbox to run in")
	}
}

// baseImage builds ng-base with no harness, which is all the sandbox needs, and reuses it while its files are unchanged.
func baseImage(t *testing.T) BaseImage {
	t.Helper()
	image := NewBaseImage(command.Runner{}, nil)
	exists, err := image.Exists(t.Context())
	if err != nil {
		t.Fatalf("Exists: %v", err)
	}
	if !exists {
		build(t, image)
	}
	return image
}

func testNetwork(t *testing.T) string {
	t.Helper()
	name := uniqueName(t)
	docker(t, "network", "create", "--label", "ng.test=1", name)
	t.Cleanup(func() { cleanup(t, "network", "rm", name) })
	return name
}

// An empty network leaves the container on Docker's default one.
func runContainer(t *testing.T, image BaseImage, network string, opts command.Options, caps ...string) string {
	t.Helper()
	name := uniqueName(t)
	args := []string{
		"run", "--detach", "--name", name, "--label", "ng.test=1", "--init",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		// Docker Desktop names the Mac this way; elsewhere the test does the same.
		"--add-host", "host.docker.internal:host-gateway",
	}
	for _, c := range caps {
		args = append(args, "--cap-add", c)
	}
	if network != "" {
		args = append(args, "--network", network)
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
	container := runContainer(t, baseImage(t), testNetwork(t), command.Options{}, containerCaps()...)
	waitForLines(t, container, sealed, 1)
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

func docker(t *testing.T, args ...string) string {
	t.Helper()
	result, err := command.Runner{}.Run(t.Context(), "docker", args...)
	if err != nil {
		t.Fatalf("docker %s: %v", strings.Join(args, " "), result.Explain(err))
	}
	return result.Stdout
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
func TestBaseImage_RemoveOlderKeepsAnNgBaseInUse(t *testing.T) {
	older := baseImage(t)
	t.Cleanup(func() {
		if err := older.Build(context.Background(), func(string) {}); err != nil {
			t.Errorf("build %s again: %v", older.Tag(), err)
		}
	})
	newer := NewBaseImage(command.Runner{}, []string{"RUN true\n"})
	t.Cleanup(func() { cleanup(t, "image", "rm", "--force", newer.Tag()) })
	name := uniqueName(t)
	docker(t, "create", "--name", name, "--label", "ng.test=1", older.Tag())
	build(t, newer)

	removeOlder(t, newer)
	kept, err := older.Exists(t.Context())
	docker(t, "rm", name)
	removeOlder(t, newer)
	gone, goneErr := older.Exists(t.Context())

	if err != nil || !kept {
		t.Errorf("%s was removed while a container was made from it (%v)", older.Tag(), err)
	}
	if goneErr != nil || gone {
		t.Errorf("%s is still there with no container made from it (%v)", older.Tag(), goneErr)
	}
}

func removeOlder(t *testing.T, image BaseImage) {
	t.Helper()
	if err := image.RemoveOlder(t.Context()); err != nil {
		t.Fatalf("RemoveOlder: %v", err)
	}
}

func build(t *testing.T, image BaseImage) {
	t.Helper()
	var output strings.Builder
	if err := image.Build(t.Context(), func(line string) { output.WriteString(line + "\n") }); err != nil {
		t.Fatalf("Build: %v\n%s", err, output.String())
	}
}
