package docker

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func testHub() ng.Hub {
	return ng.HubFor("v1.2.3", ng.Image{Files: map[string]ng.ImageFile{ng.Dockerfile: {Text: "FROM scratch\n"}}})
}

func TestCreateHub_OpensNothingOfTheMacAndHoldsNoLogin(t *testing.T) {
	runner := &commandtest.Runner{}
	hub := testHub()

	if err := New(runner).CreateHub(t.Context(), hub, netip.MustParseAddr("172.18.0.2")); err != nil {
		t.Fatalf("CreateHub: %v", err)
	}

	want := []string{
		"docker", "container", "create", "--name", "ng-hub", "--pull", "never", "--security-opt", "no-new-privileges", "--network", "ng-hub-network",
		"--init", "--cap-drop", "ALL", "--memory", ng.HubMemory, "--pids-limit", "256",
		"--ip", "172.18.0.2", "--read-only", "--tmpfs", "/tmp:size=64m", "--restart", "unless-stopped",
		"--mount", "type=volume,source=ng-hub-store,target=/data",
		"--label", "ng=1", "--label", "ng.hub=ng-hub", "--label", "ng.version=v1.2.3",
		hub.Image.Tag(),
	}
	if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
		t.Errorf("ran %q,\nwant %q", got, want)
	}
}

func TestFindHub_ReadsItsImageHealthAndVersion(t *testing.T) {
	hub := testHub()
	runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
		if call.Args[1] == "inspect" {
			return command.Result{Stdout: `{"Name":"/ng-hub","State":{"Status":"running","Health":{"Status":"healthy"}},"Config":{"Image":"` + hub.Image.Tag() + `","Labels":{"ng":"1","ng.hub":"ng-hub","ng.version":"v1.2.3"}}}` + "\n"}, nil
		}
		return command.Result{Stdout: `{"ID":"c1"}` + "\n"}, nil
	}}

	got, err := New(runner).FindHub(t.Context(), hub)

	want := ng.HubContainer{State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthHealthy, Version: "v1.2.3"}
	if err != nil || got != want {
		t.Errorf("FindHub() = %+v, %v; want %+v", got, err, want)
	}
	if ls := strings.Join(runner.Calls[0].Command(), " "); !strings.Contains(ls, "--filter name=^ng-hub$ --filter label=ng=1 --filter label=ng.hub=ng-hub") {
		t.Errorf("listed with %q, want the hub's name and labels", ls)
	}
}

func TestCreateVolume_LabelsItAsTheHubs(t *testing.T) {
	runner := &commandtest.Runner{}

	if err := New(runner).CreateVolume(t.Context(), testHub()); err != nil {
		t.Fatalf("CreateVolume: %v", err)
	}

	want := []string{"docker", "volume", "create", "--label", "ng=1", "--label", "ng.hub=ng-hub", "--label", "ng.version=v1.2.3", "ng-hub-store"}
	if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestRemoveVolume_RemovesOnlyAVolumeNgMadeForTheHub(t *testing.T) {
	tests := []struct {
		name   string
		listed string
		want   [][]string
	}{
		{
			name:   "the hub's volume",
			listed: `{"Name":"ng-hub-store"}` + "\n",
			want: [][]string{
				{"docker", "volume", "ls", "--filter", "name=ng-hub-store", "--filter", "label=ng=1", "--filter", "label=ng.hub=ng-hub", "--format", "{{json .}}"},
				{"docker", "volume", "rm", "ng-hub-store"},
			},
		},
		{
			name: "no volume of the hub's",
			want: [][]string{{"docker", "volume", "ls", "--filter", "name=ng-hub-store", "--filter", "label=ng=1", "--filter", "label=ng.hub=ng-hub", "--format", "{{json .}}"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.listed}, nil)}

			if err := New(runner).RemoveVolume(t.Context(), testHub()); err != nil {
				t.Fatalf("RemoveVolume: %v", err)
			}

			if !slices.EqualFunc(runner.Commands(), tt.want, slices.Equal) {
				t.Errorf("ran %q, want %q", runner.Commands(), tt.want)
			}
		})
	}
}

