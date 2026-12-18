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

// bootCaps are the capabilities an agent's container holds for the boot alone.
func bootCaps() []string {
	return []string{"NET_ADMIN", "SETUID", "SETGID", "SETPCAP"}
}

func TestSandbox_BootRefusesWithoutNetAdmin(t *testing.T) {
	image := baseImage(t)
	network := testNetwork(t)

	container := runContainer(t, image, network, "SETUID", "SETGID", "SETPCAP")

	if code := waitForExit(t, container); code == "0" {
		t.Fatalf("boot exited 0 without NET_ADMIN")
	}
	if logs := logs(t, container); !strings.Contains(logs, "needs --cap-add NET_ADMIN") {
		t.Errorf("boot did not say it needs NET_ADMIN:\n%s", logs)
	}
}

func TestSandbox_BootRefusesDockersDefaultNetwork(t *testing.T) {
	image := baseImage(t)

	container := runContainer(t, image, "", bootCaps()...)

	if code := waitForExit(t, container); code == "0" {
		t.Fatalf("boot exited 0 on Docker's default network")
	}
	if logs := logs(t, container); !strings.Contains(logs, "run it on a network ng creates") {
		t.Errorf("boot did not say to run it on ng's network:\n%s", logs)
	}
}

func TestSandbox_HarnessInTmuxRunsAsAgentWithNoCapabilities(t *testing.T) {
	container := bootedContainer(t)

	docker(t, "exec", "-u", "agent", container, "tmux", "new-session", "-d", "-s", "agent", "--", "sleep", "600")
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

func TestSandbox_FirewallBlocksTheMacAndMetadataAndAllowsTheInternet(t *testing.T) {
	container := bootedContainer(t)
	curl := func(url string) error {
		_, err := command.Runner{}.Run(t.Context(), "docker", "exec", "-u", "agent", container, "curl", "-sS", "-o", "/dev/null", "--max-time", "10", url)
		return err //nolint:wrapcheck // the test says which address it tried
	}

	for _, blocked := range []string{"http://host.docker.internal/", "http://169.254.169.254/", "http://192.168.0.1/"} {
		if err := curl(blocked); err == nil {
			t.Errorf("curl %s succeeded", blocked)
		}
	}
	// The one real network service a test may reach: without it, a firewall that blocks everything would pass.
	if err := curl("https://example.com/"); err != nil {
		t.Errorf("curl https://example.com/: %v", err)
	}
}

func TestSandbox_FirewallAppliedTwiceHasTheSameRules(t *testing.T) {
	container := bootedContainer(t)
	once := docker(t, "exec", container, "iptables", "-S", "OUTPUT")

	docker(t, "exec", container, "/usr/local/lib/ng/firewall")

	if twice := docker(t, "exec", container, "iptables", "-S", "OUTPUT"); twice != once {
		t.Errorf("rules changed when applied again:\nonce:\n%s\ntwice:\n%s", once, twice)
	}
}

func TestSandbox_ContainerStopsWhenTheHarnessQuits(t *testing.T) {
	container := bootedContainer(t)

	docker(t, "exec", "-u", "agent", container, "tmux", "new-session", "-d", "-s", "agent", "--", "true")

	if code := waitForExit(t, container); code != "0" {
		t.Errorf("container exited %s, want 0", code)
	}
}

func TestSandbox_BootsAgainAfterAStop(t *testing.T) {
	container := bootedContainer(t)
	docker(t, "exec", "-u", "agent", container, "tmux", "new-session", "-d", "-s", "agent", "--", "sleep", "600")
	docker(t, "stop", container)

	docker(t, "start", container)
	waitForLines(t, container, sealed, 2)

	docker(t, "exec", "-u", "agent", container, "tmux", "new-session", "-d", "-s", "agent", "--", "sleep", "600")
	if _, err := (command.Runner{}).Run(t.Context(), "docker", "exec", "-u", "agent", container, "curl", "-sS", "--max-time", "5", "http://169.254.169.254/"); err == nil {
		t.Error("the firewall does not hold after a second boot")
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
	if exists {
		return image
	}
	var output strings.Builder
	if err := image.Build(t.Context(), func(line string) { output.WriteString(line + "\n") }); err != nil {
		t.Fatalf("Build: %v\n%s", err, output.String())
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

// runContainer starts image as an agent's container is started: every capability dropped and caps added back.
// An empty network leaves it on Docker's default one.
func runContainer(t *testing.T, image BaseImage, network string, caps ...string) string {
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
	docker(t, append(args, image.Tag)...)
	t.Cleanup(func() { cleanup(t, "rm", "--force", name) })
	return name
}

func bootedContainer(t *testing.T) string {
	t.Helper()
	container := runContainer(t, baseImage(t), testNetwork(t), bootCaps()...)
	waitForLines(t, container, sealed, 1)
	return container
}

// waitForLines follows the container's log until it holds line count times, and fails if the container ends first.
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

// logs is all the container wrote, which docker logs splits between its own two streams.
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
	var exit *command.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Errorf("docker %s: %v", strings.Join(args, " "), result.Explain(err))
	}
}

func uniqueName(t *testing.T) string {
	t.Helper()
	return "ng-test-" + strings.ToLower(rand.Text()[:10])
}
