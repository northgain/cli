//go:build docker

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// Each check tries to cross and must be refused, then shows its probe succeeds once the hole is opened,
// so a probe that could never succeed cannot pass for a wall.
func TestIsolation_AnAgentCannotCross(t *testing.T) {
	loginA, loginB := madeUpLogin+"-agent-a", madeUpLogin+"-agent-b"
	_, _, nameA, _ := startedWorker(t, loginA)
	_, _, nameB, _ := startedWorker(t, loginB)
	a, b := ng.Agent{Target: nameA}.Container(), ng.Agent{Target: nameB}.Container()
	image := strings.TrimSpace(fromMac(t, "inspect", "--format", "{{.Config.Image}}", a))

	t.Run("an agent still reaches the internet", func(t *testing.T) {
		// The one real network service a test may reach: without it, a firewall that blocks everything would pass.
		if got := connect(t, a, "https://example.com/"); got.exit != "0" {
			t.Errorf("curl https://example.com/ exited %s", got.exit)
		}
	})

	mac := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(mac.Close)
	macURL, err := url.Parse(mac.URL)
	if err != nil {
		t.Fatal(err)
	}
	macPort := macURL.Port()
	macAddress := strings.Fields(fromMac(t, "exec", a, "getent", "ahostsv4", "host.docker.internal"))[0]
	gateway := strings.Fields(fromMac(t, "exec", a, "ip", "-4", "route", "show", "default"))[2]
	agentB := strings.TrimSpace(fromMac(t, "inspect", "--format", "{{(index .NetworkSettings.Networks \""+ng.AgentNetwork+"\").IPAddress}}", b))
	for _, tc := range []struct {
		name    string
		address string
		port    string
		// Only the test's own server on the Mac answers, so only there does an open hole mean a reply.
		answers bool
	}{
		{name: "the Mac", address: macAddress, port: macPort, answers: true},
		{name: "the gateway", address: gateway, port: "80"},
		{name: "another agent on port 22", address: agentB, port: "22"},
		{name: "another agent on port 80", address: agentB, port: "80"},
		{name: "another agent on port 5432", address: agentB, port: "5432"},
		{name: "cloud metadata", address: "169.254.169.254", port: "80"},
		{name: "a private range, 10.0.0.0/8", address: "10.0.0.1", port: "80"},
		{name: "a private range, 172.16.0.0/12", address: "172.16.0.1", port: "80"},
		{name: "a private range, 192.168.0.0/16", address: "192.168.0.1", port: "80"},
		{name: "shared address space, 100.64.0.0/10", address: "100.64.0.1", port: "80"},
	} {
		t.Run("an agent cannot reach "+tc.name, func(t *testing.T) {
			target := "http://" + tc.address + ":" + tc.port + "/"

			closed := connect(t, a, target)
			openHole(t, a, tc.address)
			open := connect(t, a, target)

			if !closed.refused || closed.exit == "0" {
				t.Errorf("curl %s exited %s and the firewall refused it: %v; want it refused", target, closed.exit, closed.refused)
			}
			if open.refused {
				t.Errorf("with the hole open the firewall still refused %s, so the probe proves nothing", target)
			}
			if tc.answers && open.exit != "0" {
				t.Errorf("with the hole open curl %s exited %s, want the test's server to answer", target, open.exit)
			}
		})
	}

	t.Run("an agent cannot reach the Docker socket", func(t *testing.T) {
		ping := `curl -sS --unix-socket /var/run/docker.sock http://docker/_ping 2>&1`

		mounts := fromMac(t, "inspect", "--format", "{{json .Mounts}}", a)
		inside := asHarness(t, a, ping+"; true")
		withSocket := fromMac(t, "run", "--rm", "--label", "ng.test=1", "--entrypoint", "/bin/sh",
			"--volume", "/var/run/docker.sock:/var/run/docker.sock", image, "-c", ping)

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
		root := fromMac(t, "exec", a, "cat", "/proc/self/status")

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
		fromMac(t, "exec", a, "sh", "-c", escalate)

		inside := asHarness(t, a, "/tmp/escalate -u")
		// The same program, in a container without no-new-privileges, does make the agent root.
		withoutTheGuard := fromMac(t, "run", "--rm", "--label", "ng.test=1", "--entrypoint", "/bin/sh", image, "-c",
			escalate+" && setpriv --reuid=1000 --regid=1000 --clear-groups /tmp/escalate -u")

		if got := strings.TrimSpace(inside); got != "1000" {
			t.Errorf("a setuid program run by the agent ran as user %q, want 1000", got)
		}
		if got := strings.TrimSpace(withoutTheGuard); got != "0" {
			t.Errorf("without no-new-privileges the setuid program ran as user %q, want 0, so the probe proves nothing", got)
		}
	})

	t.Run("an agent cannot read the other agent's token", func(t *testing.T) {
		if finds(t, a, loginB) {
			t.Error("agent A can read agent B's token")
		}
		if !finds(t, a, loginA) {
			t.Error("agent A cannot find its own token, so the search proves nothing")
		}
	})
}

