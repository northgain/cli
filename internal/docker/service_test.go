package docker

import (
	"archive/tar"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func postgres() ng.Service {
	return ng.Service{Repo: ngtest.Repo("https://github.com/northgain/monorepo"), Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}}
}

func exitWith(code int, stderr string) commandtest.Response {
	return commandtest.Response{Result: command.Result{Stderr: stderr}, Err: &command.ExitError{Name: "docker", Code: code}}
}

func TestCreateServiceContainer_MakesItLabelledOnTheNetworkWithAVolumeAtEachPath(t *testing.T) {
	runner := &commandtest.Runner{}
	service := postgres()

	err := New(runner).CreateServiceContainer(t.Context(), ng.ServiceSpec{Service: service, Volumes: []string{"/var/lib/postgresql", "/data,x"}})

	want := slices.Concat(
		[]string{"docker", "container", "create", "--name", "ng-service-northgain-monorepo-postgres-18", "--pull", "never", "--security-opt", "no-new-privileges",
			"--network", "ng", "--restart", "unless-stopped"},
		labelArgs(service.Labels()),
		[]string{
			"--mount", "type=volume,source=" + service.Volume("/var/lib/postgresql") + ",target=/var/lib/postgresql",
			"--mount", `type=volume,source=` + service.Volume("/data,x") + `,"target=/data,x"`,
			"postgres:18-alpine",
		},
	)
	if err != nil || !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("CreateServiceContainer() = %v, ran %q\nwant %q", err, runner.Calls[0].Command(), want)
	}
}

