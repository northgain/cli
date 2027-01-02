package docker

import (
	"archive/tar"
	"errors"
	"io"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestServerArch_IsReadFromDockerVersion(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `{"Client":{"Arch":"arm64"},"Server":{"Version":"29.10.0","Arch":"amd64"}}` + "\n"}, nil)}

	got, err := New(runner).ServerArch(t.Context())

	if err != nil || got != "amd64" {
		t.Errorf("ServerArch() = %q, %v, want the server's amd64", got, err)
	}
	if want := []string{"docker", "version", "--format", "{{json .}}"}; !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
	}
}

func TestServerArch_NoServerIsAnError(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `{"Client":{"Arch":"arm64"},"Server":null}` + "\n"}, nil)}

	if _, err := New(runner).ServerArch(t.Context()); err == nil {
		t.Error("ServerArch() found an architecture with no server")
	}
}

func TestHubNetworkExists_IsAFilteredListMatchedByTheWholeName(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		want   bool
	}{
		{name: "the network is listed", stdout: `{"Name":"ng-hub-network","Driver":"bridge"}` + "\n", want: true},
		{name: "only a network whose name holds it is listed", stdout: `{"Name":"ng-hub-network-probe","Driver":"bridge"}` + "\n"},
		{name: "nothing is listed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.stdout}, nil)}

			got, err := New(runner).HubNetworkExists(t.Context(), testHub())

			if err != nil || got != tt.want {
				t.Errorf("HubNetworkExists() = %t, %v, want %t", got, err, tt.want)
			}
			want := []string{"docker", "network", "ls", "--filter", "name=ng-hub-network", "--filter", "label=ng=1", "--filter", "label=ng.hub=ng-hub", "--format", "{{json .}}"}
			if !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func TestFindAgent(t *testing.T) {
	inspected := func(status string) string {
		return `{"State":{"Status":"` + status + `"},"Config":{"Labels":{"ng":"1","ng.agent":"scratch","ng.kind":"worker"}}}` + "\n"
	}
	tests := []struct {
		name      string
		listed    string
		inspected string
		want      ng.ContainerState
		wantErr   bool
	}{
		{name: "no container is missing", want: ng.ContainerMissing},
		{name: "a running container runs", listed: `{"ID":"c1"}` + "\n", inspected: inspected("running"), want: ng.ContainerRunning},
		{name: "a container that exited is stopped", listed: `{"ID":"c1"}` + "\n", inspected: inspected("exited"), want: ng.ContainerStopped},
		{name: "a container never started is stopped", listed: `{"ID":"c1"}` + "\n", inspected: inspected("created"), want: ng.ContainerStopped},
		{name: "a paused container keeps Docker's word", listed: `{"ID":"c1"}` + "\n", inspected: inspected("paused"), want: ng.ContainerState("paused")},
		{name: "two containers labelled as one agent is an error", listed: `{"ID":"c1"}` + "\n" + `{"ID":"c2"}` + "\n", inspected: inspected("running") + inspected("exited"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
				args := call.Args
				if args[1] == "inspect" {
					return command.Result{Stdout: tt.inspected}, nil
				}
				return command.Result{Stdout: tt.listed}, nil
			}}

			got, err := New(runner).FindAgent(t.Context(), "scratch")

			if (err != nil) != tt.wantErr || got.State != tt.want {
				t.Fatalf("FindAgent() = %q, %v, want %q and error %t", got.State, err, tt.want, tt.wantErr)
			}
			want := []string{
				"docker", "container", "ls", "--all", "--filter", "name=^ng-scratch$",
				"--filter", "label=ng=1", "--filter", "label=ng.agent=scratch", "--format", "{{json .}}",
			}
			if !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
			if !tt.wantErr && tt.inspected != "" && got.Labels["ng.kind"] != "worker" {
				t.Errorf("labels = %v, want the container's own", got.Labels)
			}
		})
	}
}

