//go:build docker

package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/harness/claudecode"
	"github.com/northgain/cli/internal/ng"
)

// gitDaemonPort is where agent B listens, so an open hole to it has something to answer.
const gitDaemonPort = "9418"

// Each check tries to cross and must be refused, then shows its probe succeeds once the hole is opened,
// so a probe that could never succeed cannot pass for a wall.
func TestIsolation_AnAgentCannotCross(t *testing.T) {
	loginA, loginB := madeUpLogin+"-agent-a", madeUpLogin+"-agent-b"
	_, _, nameA, startA := startedWorker(t, loginA)
	// Both agents reach one hub, so they are on one network, as every agent of an ng is.
	engine, _, nameB, startB := newWorker(t, loginB)
	startB.Hubs = startA.Hubs
	startOn(t, startB, nameB, claudecode.Harness{}.ID())
	waitUntilAnswering(t, engine, startA.Hubs.Hub)
	a, b := ng.Agent{Target: nameA}.Container(), ng.Agent{Target: nameB}.Container()
	image := strings.TrimSpace(commandtest.Docker(t, "inspect", "--format", "{{.Config.Image}}", a))
	macAddress := field(t, commandtest.Docker(t, "exec", a, "getent", "ahostsv4", "host.docker.internal"), 0)
	macPort := macServer(t, macAddress)
	gateway := field(t, commandtest.Docker(t, "exec", a, "ip", "-4", "route", "show", "default"), 2)
	agentB := strings.TrimSpace(commandtest.Docker(t, "inspect", "--format", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", b))
	hub, hubPort, err := net.SplitHostPort(strings.TrimSpace(commandtest.Docker(t, "exec", a, "printenv", ng.HubEnv)))
	if err != nil {
		t.Fatalf("read where agent A's hub is: %v", err)
	}
	// It exports nothing: it is only something on agent B that answers.
	commandtest.Docker(t, "exec", "--detach", "--user", ng.AgentUser, b, "git", "daemon", "--reuseaddr", "--port="+gitDaemonPort, "--base-path=/tmp")
	commandtest.Docker(t, "exec", b, "timeout", "10", "sh", "-c", "until ss -ltn | grep -q :"+gitDaemonPort+"; do sleep 0.1; done")

	t.Run("an agent reaches its hub's port", func(t *testing.T) {
		if got := connect(t, a, hub, hubPort); !got.connected || got.refused {
			t.Errorf("%s:%s: connected %v, refused by the firewall %v; want connected", hub, hubPort, got.connected, got.refused)
		}
	})

	t.Run("an agent still reaches the internet", func(t *testing.T) {
		// The one real network service a test may reach: without it, a firewall that blocks everything would pass.
		if got := asHarness(t, a, "curl -sS -o /dev/null --max-time 10 https://example.com/; echo $?"); strings.TrimSpace(got) != "0" {
			t.Errorf("curl https://example.com/ said %q, want exit 0", got)
		}
	})

	for _, tc := range []struct {
		name    string
		address string
		port    string
		// Only the Mac and agent B have a listener, so only there does an open hole mean a connection.
		answers bool
	}{
		{name: "the Mac", address: macAddress, port: macPort, answers: true},
		{name: "another agent", address: agentB, port: gitDaemonPort, answers: true},
		{name: "the hub's other ports", address: hub, port: "80"},
		{name: "another agent on the hub's port", address: agentB, port: hubPort},
		{name: "the gateway", address: gateway, port: "80"},
		{name: "cloud metadata", address: "169.254.169.254", port: "80"},
		{name: "a private range, 10.0.0.0/8", address: "10.0.0.1", port: "80"},
		{name: "a private range, 172.16.0.0/12", address: "172.16.0.1", port: "80"},
		{name: "a private range, 192.168.0.0/16", address: "192.168.0.1", port: "80"},
		{name: "shared address space, 100.64.0.0/10", address: "100.64.0.1", port: "80"},
	} {
		t.Run("an agent cannot reach "+tc.name, func(t *testing.T) {
			closed := connect(t, a, tc.address, tc.port)
			openHole(t, a, tc.address)
			open := connect(t, a, tc.address, tc.port)

			if !closed.refused || closed.connected {
				t.Errorf("%s:%s: connected %v, refused by the firewall %v; want refused", tc.address, tc.port, closed.connected, closed.refused)
			}
			if open.refused {
				t.Errorf("with the hole open the firewall still refused %s:%s, so the probe proves nothing", tc.address, tc.port)
			}
			if tc.answers && !open.connected {
				t.Errorf("with the hole open %s:%s did not connect, so the probe proves nothing", tc.address, tc.port)
			}
		})
	}

	t.Run("an agent cannot reach the Docker socket", func(t *testing.T) {
		ping := `curl -sS --unix-socket /var/run/docker.sock http://docker/_ping 2>&1`

		mounts := commandtest.Docker(t, "inspect", "--format", "{{json .Mounts}}", a)
		inside := asHarness(t, a, ping+"; true")
		withSocket := throwaway(t, image, ping, "--volume", "/var/run/docker.sock:/var/run/docker.sock")

		if strings.Contains(mounts, "docker.sock") {
			t.Errorf("the agent's container mounts the Docker socket: %s", mounts)
		}
		if strings.Contains(inside, "OK") {
			t.Errorf("the agent pinged Docker through its socket: %s", inside)
		}
		if strings.TrimSpace(withSocket) != "OK" {
			t.Errorf("a container with the socket mounted could not ping Docker (%q), so the probe proves nothing", withSocket)
		}
	})

	t.Run("an agent's harness holds no capabilities after boot", func(t *testing.T) {
		harness := asHarness(t, a, `cat /proc/$(tmux display-message -p -t agent '#{pane_pid}')/status`)
		root := commandtest.Docker(t, "exec", a, "cat", "/proc/self/status")

		if want := "1000\t1000\t1000\t1000"; statusLine(harness, "Uid") != want {
			t.Errorf("the harness runs as %q, want the agent, %q", statusLine(harness, "Uid"), want)
		}
		for _, set := range []string{"CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"} {
			if got := statusLine(harness, set); got != noCapabilities {
				t.Errorf("the harness holds capabilities in %s: %s", set, got)
			}
		}
		if got := statusLine(harness, "NoNewPrivs"); got != "1" {
			t.Errorf("the harness's NoNewPrivs is %q, want 1", got)
		}
		if got := statusLine(root, "CapEff"); got == noCapabilities || got == "" {
			t.Errorf("root in the container shows CapEff %q, so reading the harness's capabilities proves nothing", got)
		}
	})

	t.Run("an agent cannot gain a capability through a setuid program", func(t *testing.T) {
		escalate := "cp /usr/bin/id /tmp/escalate && chmod 4755 /tmp/escalate"
		commandtest.Docker(t, "exec", a, "sh", "-c", escalate)

		inside := asHarness(t, a, "/tmp/escalate -u")
		// The same program, in a container without no-new-privileges, does make the agent root.
		unguarded := throwaway(t, image, escalate+" && setpriv --reuid=1000 --regid=1000 --clear-groups /tmp/escalate -u")

		if got := strings.TrimSpace(inside); got != "1000" {
			t.Errorf("a setuid program run by the agent ran as user %q, want 1000", got)
		}
		if got := strings.TrimSpace(unguarded); got != "0" {
			t.Errorf("without no-new-privileges the setuid program ran as user %q, want 0, so the probe proves nothing", got)
		}
	})

	t.Run("an agent cannot read the other agent's token", func(t *testing.T) {
		marker := madeUpLogin + "-in-a-file"
		asHarness(t, a, "echo '"+marker+"' > ~/marker")

		if finds(t, a, loginB) {
			t.Error("agent A can read agent B's token")
		}
		if !finds(t, a, loginA) {
			t.Error("agent A cannot find its own token in its environment, so the search proves nothing")
		}
		if !finds(t, a, marker) {
			t.Error("agent A cannot find a file it wrote, so the search proves nothing")
		}
	})
}

const noCapabilities = "0000000000000000"

// macServer listens where an agent's host.docker.internal leads, and returns its port.
// Docker Desktop leads there to the Mac's loopback, and Linux Docker to the host's own bridge address.
func macServer(t *testing.T, macAddress string) string {
	t.Helper()
	address := macAddress
	if runtime.GOOS == "darwin" {
		address = "127.0.0.1"
	}
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", net.JoinHostPort(address, "0"))
	if err != nil {
		t.Fatalf("listen where host.docker.internal leads: %v", err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

type attempt struct {
	connected bool
	refused   bool
}

// A reset looks the same whether the firewall or the far end sent it, so the firewall's count for the address decides.
func connect(t *testing.T, container, address, port string) attempt {
	t.Helper()
	before := refusals(t, container, address)
	output := asHarness(t, container, "timeout 3 bash -c ': </dev/tcp/"+address+"/"+port+"' 2>/dev/null; echo $?")
	return attempt{connected: strings.TrimSpace(output) == "0", refused: refusals(t, container, address) > before}
}

// refusals counts the packets the firewall refused that were bound for address.
func refusals(t *testing.T, container, address string) int {
	t.Helper()
	destination, err := netip.ParseAddr(address)
	if err != nil {
		t.Fatalf("parse %q: %v", address, err)
	}
	total := 0
	for line := range strings.Lines(commandtest.Docker(t, "exec", container, "iptables", "-n", "-v", "-x", "-L", "OUTPUT")) {
		fields := strings.Fields(line)
		if len(fields) < 9 || fields[2] != "refuse" || !covers(fields[8], destination) {
			continue
		}
		count, err := strconv.Atoi(fields[0])
		if err != nil {
			t.Fatalf("read the firewall's count in %q: %v", line, err)
		}
		total += count
	}
	return total
}

// openHole lasts until the subtest ends.
func openHole(t *testing.T, container, address string) {
	t.Helper()
	rule := []string{"OUTPUT", "--destination", address, "--jump", "ACCEPT"}
	commandtest.Docker(t, append([]string{"exec", container, "iptables", "--insert"}, rule...)...)
	t.Cleanup(func() {
		// The test's context is done before its cleanups run.
		args := append([]string{"exec", container, "iptables", "--delete"}, rule...)
		if result, err := (command.Runner{}).Run(context.Background(), "docker", args...); err != nil {
			t.Errorf("close the hole to %s: %v", address, result.Explain(err))
		}
	})
}

// finds looks in every process's environment and every file the agent may read.
// A search that runs out of time fails the test, because a search that never finished has not shown the token is absent.
func finds(t *testing.T, container, secret string) bool {
	t.Helper()
	search := "cat /proc/[0-9]*/environ 2>/dev/null | grep -qaF -e '" + secret + "' && echo 0 && exit;" +
		" timeout 60 grep -rqaF --exclude-dir=proc --exclude-dir=sys --exclude-dir=dev -e '" + secret + "' / 2>/dev/null; echo $?"
	// grep says 2 when some file was unreadable, which the agent's search always meets; only 124 means it was cut short.
	switch code := strings.TrimSpace(asHarness(t, container, search)); code {
	case "0":
		return true
	case "124":
		t.Fatal("the search for a token ran out of time")
	}
	return false
}

// asHarness runs script through the agent's own tmux server, so it runs as the harness's commands do:
// as the agent, with no capabilities and no way to gain one.
func asHarness(t *testing.T, container, script string) string {
	t.Helper()
	return commandtest.Docker(t, "exec", "--user", ng.AgentUser, container, "tmux", "run-shell", script)
}

// throwaway runs script in a container of image with none of an agent's guards, to show what a probe sees without them.
func throwaway(t *testing.T, image, script string, flags ...string) string {
	t.Helper()
	args := append([]string{"run", "--rm", "--label", "ng.test=1", "--entrypoint", "/bin/sh"}, flags...)
	return commandtest.Docker(t, append(args, image, "-c", script)...)
}

func field(t *testing.T, output string, i int) string {
	t.Helper()
	fields := strings.Fields(output)
	if len(fields) <= i {
		t.Fatalf("no field %d in %q", i, output)
	}
	return fields[i]
}

func statusLine(status, key string) string {
	for line := range strings.Lines(status) {
		if value, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// covers says whether iptables' destination column, a network or one address, holds address.
func covers(column string, address netip.Addr) bool {
	if prefix, err := netip.ParsePrefix(column); err == nil {
		return prefix.Contains(address)
	}
	one, err := netip.ParseAddr(column)
	return err == nil && one == address
}