func TestCreateServiceContainer_IsDoneOnlyWhenTheServicesOwnContainerIsThere(t *testing.T) {
	inUse := exitWith(1, `Error response from daemon: Conflict. The container name "/ng-service-northgain-monorepo-postgres-18" is already in use`)
	tests := []struct {
		name    string
		labels  string
		wantErr bool
	}{
		{name: "another ng made the service's container", labels: `{"ng":"1","ng.service":"postgres-18","ng.service-repo":"github.com/northgain/monorepo"}`},
		{name: "a container that is no service's has its name", labels: `{"ng":"1"}`, wantErr: true},
		{name: "another repo's service has its name", labels: `{"ng":"1","ng.service":"postgres-18","ng.service-repo":"gitlab.com/northgain/monorepo"}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.InOrder(inUse,
				commandtest.Response{Result: command.Result{Stdout: `{"ID":"abc","Names":"ng-service-northgain-monorepo-postgres-18"}` + "\n"}},
				commandtest.Response{Result: command.Result{Stdout: `{"Name":"/ng-service-northgain-monorepo-postgres-18","State":{"Status":"created"},"Config":{"Labels":` + tt.labels + `}}` + "\n"}},
			)}

			err := New(runner).CreateServiceContainer(t.Context(), ng.ServiceSpec{Service: postgres()})

			if (err != nil) != tt.wantErr {
				t.Fatalf("CreateServiceContainer() = %v, want an error %t", err, tt.wantErr)
			}
			if tt.wantErr && !strings.Contains(err.Error(), "is already in use") {
				t.Errorf("error = %v, want Docker's own words", err)
			}
		})
	}
}

func TestCreateServiceVolume_IsLabelledAndDoneWhenAnotherNgMadeIt(t *testing.T) {
	service := postgres()
	name := service.Volume("/var/lib/postgresql")
	runner := &commandtest.Runner{Reply: commandtest.InOrder(
		exitWith(1, "volume exists"),
		commandtest.Response{Result: command.Result{Stdout: `{"Name":"` + name + `"}` + "\n"}},
	)}

	err := New(runner).CreateServiceVolume(t.Context(), service, "/var/lib/postgresql")

	want := slices.Concat([]string{"docker", "volume", "create"}, labelArgs(service.VolumeLabels("/var/lib/postgresql")), []string{name})
	if err != nil || !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("CreateServiceVolume() = %v, ran %q\nwant %q", err, runner.Calls[0].Command(), want)
	}
	if !slices.Contains(runner.Calls[1].Command(), "label=ng.volume-path=/var/lib/postgresql") {
		t.Errorf("checked with %q, want the volume's labels", runner.Calls[1].Command())
	}
}

func TestCopyScript_CopiesNgServiceIntoNgsOwnFolderRunnable(t *testing.T) {
	runner := &commandtest.Runner{}

	err := New(runner).CopyScript(t.Context(), "ng-service-northgain-monorepo-postgres-18", []byte("#!/bin/sh\n"))

	if err != nil || !slices.Equal(runner.Calls[0].Command(), []string{"docker", "container", "cp", "-", "ng-service-northgain-monorepo-postgres-18:/"}) {
		t.Fatalf("CopyScript() = %v, ran %q", err, runner.Calls[0].Command())
	}
	archive := tar.NewReader(strings.NewReader(runner.Calls[0].Options.Input))
	var got []string
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(archive) //nolint:errcheck // a short read shows as wrong content below
		got = append(got, header.Name+" "+header.FileInfo().Mode().String()+" "+string(content))
	}
	want := []string{"ng/ drwxr-xr-x ", "ng/ng-service -rwxr-xr-x #!/bin/sh\n"}
	if !slices.Equal(got, want) {
		t.Errorf("archive = %q, want %q", got, want)
	}
}

func TestServiceReady(t *testing.T) {
	tests := []struct {
		name    string
		reply   commandtest.Response
		want    bool
		wantErr bool
	}{
		{name: "ng-service exits 0", want: true},
		{name: "ng-service exits 1", reply: exitWith(1, "")},
		{name: "the container does not run", reply: exitWith(1, "container is not running")},
		{name: "ng-service exits 127 while a tool it calls is not there yet", reply: exitWith(127, "psql: not found")},
		{name: "docker cannot be started", reply: commandtest.Response{Err: errors.New("docker: executable file not found")}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(tt.reply.Result, tt.reply.Err)}

			got, err := New(runner).ServiceReady(t.Context(), "ng-service-northgain-monorepo-postgres-18")

			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("ServiceReady() = %t, %v, want %t, an error %t", got, err, tt.want, tt.wantErr)
			}
			if want := []string{"docker", "container", "exec", "ng-service-northgain-monorepo-postgres-18", "/ng/ng-service", "ready"}; !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func TestImageVolumes_PullsOnlyAnImageDockerDoesNotHold(t *testing.T) {
	inspect := commandtest.Response{Result: command.Result{Stdout: `{"Config":{"Volumes":{"/var/lib/postgresql":{},"/b":{}}}}` + "\n"}}
	tests := []struct {
		name     string
		image    string
		listed   string
		wantPull bool
	}{
		{name: "held by its tag", image: "postgres:18-alpine", listed: `{"Repository":"postgres","Tag":"18-alpine","Digest":"sha256:1"}`},
		{name: "held, written with docker.io", image: "docker.io/library/postgres:18-alpine", listed: `{"Repository":"postgres","Tag":"18-alpine","Digest":"sha256:1"}`},
		{name: "held by its digest", image: "postgres@sha256:1", listed: `{"Repository":"postgres","Tag":"<none>","Digest":"sha256:1"}`},
		{name: "another tag only", image: "postgres:18-alpine", listed: `{"Repository":"postgres","Tag":"17","Digest":"sha256:2"}`, wantPull: true},
		{name: "a registry's port is not a tag", image: "registry:5000/postgres", listed: `{"Repository":"registry:5000/postgres","Tag":"latest","Digest":"sha256:3"}`},
		{name: "nothing held", image: "postgres:18-alpine", wantPull: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			replies := []commandtest.Response{{Result: command.Result{Stdout: tt.listed + "\n"}}}
			if tt.wantPull {
				replies = append(replies, commandtest.Response{})
			}
			runner := &commandtest.Runner{Reply: commandtest.InOrder(append(replies, inspect)...)}

			got, err := New(runner).ImageVolumes(t.Context(), tt.image)

			if err != nil || !slices.Equal(got, []string{"/b", "/var/lib/postgresql"}) {
				t.Errorf("ImageVolumes() = %q, %v", got, err)
			}
			pulled := slices.ContainsFunc(runner.Calls, func(c commandtest.Call) bool { return slices.Contains(c.Args, "pull") })
			if pulled != tt.wantPull {
				t.Errorf("pulled = %t, want %t: %q", pulled, tt.wantPull, runner.Commands())
			}
		})
	}
}

func TestFindService_FindsOnlyTheServicesLabelledContainer(t *testing.T) {
	runner := &commandtest.Runner{}

	state, _, err := New(runner).FindService(t.Context(), postgres())

	want := []string{"docker", "container", "ls", "--all", "--filter", "name=^ng-service-northgain-monorepo-postgres-18$", "--format", "{{json .}}"}
	if err != nil || state != ng.ContainerMissing || !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("FindService() = %q, %v, ran %q\nwant %q", state, err, runner.Calls[0].Command(), want)
	}
}

func TestServiceUsers_ListsOnlyRunningContainersLabelledAsUsingIt(t *testing.T) {
	runner := &commandtest.Runner{}

	if _, err := New(runner).ServiceUsers(t.Context(), postgres()); err != nil {
		t.Fatal(err)
	}

	want := []string{"docker", "container", "ls", "--all", "--filter", "label=ng=1", "--filter", "label=ng.uses.github.com/northgain/monorepo/postgres-18=1", "--filter", "status=running", "--format", "{{json .}}"}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q\nwant %q", runner.Calls[0].Command(), want)
	}
}

func TestFindService_TellsAnotherServicesContainerOfTheNameFromNone(t *testing.T) {
	const listed = `{"ID":"abc","Names":"ng-service-northgain-monorepo-postgres-18"}` + "\n"
	tests := []struct {
		name   string
		labels string
		want   ng.ContainerState
	}{
		{name: "another repo's service", labels: `{"ng":"1","ng.service":"monorepo-postgres-18","ng.service-repo":"github.com/acme/northgain"}`, want: ng.ContainerRunning},
		{name: "a container that is no service's", labels: `{"ng":"1"}`, want: ng.ContainerMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.InOrder(
				commandtest.Response{Result: command.Result{Stdout: listed}},
				commandtest.Response{Result: command.Result{Stdout: `{"Name":"/ng-service-northgain-monorepo-postgres-18","State":{"Status":"running"},"Config":{"Labels":` + tt.labels + `}}` + "\n"}},
			)}

			state, labels, err := New(runner).FindService(t.Context(), postgres())

			if err != nil || state != tt.want || (labels != nil) != (tt.want == ng.ContainerRunning) {
				t.Errorf("FindService() = %q, %v, %v, want %q", state, labels, err, tt.want)
			}
		})
	}
}

func TestFindService_ADotInTheReposNameMatchesOnlyADot(t *testing.T) {
	runner := &commandtest.Runner{}
	service := ng.Service{Repo: ngtest.Repo("https://github.com/northgain/site.js"), Name: "redis-8"}

	if _, _, err := New(runner).FindService(t.Context(), service); err != nil {
		t.Fatal(err)
	}

	if want := `name=^ng-service-northgain-site\.js-redis-8$`; !slices.Contains(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want it filtered by %s", runner.Calls[0].Command(), want)
	}
}

func TestServiceContainers_ListsEveryReposServiceOfTheName(t *testing.T) {
	runner := &commandtest.Runner{}

	if _, err := New(runner).ServiceContainers(t.Context(), "postgres-18"); err != nil {
		t.Fatal(err)
	}

	want := []string{"docker", "container", "ls", "--all", "--filter", "label=ng=1", "--filter", "label=ng.service=postgres-18", "--format", "{{json .}}"}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q\nwant %q", runner.Calls[0].Command(), want)
	}
}