func TestListAgents_DescribesEachLabelledContainer(t *testing.T) {
	runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
		args := call.Args
		if args[1] == "inspect" {
			return command.Result{Stdout: `{"Name":"/ng-scratch","Created":"2026-12-18T09:00:00.123456789Z","State":{"Status":"exited","ExitCode":1},"Config":{"Labels":{"ng":"1","ng.agent":"scratch"}}}` + "\n" +
				`{"Name":"/ng-notes","State":{"Status":"running","ExitCode":0},"Config":{"Labels":{"ng":"1"}}}` + "\n"}, nil
		}
		return command.Result{Stdout: `{"ID":"c1"}` + "\n" + `{"ID":"c2"}` + "\n"}, nil
	}}

	got, err := New(runner).ListAgents(t.Context())

	if err != nil {
		t.Fatalf("ListAgents: %v", err)
	}
	want := []ng.AgentContainer{
		{
			Name: "ng-scratch", Labels: map[string]string{"ng": "1", "ng.agent": "scratch"}, State: ng.ContainerStopped, ExitCode: 1,
			Created: time.Date(2026, 12, 18, 9, 0, 0, 123456789, time.UTC),
		},
		{Name: "ng-notes", Labels: map[string]string{"ng": "1"}, State: ng.ContainerRunning},
	}
	if !slices.EqualFunc(got, want, func(a, b ng.AgentContainer) bool {
		return a.Name == b.Name && a.State == b.State && a.ExitCode == b.ExitCode && a.Created.Equal(b.Created) && maps.Equal(a.Labels, b.Labels)
	}) {
		t.Errorf("ListAgents() = %+v, want %+v", got, want)
	}
	wantCalls := [][]string{
		{"docker", "container", "ls", "--all", "--filter", "label=ng=1", "--format", "{{json .}}"},
		{"docker", "container", "inspect", "c1", "c2", "--format", "{{json .}}"},
	}
	if !slices.EqualFunc(runner.Commands(), wantCalls, slices.Equal) {
		t.Errorf("ran %q, want %q", runner.Commands(), wantCalls)
	}
}

func TestListAgents_NoContainerInspectsNothing(t *testing.T) {
	runner := &commandtest.Runner{}

	got, err := New(runner).ListAgents(t.Context())

	if err != nil || len(got) != 0 || len(runner.Calls) != 1 {
		t.Errorf("ListAgents() = %v, %v after %q, want nothing after one list", got, err, runner.Commands())
	}
}

func TestListAgents_AContainerRemovedBeforeTheInspectHidesNoOther(t *testing.T) {
	failed := errors.New("exit status 1")
	tests := []struct {
		name      string
		listFails bool
		c2Listed  bool
		want      []string
		wantErr   bool
	}{
		{name: "the removed container is left out", want: []string{"ng-scratch"}},
		{name: "a container still there that cannot be inspected is an error", c2Listed: true, wantErr: true},
		{name: "a list that fails is an error", listFails: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
				args := strings.Join(call.Args, " ")
				switch {
				case tt.listFails:
					return command.Result{Stderr: "Cannot connect to the Docker daemon"}, failed
				case strings.HasPrefix(args, "container ls --all --filter id=c2"):
					if tt.c2Listed {
						return command.Result{Stdout: `{"ID":"c2"}` + "\n"}, nil
					}
					return command.Result{}, nil
				case strings.HasPrefix(args, "container ls"):
					return command.Result{Stdout: `{"ID":"c1"}` + "\n" + `{"ID":"c2"}` + "\n"}, nil
				case strings.HasPrefix(args, "container inspect c1 --format"):
					return command.Result{Stdout: `{"Name":"/ng-scratch","State":{"Status":"running"}}` + "\n"}, nil
				}
				return command.Result{Stderr: "Error: No such container: c2"}, failed
			}}

			got, err := New(runner).ListAgents(t.Context())

			var names []string
			for _, c := range got {
				names = append(names, c.Name)
			}
			if (err != nil) != tt.wantErr || !slices.Equal(names, tt.want) {
				t.Errorf("ListAgents() = %q, %v after %q; want %q, error %t", names, err, runner.Commands(), tt.want, tt.wantErr)
			}
		})
	}
}