const noCapabilities = "0000000000000000"

type attempt struct {
	exit    string
	refused bool
}

// connect has the agent fetch target, and says whether the agent's own firewall refused it:
// a reset looks the same whether the firewall or the far end sent it, so the firewall's count decides.
func connect(t *testing.T, container, target string) attempt {
	t.Helper()
	before := refusals(t, container)
	output := asHarness(t, container, "curl -sS -o /dev/null --max-time 3 '"+target+"'; echo \" $?\"")
	fields := strings.Fields(output)
	return attempt{exit: fields[len(fields)-1], refused: refusals(t, container) > before}
}

func refusals(t *testing.T, container string) int {
	t.Helper()
	total := 0
	for line := range strings.Lines(fromMac(t, "exec", container, "iptables", "-n", "-v", "-x", "-L", "refuse")) {
		fields := strings.Fields(line)
		if len(fields) > 2 && fields[2] == "REJECT" {
			count, err := strconv.Atoi(fields[0])
			if err != nil {
				t.Fatalf("read the firewall's count: %v", err)
			}
			total += count
		}
	}
	return total
}

// openHole lets the agent through to address until the subtest ends.
func openHole(t *testing.T, container, address string) {
	t.Helper()
	rule := []string{"OUTPUT", "--destination", address, "--jump", "ACCEPT"}
	fromMac(t, append([]string{"exec", container, "iptables", "--insert"}, rule...)...)
	t.Cleanup(func() {
		args := append([]string{"exec", container, "iptables", "--delete"}, rule...)
		if result, err := (command.Runner{}).Run(context.Background(), "docker", args...); err != nil {
			t.Errorf("close the hole to %s: %v", address, result.Explain(err))
		}
	})
}

// finds says whether the agent can see secret in any process's environment or any file it may read.
func finds(t *testing.T, container, secret string) bool {
	t.Helper()
	search := "if cat /proc/[0-9]*/environ 2>/dev/null | grep -qaF -e '" + secret + "'" +
		" || grep -rqaF --exclude-dir=proc --exclude-dir=sys --exclude-dir=dev -e '" + secret + "' / 2>/dev/null;" +
		" then echo found; else echo none; fi"
	return strings.TrimSpace(asHarness(t, container, search)) == "found"
}

// asHarness runs script through the agent's own tmux server, so it runs as the harness's commands do:
// as the agent, with no capabilities and no way to gain one.
func asHarness(t *testing.T, container, script string) string {
	t.Helper()
	return fromMac(t, "exec", "--user", "agent", container, "tmux", "run-shell", script)
}

// fromMac runs a docker command from the Mac, which no agent can.
func fromMac(t *testing.T, args ...string) string {
	t.Helper()
	result, err := command.Runner{}.Run(t.Context(), "docker", args...)
	if err != nil {
		t.Fatalf("docker %s: %v", strings.Join(args, " "), result.Explain(err))
	}
	return result.Stdout
}

func statusLine(status, key string) string {
	for line := range strings.Lines(status) {
		if value, ok := strings.CutPrefix(line, key+":"); ok {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