func TestHubLogs_FollowsOnlyWhenAsked(t *testing.T) {
	for _, follow := range []bool{false, true} {
		runner := &commandtest.Runner{Lines: []string{"Serving the hub on [::]:7878. Stop it with Ctrl-C."}}
		var lines []string

		err := New(runner).HubLogs(t.Context(), ng.HubFor("v1.2.3", ng.Image{}), follow, func(line string) { lines = append(lines, line) })

		want := []string{"docker", "container", "logs", "ng-hub"}
		if follow {
			want = []string{"docker", "container", "logs", "--follow", "ng-hub"}
		}
		if err != nil || !slices.Equal(runner.Calls[0].Command(), want) || len(lines) != 1 {
			t.Errorf("HubLogs(follow %t) = %v, ran %q passing %q; want %q passing its one line", follow, err, runner.Calls[0].Command(), lines, want)
		}
	}
}

func TestCreateHubNetwork_PinsTheSubnetDockerPicksWithRoomForTheHub(t *testing.T) {
	hub := testHub()
	tests := []struct {
		name    string
		create  error
		listed  string
		wantErr bool
	}{
		{name: "it is made"},
		{name: "another ng made it first", create: &command.ExitError{Name: "docker", Code: 1}, listed: `{"Name":"ng-hub-network"}` + "\n"},
		{name: "it could not be made", create: &command.ExitError{Name: "docker", Code: 1}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
				args := call.Args
				switch {
				case args[1] == "inspect":
					return command.Result{Stdout: `{"IPAM":{"Config":[{"Subnet":"172.20.0.0/16","Gateway":"172.20.0.1"}]}}` + "\n"}, nil
				case args[1] == "create" && args[len(args)-1] == hub.Network:
					return command.Result{Stderr: "network with name ng-hub-network already exists\n"}, tt.create
				}
				return command.Result{Stdout: tt.listed}, nil
			}}

			err := New(runner).CreateHubNetwork(t.Context(), hub)

			if (err != nil) != tt.wantErr {
				t.Errorf("CreateHubNetwork() = %v, want error %t", err, tt.wantErr)
			}
			want := [][]string{
				{"docker", "network", "create", "--label", "ng=1", "--label", "ng.hub=ng-hub", "ng-hub-network-probe"},
				{"docker", "network", "inspect", "ng-hub-network-probe", "--format", "{{json .}}"},
				{"docker", "network", "rm", "ng-hub-network-probe"},
				{"docker", "network", "create", "--subnet", "172.20.0.0/16", "--gateway", "172.20.0.1", "--ip-range", "172.20.128.0/17",
					"--label", "ng=1", "--label", "ng.hub=ng-hub", "ng-hub-network"},
			}
			for i, command := range want {
				if got := runner.Calls[i].Command(); !slices.Equal(got, command) {
					t.Errorf("run %d = %q,\nwant %q", i, got, command)
				}
			}
		})
	}
}