func TestCreateContainer_SealsTheSandboxAndPassesLoginsByNameOnly(t *testing.T) {
	runner := &commandtest.Runner{}
	spec := ng.ContainerSpec{
		Agent: ng.Agent{Target: "scratch", Kind: "worker", Harness: "some-harness", Model: "large"}, Image: "ng-base:0123456789abcdef", Memory: "4g", PIDs: 1024,
		Logins:  map[string]ng.Secret{"SOME_LOGIN": ng.NewSecret("tok-s3cret")},
		Network: "ng-hub-network", Hub: netip.MustParseAddrPort("172.18.0.2:7878"), HubToken: ng.NewSecret("hub-s3cret"),
	}
	spec.Agent.Hub, spec.Agent.HubToken = "ng-hub", ng.HashToken(spec.HubToken)

	if err := New(runner).CreateContainer(t.Context(), spec); err != nil {
		t.Fatalf("CreateContainer: %v", err)
	}

	want := []string{
		"docker", "container", "create", "--name", "ng-scratch", "--pull", "never", "--security-opt", "no-new-privileges", "--network", "ng-hub-network",
		"--init", "--cap-drop", "ALL",
		"--cap-add", "NET_ADMIN", "--cap-add", "SETUID", "--cap-add", "SETGID", "--cap-add", "SETPCAP", "--cap-add", "KILL",
		"--memory", "4g", "--pids-limit", "1024",
		"--add-host", "host.docker.internal:host-gateway",
		"--label", "ng=1", "--label", "ng.agent=scratch", "--label", "ng.harness=some-harness", "--label", "ng.hub-token-hash=" + spec.Agent.HubToken.String(),
		"--label", "ng.joins=ng-hub", "--label", "ng.kind=worker", "--label", "ng.main=", "--label", "ng.model=large", "--label", "ng.repo=", "--label", "ng.ticket=",
		"--env", "NG_HUB=172.18.0.2:7878", "--env", "NG_HUB_TOKEN", "--env", "SOME_LOGIN", "ng-base:0123456789abcdef",
	}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q,\nwant %q", runner.Calls[0].Command(), want)
	}
	for _, arg := range runner.Calls[0].Command() {
		if strings.Contains(arg, "s3cret") {
			t.Errorf("an argument holds a login or the hub token: %q", arg)
		}
	}
	if got := runner.Calls[0].Options.Secrets["SOME_LOGIN"]; got == nil || got.Reveal() != "tok-s3cret" {
		t.Errorf("the login reached docker as %v, want it in SOME_LOGIN", got)
	}
	if got := runner.Calls[0].Options.Secrets["NG_HUB_TOKEN"]; got == nil || got.Reveal() != "hub-s3cret" {
		t.Errorf("the hub token reached docker as %v, want it in NG_HUB_TOKEN", got)
	}
}

func TestCreateContainer_AnAgentGetsEachReposMirrorReadOnly(t *testing.T) {
	runner := &commandtest.Runner{}
	agent := ng.Agent{
		Target: "api-42", Kind: "worker", Harness: "some-harness", OnTicket: true,
		Repos: []ng.Repo{
			{URL: "git@github.com:northgain/api.git", Name: "github.com/northgain/api", Site: "https://github.com"},
			{URL: "https://github.com/northgain/web", Name: "github.com/northgain/web", Site: "https://github.com"},
		},
	}
	spec := ng.ContainerSpec{
		Agent: agent, Image: "ng-base:0123456789abcdef", Memory: "4g", PIDs: 1024,
		Logins:     map[string]ng.Secret{"SOME_LOGIN": ng.NewSecret("tok-s3cret")},
		MirrorsDir: "/Users/dev, home/.cache/ng/repos",
		GitToken:   ng.NewSecret("gho_s3cret"),
	}

	if err := New(runner).CreateContainer(t.Context(), spec); err != nil {
		t.Fatalf("CreateContainer: %v", err)
	}

	args := runner.Calls[0].Command()
	want := []string{
		"--env", "SOME_LOGIN",
		"--mount", `type=bind,"source=/Users/dev, home/.cache/ng/repos/github.com/northgain/api.git",target=/mirror,readonly`,
		"--mount", `type=bind,"source=/Users/dev, home/.cache/ng/repos/github.com/northgain/web.git",target=/mirrors/2,readonly`,
		"--env", "GH_TOKEN",
	}
	if !slices.Equal(args[len(args)-len(want)-1:len(args)-1], want) {
		t.Errorf("ran %q,\nwant it to end %q", args, want)
	}
	if got := runner.Calls[0].Options.Secrets[ng.GitTokenEnv]; got == nil || got.Reveal() != "gho_s3cret" {
		t.Errorf("the token reached docker as %v, want it in %s", got, ng.GitTokenEnv)
	}
	if !slices.Contains(args, "ng.repo=git@github.com:northgain/api.git https://github.com/northgain/web") {
		t.Errorf("ran %q, want the repos among the labels", args)
	}
}

func TestCreateContainer_RefusesAMirrorThatIsNoFullPath(t *testing.T) {
	runner := &commandtest.Runner{}
	agent := ng.Agent{Target: "api-42", OnTicket: true, Repos: []ng.Repo{{Name: "github.com/northgain/api"}}}

	err := New(runner).CreateContainer(t.Context(), ng.ContainerSpec{Agent: agent})

	if err == nil || len(runner.Calls) != 0 {
		t.Errorf("CreateContainer() = %v after %d runs, want it refused before docker runs", err, len(runner.Calls))
	}
}

func TestCloneRepo_RunsTheCloneAsTheAgentAndPassesOnItsLines(t *testing.T) {
	runner := &commandtest.Runner{Lines: []string{"ng-clone: fetching"}}
	var lines []string

	clone := ng.Clone{Mirror: "/mirrors/2", Dir: "/home/agent/api-42/api",
		Repo: ng.Repo{URL: "git@github.com:northgain/api.git", Name: "github.com/northgain/api", Site: "https://github.com"}}

	err := New(runner).CloneRepo(t.Context(), "ng-api-42", clone, func(line string) { lines = append(lines, line) })

	want := []string{
		"docker", "container", "exec", "--user", "agent", "ng-api-42",
		"/usr/local/lib/ng/clone", "/mirrors/2", "/home/agent/api-42/api", "https://github.com/northgain/api.git", "https://github.com",
	}
	if err != nil || !slices.Equal(runner.Calls[0].Command(), want) || !slices.Equal(lines, []string{"ng-clone: fetching"}) {
		t.Errorf("CloneRepo() = %v, ran %q passing on %q, want %q passing on its line", err, runner.Calls[0].Command(), lines, want)
	}
}

func TestCloneRepo_SaysWhyTheCloneFailed(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "fatal: could not read Username\n"}, &command.ExitError{Name: "docker", Code: 128})}

	err := New(runner).CloneRepo(t.Context(), "ng-api-42", ng.Clone{}, func(string) {})

	if err == nil || !strings.Contains(err.Error(), "fatal: could not read Username") {
		t.Errorf("CloneRepo() = %v, want git's own words", err)
	}
}

func TestCreateContainer_ToleratesTheContainerMadeFirst(t *testing.T) {
	runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
		args := call.Args
		switch args[1] {
		case "create":
			return command.Result{Stderr: "Conflict.\n"}, &command.ExitError{Name: "docker", Code: 1}
		case "inspect":
			return command.Result{Stdout: `{"State":{"Status":"created"}}` + "\n"}, nil
		}
		return command.Result{Stdout: `{"ID":"c1"}` + "\n"}, nil
	}}

	if err := New(runner).CreateContainer(t.Context(), ng.ContainerSpec{Agent: ng.Agent{Target: "scratch"}}); err != nil {
		t.Errorf("CreateContainer() = %v, want the container made first to do", err)
	}
}

func TestBoot(t *testing.T) {
	tests := []struct {
		name       string
		logged     []string
		wantSealed bool
		wantLast   string
		wantLines  []string
	}{
		{
			name:       "boot that seals the sandbox stops following at once",
			logged:     []string{"ng-boot: applying the firewall", sealedLine, "later"},
			wantSealed: true,
			wantLast:   sealedLine,
			wantLines:  []string{"ng-boot: applying the firewall", sealedLine},
		},
		{
			name:      "a container that stops first gives boot's last line",
			logged:    []string{"ng-boot: it needs --cap-add NET_ADMIN to apply the firewall, refusing to start."},
			wantLast:  "ng-boot: it needs --cap-add NET_ADMIN to apply the firewall, refusing to start.",
			wantLines: []string{"ng-boot: it needs --cap-add NET_ADMIN to apply the firewall, refusing to start."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Lines: tt.logged, Reply: func(call commandtest.Call) (command.Result, error) {
				args := call.Args
				if args[1] == "inspect" {
					return command.Result{Stdout: `{"State":{"Status":"running","StartedAt":"2026-12-18T10:00:00.123456789Z"}}` + "\n"}, nil
				}
				return command.Result{}, nil
			}}
			var lines []string

			sealed, last, err := New(runner).Boot(t.Context(), "ng-scratch", func(line string) { lines = append(lines, line) })

			if err != nil || sealed != tt.wantSealed || last != tt.wantLast {
				t.Errorf("Boot() = %t, %q, %v, want %t, %q", sealed, last, err, tt.wantSealed, tt.wantLast)
			}
			if !slices.Equal(lines, tt.wantLines) {
				t.Errorf("output = %q, want %q", lines, tt.wantLines)
			}
			want := []string{"docker", "container", "logs", "--follow", "--since", "2026-12-18T10:00:00.123456789Z", "ng-scratch"}
			if !slices.Equal(runner.Calls[2].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[2].Command(), want)
			}
		})
	}
}

func TestStopContainer_ToleratesOneAlreadyStoppedOrGone(t *testing.T) {
	tests := []struct {
		name    string
		running string
		wantErr bool
	}{
		{name: "it no longer runs"},
		{name: "it still runs", running: `{"Names":"ng-scratch"}` + "\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
				args := call.Args
				if args[1] == "stop" {
					return command.Result{Stderr: "Error response from daemon\n"}, &command.ExitError{Name: "docker", Code: 1}
				}
				return command.Result{Stdout: tt.running}, nil
			}}

			err := New(runner).StopContainer(t.Context(), "ng-scratch")

			if (err != nil) != tt.wantErr {
				t.Errorf("StopContainer() = %v, want error %t", err, tt.wantErr)
			}
			if want := []string{"docker", "container", "stop", "ng-scratch"}; !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
			if slices.Contains(runner.Calls[1].Command(), "--all") {
				t.Errorf("looked with %q, want only running containers", runner.Calls[1].Command())
			}
		})
	}
}