func TestHubNetwork_RefusesASubnetNoHubCanBeOn(t *testing.T) {
	tests := []struct {
		name      string
		inspected string
		want      string
	}{
		{name: "a /16", inspected: `{"IPAM":{"Config":[{"Subnet":"172.20.0.0/16"}]}}`, want: "172.20.0.2:7878"},
		{name: "no subnet", inspected: `{"IPAM":{"Config":[]}}`},
		{name: "two subnets", inspected: `{"IPAM":{"Config":[{"Subnet":"172.20.0.0/16"},{"Subnet":"fd00::/64"}]}}`},
		{name: "too small", inspected: `{"IPAM":{"Config":[{"Subnet":"172.20.0.0/30"}]}}`},
		{name: "not a subnet", inspected: `{"IPAM":{"Config":[{"Subnet":"nonsense"}]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.inspected + "\n"}, nil)}

			laid, err := New(runner).HubNetwork(t.Context(), testHub())

			if got := laid.Hub; tt.want != "" && (err != nil || got.String() != tt.want) || tt.want == "" && err == nil {
				t.Errorf("HubNetwork() = %s, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestNetworkInUse_CountsEveryContainerButTheHub(t *testing.T) {
	hub := testHub()
	tests := []struct {
		name   string
		listed string
		want   bool
	}{
		{name: "nothing on it"},
		{name: "the hub alone", listed: `{"ID":"a","Names":"ng-hub"}` + "\n"},
		{name: "an agent", listed: `{"ID":"a","Names":"ng-hub"}` + "\n" + `{"ID":"b","Names":"ng-api-42"}` + "\n", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.listed}, nil)}

			got, err := New(runner).NetworkInUse(t.Context(), hub)

			if err != nil || got != tt.want {
				t.Errorf("NetworkInUse() = %t, %v, want %t", got, err, tt.want)
			}
			want := []string{"docker", "container", "ls", "--all", "--filter", "network=ng-hub-network", "--format", "{{json .}}"}
			if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
				t.Errorf("ran %q, want %q", got, want)
			}
		})
	}
}

func TestHubAgents_ReadsWhatTheHubKnowsInsideItsContainer(t *testing.T) {
	hub := testHub()
	hash := ng.HashToken(ng.NewSecret("a token"))
	tests := []struct {
		name    string
		listed  string
		want    []ng.HubAgent
		wantErr bool
	}{
		{name: "none", listed: "[]\n", want: []ng.HubAgent{}},
		{name: "a worker", listed: `[{"agent":"api-42","role":"worker","token_hash":"` + hash.String() + `"}]`, want: []ng.HubAgent{{Target: "api-42", Role: ng.RoleWorker, TokenHash: hash}}},
		{name: "a hash that is not one", listed: `[{"agent":"api-42","role":"worker","token_hash":"secret"}]`, wantErr: true},
		{name: "a role the hub does not give", listed: `[{"agent":"api-42","role":"admin","token_hash":"` + hash.String() + `"}]`, wantErr: true},
		{name: "a name no agent may have", listed: `[{"agent":"../x","role":"worker","token_hash":"` + hash.String() + `"}]`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.listed}, nil)}

			got, err := New(runner).HubAgents(t.Context(), hub)

			if (err != nil) != tt.wantErr || !tt.wantErr && !slices.Equal(got, tt.want) {
				t.Errorf("HubAgents() = %v, %v; want %v, error %t", got, err, tt.want, tt.wantErr)
			}
			want := []string{"docker", "container", "exec", "ng-hub", "/ng", "hub", "agents", "--store", "/data/hub.db"}
			if got := runner.Calls[0].Command(); !slices.Equal(got, want) {
				t.Errorf("ran %q, want %q", got, want)
			}
		})
	}
}

func TestJoinHubAndLeaveHub_NameTheAgentByItsTokensHashAlone(t *testing.T) {
	hub := testHub()
	agent := ng.HubAgent{Target: "api-42", Role: ng.RoleOrchestrator, TokenHash: ng.HashToken(ng.NewSecret("a token"))}
	runner := &commandtest.Runner{}
	cli := New(runner)

	if err := cli.JoinHub(t.Context(), hub, agent); err != nil {
		t.Fatalf("JoinHub: %v", err)
	}
	if err := cli.LeaveHub(t.Context(), hub, agent); err != nil {
		t.Fatalf("LeaveHub: %v", err)
	}

	want := [][]string{
		{"docker", "container", "exec", "ng-hub", "/ng", "hub", "join", "api-42", "--role", "orchestrator", "--token-hash", agent.TokenHash.String(), "--store", "/data/hub.db"},
		{"docker", "container", "exec", "ng-hub", "/ng", "hub", "leave", "api-42", "--token-hash", agent.TokenHash.String(), "--store", "/data/hub.db"},
	}
	for i, command := range want {
		if got := runner.Calls[i].Command(); !slices.Equal(got, command) {
			t.Errorf("run %d = %q,\nwant %q", i, got, command)
		}
	}
}

func TestNetworks_NamesEveryNetworkNgMade(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `{"Name":"ng-hub-network"}` + "\n" + `{"Name":"ng-hub-network-0123456789abcdef"}` + "\n"}, nil)}

	got, err := New(runner).Networks(t.Context())

	if want := []string{"ng-hub-network", "ng-hub-network-0123456789abcdef"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Networks() = %q, %v, want %q", got, err, want)
	}
	if want := []string{"docker", "network", "ls", "--filter", "label=ng=1", "--format", "{{json .}}"}; !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
	}
}

func TestCreateHubNetwork_ProbesAgainWhenAnotherNgTookTheSubnet(t *testing.T) {
	hub := testHub()
	made := 0
	runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
		args := call.Args
		switch {
		case args[1] == "inspect":
			return command.Result{Stdout: `{"IPAM":{"Config":[{"Subnet":"172.20.0.0/16"}]}}` + "\n"}, nil
		case args[1] == "create" && args[len(args)-1] == hub.Network:
			if made++; made == 1 {
				return command.Result{Stderr: "Pool overlaps with other one on this address space\n"}, &command.ExitError{Name: "docker", Code: 1}
			}
		}
		return command.Result{}, nil
	}}

	err := New(runner).CreateHubNetwork(t.Context(), hub)

	if err != nil || made != 2 {
		t.Errorf("CreateHubNetwork() = %v after %d makes, want it made on the second probe", err, made)
	}
}