func TestRemoveContainer_ToleratesOneAlreadyGone(t *testing.T) {
	tests := []struct {
		name    string
		listed  string
		wantErr bool
	}{
		{name: "it is already gone"},
		{name: "it is there and could not be removed", listed: `{"Names":"ng-scratch"}` + "\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
				args := call.Args
				if args[1] == "rm" {
					return command.Result{Stderr: "Error response from daemon\n"}, &command.ExitError{Name: "docker", Code: 1}
				}
				return command.Result{Stdout: tt.listed}, nil
			}}

			err := New(runner).RemoveContainer(t.Context(), "ng-scratch")

			if (err != nil) != tt.wantErr {
				t.Errorf("RemoveContainer() = %v, want error %t", err, tt.wantErr)
			}
			if want := []string{"docker", "container", "rm", "--force", "ng-scratch"}; !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func TestWriteHome_SendsTheFilesAndTheirFoldersOwnedByTheAgent(t *testing.T) {
	runner := &commandtest.Runner{}
	files := []ng.AgentFile{
		{Path: ".harness/settings.json", Content: "{}\n"},
		{Path: ".harness/prompt.md", Content: "Work.\n"},
		{Path: ".harness.json", Content: "{}\n"},
	}

	if err := New(runner).WriteHome(t.Context(), "ng-scratch", "/home/agent/scratch", files); err != nil {
		t.Fatalf("WriteHome: %v", err)
	}

	if want := []string{"docker", "container", "cp", "--archive", "-", "ng-scratch:/home/agent"}; !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
	}
	var got []string
	archive := tar.NewReader(strings.NewReader(runner.Calls[0].Options.Input))
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Uid != 1000 || header.Gid != 1000 {
			t.Errorf("%s is owned by %d:%d, want the agent's 1000:1000", header.Name, header.Uid, header.Gid)
		}
		content, _ := io.ReadAll(archive) //nolint:errcheck // a short read shows as the wrong content
		got = append(got, header.Name+"="+string(content))
	}
	want := []string{"scratch/=", ".harness/=", ".harness/settings.json={}\n", ".harness/prompt.md=Work.\n", ".harness.json={}\n"}
	if !slices.Equal(got, want) {
		t.Errorf("archive = %q, want %q", got, want)
	}
}

func TestWriteHome_RefusesAPathOutsideTheHome(t *testing.T) {
	tests := []struct {
		name  string
		dir   string
		files []ng.AgentFile
	}{
		{name: "a file above the home", dir: "/home/agent/scratch", files: []ng.AgentFile{{Path: "../root/.profile"}}},
		{name: "an absolute file", dir: "/home/agent/scratch", files: []ng.AgentFile{{Path: "/etc/passwd"}}},
		{name: "the home itself as the folder", dir: "/home/agent"},
		{name: "a folder outside the home", dir: "/tmp/scratch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{}

			err := New(runner).WriteHome(t.Context(), "ng-scratch", tt.dir, tt.files)

			if err == nil || len(runner.Calls) != 0 {
				t.Errorf("WriteHome() = %v after %d calls, want it refused before docker ran", err, len(runner.Calls))
			}
		})
	}
}

func TestStartHarness_RunsEachWordAsItsOwnArgumentAsTheAgent(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{
			name: "no env",
			want: []string{"docker", "container", "exec", "--user", "agent", "--workdir", "/home/agent/scratch", "ng-scratch", "ng-harness", "harness", "--model", "large"},
		},
		{
			name: "env, set in the harness's own process in the order of its names",
			env:  map[string]string{"ZED": "last", "ALPHA": "two words"},
			want: []string{
				"docker", "container", "exec", "--user", "agent", "--workdir", "/home/agent/scratch", "ng-scratch", "ng-harness",
				"/usr/bin/env", "ALPHA=two words", "ZED=last", "harness", "--model", "large",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{}
			run := ng.HarnessRun{Dir: "/home/agent/scratch", Command: []string{"harness", "--model", "large"}, Env: tt.env}

			err := New(runner).StartHarness(t.Context(), "ng-scratch", run)

			if err != nil || !slices.Equal(runner.Calls[0].Command(), tt.want) {
				t.Errorf("StartHarness() = %v after running %q, want %q", err, runner.Calls[0].Command(), tt.want)
			}
		})
	}
}

func TestHarnessRuns(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		want    bool
		wantErr bool
	}{
		{name: "a session is there", want: true},
		{name: "tmux finds no session", err: &command.ExitError{Name: "docker", Code: 1}},
		{name: "docker could not run it", err: &command.ExitError{Name: "docker", Code: 126}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{}, tt.err)}

			got, err := New(runner).HarnessRuns(t.Context(), "ng-scratch")

			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("HarnessRuns() = %t, %v, want %t and error %t", got, err, tt.want, tt.wantErr)
			}
			want := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch", "/usr/bin/tmux", "has-session", "-t", "=agent"}
			if !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func statusArchive(t *testing.T, files ...tarEntry) string {
	t.Helper()
	archive, err := tarOf(append([]tarEntry{{header: owned(tar.TypeDir, "ng/", 0o1777)}}, files...))
	if err != nil {
		t.Fatal(err)
	}
	return archive
}

func statusEntry(name, content string) tarEntry {
	return tarEntry{header: &tar.Header{Typeflag: tar.TypeReg, Name: "ng/" + name, Mode: 0o644, ModTime: time.Unix(60, 0)}, content: content}
}

func TestAgentStatus(t *testing.T) {
	ready, started, cameUp := statusEntry("status", "ready\n"), statusEntry("ticket-started", ""), statusEntry("came-up", "")
	tests := []struct {
		name  string
		files []tarEntry
		want  ng.AgentStatus
	}{
		{name: "the status the harness wrote", files: []tarEntry{ready}, want: ng.AgentStatus{Harness: "ready", SaidAt: time.Unix(60, 0)}},
		{name: "no status file is no status"},
		{name: "a status the agent filled is read only in part", files: []tarEntry{statusEntry("status", strings.Repeat("x", 200))}, want: ng.AgentStatus{Harness: strings.Repeat("x", 64), SaidAt: time.Unix(60, 0)}},
		{name: "a started ticket is read beside the status", files: []tarEntry{started, ready}, want: ng.AgentStatus{Harness: "ready", SaidAt: time.Unix(60, 0), TicketStarted: true}},
		{name: "a started ticket is read with no status", files: []tarEntry{started}, want: ng.AgentStatus{TicketStarted: true}},
		{name: "a harness that came up before is read with no status", files: []tarEntry{cameUp}, want: ng.AgentStatus{CameUp: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: statusArchive(t, tt.files...)}, nil)}

			got, err := New(runner).AgentStatus(t.Context(), "ng-scratch")

			if err != nil || got != tt.want {
				t.Errorf("AgentStatus() = %+v, %v, want %+v", got, err, tt.want)
			}
			if want := []string{"docker", "container", "cp", "ng-scratch:/var/lib/ng", "-"}; !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func TestAgentStatus_CopiesAgainWhenDockerCutTheCopy(t *testing.T) {
	const folderAndFileHeaders = 2 * 512
	// Docker writes a file's header, then ends the archive when the file was renamed before it opened it.
	cut := statusArchive(t, statusEntry("status.new", "ready\n"))[:folderAndFileHeaders]
	whole := statusArchive(t, statusEntry("status", "ready\n"))
	pastNgsLimit := statusArchive(t, statusEntry("large", strings.Repeat("x", command.MaxCapture)))[:command.MaxCapture]
	const cutError = "read the status of ng-scratch: unexpected EOF"
	tests := []struct {
		name    string
		copies  []string
		want    ng.AgentStatus
		wantErr string
	}{
		{name: "a whole copy after cut ones is read", copies: []string{cut, cut, whole}, want: ng.AgentStatus{Harness: "ready", SaidAt: time.Unix(60, 0)}},
		{name: "copies that are all cut fail", copies: []string{cut, cut, cut}, wantErr: cutError},
		{name: "a copy ng cut at its own limit is not taken again", copies: []string{pastNgsLimit}, wantErr: cutError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var replies []commandtest.Response
			for _, archive := range tt.copies {
				replies = append(replies, commandtest.Response{Result: command.Result{Stdout: archive}})
			}
			runner := &commandtest.Runner{Reply: commandtest.InOrder(replies...)}

			got, err := New(runner).AgentStatus(t.Context(), "ng-scratch")

			var gotErr string
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != tt.wantErr || got != tt.want {
				t.Errorf("AgentStatus() = %+v, %q, want %+v, %q", got, gotErr, tt.want, tt.wantErr)
			}
			if len(runner.Calls) != len(tt.copies) {
				t.Errorf("copied %d times, want %d", len(runner.Calls), len(tt.copies))
			}
		})
	}
}

func TestMarkTicketStarted_MakesTheFileAsTheAgent(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{}, nil)}

	if err := New(runner).MarkTicketStarted(t.Context(), "ng-scratch"); err != nil {
		t.Fatalf("MarkTicketStarted: %v", err)
	}

	want := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch", "/usr/bin/touch", "/var/lib/ng/ticket-started"}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
	}
}

func TestClearStatus_RecordsAHarnessThatCameUpBeforeItForgetsItIsReady(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{}, nil)}

	if err := New(runner).ClearStatus(t.Context(), "ng-scratch", true); err != nil {
		t.Fatalf("ClearStatus: %v", err)
	}

	asAgent := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch"}
	want := [][]string{append(slices.Clone(asAgent), touchPath, ng.CameUpFile), append(slices.Clone(asAgent), rmPath, "-f", ng.StatusFile)}
	if got := runner.Commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestSetGitIdentity_SetsTheNameAndEmailInTheAgentsGlobalConfig(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{}, nil)}

	if err := New(runner).SetGitIdentity(t.Context(), "ng-scratch", ng.GitIdentity{Name: "-Dev", Email: "dev@example.com"}); err != nil {
		t.Fatalf("SetGitIdentity: %v", err)
	}

	asAgent := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch", "/usr/bin/git", "config", "--global", "--replace-all", "--"}
	want := [][]string{append(slices.Clone(asAgent), "user.name", "-Dev"), append(slices.Clone(asAgent), "user.email", "dev@example.com")}
	if got := runner.Commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestSetGitIdentity_SaysWhatGitSaidWhenItFails(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "error: could not lock config file\n"}, &command.ExitError{Name: "docker", Code: 255})}

	err := New(runner).SetGitIdentity(t.Context(), "ng-scratch", ng.GitIdentity{Name: "Dev", Email: "dev@example.com"})

	if err == nil || err.Error() != "set user.name in ng-scratch: error: could not lock config file" {
		t.Errorf("SetGitIdentity() = %v, want git's own words", err)
	}
}

func TestScreen_IsTheLastLinesShownWithoutTheBlankOnesBelow(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "one\ntwo\nthree\n\n\n   \n"}, nil)}

	got, err := New(runner).Screen(t.Context(), "ng-scratch", ng.ScreenLook{Lines: 2})

	if err != nil || got != "two\nthree" {
		t.Errorf("Screen() = %q, %v, want the last two lines shown", got, err)
	}
	want := []string{"docker", "container", "exec", "--user", "agent", "ng-scratch", "/usr/bin/tmux", "capture-pane", "-p", "-t", "=agent:"}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
	}
}

func TestScreen_JoinedAsksTmuxToJoinTheLinesItWrapped(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "one\n"}, nil)}

	if _, err := New(runner).Screen(t.Context(), "ng-scratch", ng.ScreenLook{Lines: 2, Joined: true}); err != nil {
		t.Fatalf("Screen: %v", err)
	}

	if got := runner.Calls[0].Command(); got[len(got)-1] != "-J" {
		t.Errorf("ran %q, want capture-pane -J", got)
	}
}

func TestCheckLogin_ReadsTheLoginFromTheContainerNeverFromAnArgument(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "200"}, nil)}
	provider := ng.Provider{ID: "acme", Env: "ACME_TOKEN", LoginCheck: ng.LoginCheck{
		URL: "https://api.acme.test/v1/models", Header: "Authorization", Scheme: "Bearer ", Fixed: []string{"acme-version: 1"},
	}}

	if _, err := New(runner).CheckLogin(t.Context(), "ng-scratch", provider); err != nil {
		t.Fatalf("CheckLogin: %v", err)
	}

	want := []string{
		"docker", "container", "exec", "--user", "agent", "ng-scratch", "/bin/sh", "-c", loginScript, "sh", "ACME_TOKEN",
		"--silent", "--show-error", "--output", "/dev/null", "--write-out", "%{http_code}", "--max-time", "10",
		"--variable", "%ACME_TOKEN", "--expand-header", "Authorization: Bearer {{ACME_TOKEN}}",
		"--header", "acme-version: 1", "https://api.acme.test/v1/models",
	}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q,\nwant %q", runner.Calls[0].Command(), want)
	}
}

func TestCheckLogin(t *testing.T) {
	tests := []struct {
		name    string
		result  command.Result
		err     error
		want    ng.LoginReply
		wantErr bool
	}{
		{name: "the provider's status is its reply", result: command.Result{Stdout: "401"}, want: ng.LoginReply{Status: 401}},
		{name: "a container with no such login says it is missing", result: command.Result{Stdout: "missing\n"}, want: ng.LoginReply{Missing: true}},
		{
			name:   "no answer says why, in curl's words",
			result: command.Result{Stdout: "000", Stderr: "curl: (6) Could not resolve host: api.acme.test\n"},
			err:    &command.ExitError{Name: "docker", Code: 6},
			want:   ng.LoginReply{Saw: "curl: (6) Could not resolve host: api.acme.test"},
		},
		{
			name:    "a container that cannot run the check is an error",
			result:  command.Result{Stderr: "Error response from daemon: container is not running\n"},
			err:     &command.ExitError{Name: "docker", Code: 1},
			wantErr: true,
		},
		{name: "anything else written is an error", result: command.Result{Stdout: "hello"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(tt.result, tt.err)}

			got, err := New(runner).CheckLogin(t.Context(), "ng-scratch", ng.Provider{ID: "acme", Env: "ACME_TOKEN"})

			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("CheckLogin() = %+v, %v, want %+v and error %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestActivity(t *testing.T) {
	question := ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea or coffee?"}
	refused := &command.ExitError{Code: 1}
	tests := []struct {
		name    string
		result  command.Result
		fails   error
		want    ng.Activity
		wantErr bool
	}{
		{name: "what the harness signalled", result: command.Result{Stdout: `{"state":"blocked","blocked_on":"question","message":"Tea or coffee?"}`}, want: question},
		{name: "no file is no activity"},
		{name: "a container that cannot be read is an error", result: command.Result{Stderr: "container is not running"}, fails: refused, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(tt.result, tt.fails)}

			got, err := New(runner).Activity(t.Context(), "ng-scratch")

			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("Activity() = %+v, %v, want %+v and an error %t", got, err, tt.want, tt.wantErr)
			}
			ran := runner.Calls[0].Command()
			if limited := strings.Contains(strings.Join(ran, " "), "head -c"); !limited || !slices.Equal(ran[len(ran)-2:], []string{"/var/lib/ng-activity/activity", "16384"}) {
				t.Errorf("ran %q, want at most 16384 bytes of the activity file read", ran)
			}
		})
	}
}

func TestWatchAgents_TellsOfEachEventOfOnlyNgsContainers(t *testing.T) {
	r := &commandtest.Runner{Lines: []string{"start", "die"}}
	changes := 0

	err := New(r).WatchAgents(t.Context(), func() { changes++ })

	if err == nil || changes != 2 {
		t.Errorf("WatchAgents() = %v after %d changes, want an error, since docker stopped, after 2", err, changes)
	}
	command := strings.Join(r.Last().Command(), " ")
	for _, want := range []string{"docker events", "--filter type=container", "--filter event=start", "--filter event=die", "--filter event=health_status", strings.Join(labelFilters(ng.ImageLabels()), " ")} {
		if !strings.Contains(command, want) {
			t.Errorf("ran %q, want it to hold %q", command, want)
		}
	}
}

func TestWatchActivity_HoldsTheInputItsWatcherEndsWith(t *testing.T) {
	r := &commandtest.Runner{Lines: []string{"changed"}}
	changes := 0

	err := New(r).WatchActivity(t.Context(), "ng-alpha", func() { changes++ })

	if err == nil || changes != 1 {
		t.Errorf("WatchActivity() = %v after %d changes, want an error, since docker stopped, after 1", err, changes)
	}
	if last := r.Last(); !last.Options.HoldInput || !slices.Contains(last.Args, "--interactive") || !slices.Contains(last.Args, "ng-alpha") {
		t.Errorf("ran %q holding its input %t, want ng-alpha's input open", last.Args, last.Options.HoldInput)
	}
}
func TestNetworkExists_IsAFilteredListMatchedByTheWholeName(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		want   bool
	}{
		{name: "the network is listed", stdout: `{"Name":"ng","Driver":"bridge"}` + "\n", want: true},
		{name: "only a network whose name holds it is listed", stdout: `{"Name":"ng-other","Driver":"bridge"}` + "\n"},
		{name: "nothing is listed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.stdout}, nil)}

			got, err := New(runner).NetworkExists(t.Context(), "ng")

			if err != nil || got != tt.want {
				t.Errorf("NetworkExists() = %t, %v, want %t", got, err, tt.want)
			}
			want := []string{"docker", "network", "ls", "--filter", "name=ng", "--filter", "label=ng=1", "--format", "{{json .}}"}
			if !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func TestCreateNetwork_LabelsItAsNgsAndToleratesOneMadeFirst(t *testing.T) {
	tests := []struct {
		name    string
		create  error
		listed  string
		wantErr bool
	}{
		{name: "it is made"},
		{name: "another ng made it first", create: &command.ExitError{Name: "docker", Code: 1}, listed: `{"Name":"ng"}` + "\n"},
		{name: "it could not be made", create: &command.ExitError{Name: "docker", Code: 1}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
				args := call.Args
				if args[1] == "create" {
					return command.Result{Stderr: "network with name ng already exists\n"}, tt.create
				}
				return command.Result{Stdout: tt.listed}, nil
			}}

			err := New(runner).CreateNetwork(t.Context(), "ng")

			if (err != nil) != tt.wantErr {
				t.Errorf("CreateNetwork() = %v, want error %t", err, tt.wantErr)
			}
			if want := []string{"docker", "network", "create", "--label", "ng=1", "ng"}; !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}
