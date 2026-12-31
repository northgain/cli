package service_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/service"
	"github.com/northgain/cli/internal/service/servicetest"
)

func services(docker *servicetest.Docker, locks *servicetest.Locks) service.Services {
	return service.Services{Locks: locks, Docker: docker, Containers: docker, Inside: docker, Users: docker, Poll: time.Millisecond}
}

func starter(docker *servicetest.Docker, locks *servicetest.Locks, copies ...ng.ServiceCopy) service.Start {
	if copies == nil {
		copies = []ng.ServiceCopy{servicetest.Postgres()}
	}
	return service.Start{Checkout: checkout(servicetest.Checkout{Copies: copies}), Services: services(docker, locks)}
}

func startInput() service.StartInput {
	return service.StartInput{Dir: servicetest.Dir, Name: "postgres-18"}
}

type asker struct {
	answer bool
	asked  []service.StopQuestion
}

func (a *asker) ConfirmStopService(_ context.Context, q service.StopQuestion) (bool, error) {
	a.asked = append(a.asked, q)
	return a.answer, nil
}

func TestStart_MakesWhatIsMissingThenWaitsForReady(t *testing.T) {
	docker := &servicetest.Docker{Declared: []string{"/var/lib/postgresql"}, NotReady: 2}
	locks := &servicetest.Locks{}

	result, err := starter(docker, locks).Run(t.Context(), startInput())

	if err != nil || result.Failed() {
		t.Fatalf("Run() = %+v, %v", result, err)
	}
	want := []string{"create-network", "create-volume /var/lib/postgresql", "create-container postgres:18-alpine", "copy-script", "start-container"}
	if !slices.Equal(docker.Calls, want) {
		t.Errorf("calls = %q, want %q", docker.Calls, want)
	}
	wantActions := []ng.ServiceAction{ng.ServiceCreateNetwork, ng.ServiceCreateVolume, ng.ServiceCreateContainer, ng.ServiceCopyScript, ng.ServiceStartContainer, ng.ServiceWaitForReady}
	if !slices.Equal(result.Actions, wantActions) {
		t.Errorf("actions = %q, want %q", result.Actions, wantActions)
	}
	if docker.Asks != 3 || string(docker.Script) != "#!/bin/sh\n" || result.From != servicetest.Postgres().Where {
		t.Errorf("asks = %d, script = %q, from = %q", docker.Asks, docker.Script, result.From)
	}
	if !slices.Equal(locks.Waited, []bool{true}) || locks.Released != 1 {
		t.Errorf("locks waited %v, released %d; want one waited take, released", locks.Waited, locks.Released)
	}
}

func TestStart_SecondRunChangesNothing(t *testing.T) {
	docker := &servicetest.Docker{Declared: []string{"/var/lib/postgresql"}}
	start := starter(docker, &servicetest.Locks{})
	if _, err := start.Run(t.Context(), startInput()); err != nil {
		t.Fatal(err)
	}
	docker.Calls, docker.Pulls = nil, 0

	result, err := start.Run(t.Context(), startInput())

	if err != nil || !slices.Equal(result.Actions, []ng.ServiceAction{ng.ServiceWaitForReady}) || len(docker.Calls) != 0 || docker.Pulls != 0 || !result.Found {
		t.Errorf("second Run() = %+v, %v, calls %q, pulls %d; want it only asked whether it is ready", result, err, docker.Calls, docker.Pulls)
	}
}

func TestStart_AStoppedServiceKeepsItsContainerAndPullsNothing(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.State = ng.ContainerStopped

	result, err := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())

	want := []string{"copy-script", "start-container"}
	if err != nil || !slices.Equal(docker.Calls, want) || docker.Pulls != 0 {
		t.Errorf("Run() = %+v, %v, calls %q, pulls %d; want %q and no pull", result, err, docker.Calls, docker.Pulls, want)
	}
}

func TestStart_AChangedImageMakesAStoppedContainerAgainAndKeepsItsVolumes(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.State = ng.ContainerStopped
	changed := servicetest.Postgres()
	changed.Service.Image = "postgres:18.2-alpine"

	_, err := starter(docker, &servicetest.Locks{}, changed).Run(t.Context(), startInput())

	want := []string{"remove-container", "create-volume /var/lib/postgresql", "create-container postgres:18.2-alpine", "copy-script", "start-container"}
	if err != nil || !slices.Equal(docker.Calls, want) {
		t.Errorf("Run() err %v, calls %q, want %q", err, docker.Calls, want)
	}
}

func TestStart_AChangedImageLeavesARunningServiceAndWarns(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	changed := servicetest.Postgres()
	changed.Service.Image = "postgres:18.2-alpine"

	result, err := starter(docker, &servicetest.Locks{}, changed).Run(t.Context(), startInput())

	if err != nil || len(docker.Calls) != 0 || result.Failed() || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != ng.ReasonOutdated {
		t.Errorf("Run() = %+v, %v, calls %q; want one Outdated warning and nothing done", result, err, docker.Calls)
	}
}

func TestStart_RefusesCopiesThatDifferBeforeAnythingChanges(t *testing.T) {
	other := servicetest.Postgres()
	other.Where, other.Script = "./apps/web/.ng/services/postgres-18", []byte("#!/bin/sh\nexit 1\n")
	docker := &servicetest.Docker{}
	locks := &servicetest.Locks{}

	result, err := starter(docker, locks, servicetest.Postgres(), other).Run(t.Context(), startInput())

	if err != nil || !result.Failed() || len(docker.Calls) != 0 || len(locks.Waited) != 0 {
		t.Errorf("Run() = %+v, %v, calls %q, locks %v; want refused before any lock", result, err, docker.Calls, locks.Waited)
	}
}

func TestStart_ANameNoFolderDefinesIsANameError(t *testing.T) {
	_, err := starter(&servicetest.Docker{}, &servicetest.Locks{}).Run(t.Context(), service.StartInput{Dir: servicetest.Dir, Name: "redis-8"})

	var bad ng.NameError
	if !errors.As(err, &bad) || !slices.Equal(bad.Valid, []string{"postgres-18"}) {
		t.Errorf("Run() error = %v, want a NameError offering postgres-18", err)
	}
}

func TestStart_ANameNoServiceCanHaveIsANameError(t *testing.T) {
	_, err := starter(&servicetest.Docker{}, &servicetest.Locks{}).Run(t.Context(), service.StartInput{Dir: servicetest.Dir, Name: "../postgres"})

	var bad ng.NameError
	if !errors.As(err, &bad) {
		t.Errorf("Run() error = %v, want a NameError", err)
	}
}

func TestStart_AServiceThatStopsBeforeReadyIsKeptAndPointsAtItsLog(t *testing.T) {
	docker := &servicetest.Docker{Declared: []string{"/data"}, NotReady: 100, States: []ng.ContainerState{ng.ContainerRunning, ng.ContainerStopped}}

	result, err := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())

	if err != nil || !result.Failed() || result.Diagnostics[0].Fix != "docker logs ng-service-northgain-monorepo-postgres-18" || docker.State == ng.ContainerMissing {
		t.Errorf("Run() = %+v, %v; want a failure pointing at the log, container kept", result, err)
	}
	if slices.Contains(result.Actions, ng.ServiceWaitForReady) {
		t.Errorf("actions = %q, want no wait-for-ready", result.Actions)
	}
}

func TestStart_AServiceNeverReadyGivesUpAtItsLimit(t *testing.T) {
	docker := &servicetest.Docker{NotReady: 1 << 30}
	start := starter(docker, &servicetest.Locks{})
	start.Services.ReadyLimit = 20 * time.Millisecond

	result, err := start.Run(t.Context(), startInput())

	if err != nil || !result.Failed() || result.Diagnostics[0].Reason != ng.ReasonNotRunning {
		t.Errorf("Run() = %+v, %v; want NotRunning after the limit", result, err)
	}
}

func TestStart_AnImageThatDeclaresNoVolumeRunsWithoutOne(t *testing.T) {
	docker := &servicetest.Docker{Network: true}

	_, err := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())

	want := []string{"create-container postgres:18-alpine", "copy-script", "start-container"}
	if err != nil || !slices.Equal(docker.Calls, want) {
		t.Errorf("Run() err %v, calls %q, want %q", err, docker.Calls, want)
	}
}

func TestStart_RefusesAPausedContainer(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.State = "paused"

	result, err := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())

	if err != nil || !result.Failed() || result.Diagnostics[0].Fix != "ng service stop postgres-18 --repo github.com/northgain/monorepo" || len(docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v; want refused with the stop as its fix", result, err)
	}
}

func TestStop_StopsAndKeepsTheContainer(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}

	result, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if err != nil || !slices.Equal(docker.Calls, []string{"stop-container"}) || docker.State != ng.ContainerStopped {
		t.Errorf("Run() = %+v, %v, calls %q; want only a stop", result, err, docker.Calls)
	}
}

func TestStop_SecondRunChangesNothing(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}
	if _, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"}); err != nil {
		t.Fatal(err)
	}
	docker.Calls = nil

	result, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if err != nil || len(docker.Calls) != 0 || len(result.Actions) != 0 || !result.Found {
		t.Errorf("second Run() = %+v, %v, calls %q; want nothing done", result, err, docker.Calls)
	}
}

func TestStop_AsksNamingTheRunningAgentsThatUseIt(t *testing.T) {
	tests := []struct {
		name      string
		yes       bool
		answer    bool
		wantAsked bool
		wantCalls []string
	}{
		{name: "yes to the question stops it", answer: true, wantAsked: true, wantCalls: []string{"stop-container"}},
		{name: "no to the question changes nothing", wantAsked: true},
		{name: "--yes stops without asking", yes: true, wantCalls: []string{"stop-container"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := servicetest.Running(servicetest.Postgres().Service)
			docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
			ask := &asker{answer: tt.answer}
			stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}

			result, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18", Yes: tt.yes, Ask: ask})

			if err != nil || !slices.Equal(docker.Calls, tt.wantCalls) || result.Declined != (tt.wantAsked && !tt.answer) {
				t.Errorf("Run() = %+v, %v, calls %q, want %q", result, err, docker.Calls, tt.wantCalls)
			}
			if (len(ask.asked) == 1) != tt.wantAsked {
				t.Fatalf("asked %d times, want asked %t", len(ask.asked), tt.wantAsked)
			}
			if tt.wantAsked && (len(ask.asked[0].Users) != 1 || ask.asked[0].Users[0].Target != "api-42") {
				t.Errorf("asked about %+v, want api-42", ask.asked[0].Users)
			}
		})
	}
}

func TestStop_WithNoOneToAskChangesNothing(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}

	_, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if !errors.Is(err, ng.ErrNoOneToAsk) || len(docker.Calls) != 0 {
		t.Errorf("Run() error = %v, calls %q; want ErrNoOneToAsk and nothing done", err, docker.Calls)
	}
}

func TestStop_NeverNamesAContainerWhoseLabelsAreNotAnAgents(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	forged := servicetest.User("api-42")
	forged.Name = "something-else"
	docker.Users = []ng.AgentContainer{forged}
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}

	_, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if err != nil || !slices.Equal(docker.Calls, []string{"stop-container"}) {
		t.Errorf("Run() error = %v, calls %q; want a stop with no question", err, docker.Calls)
	}
}

func TestStop_AStoppedServiceIsNeverAskedAbout(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.State = ng.ContainerStopped
	docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}

	result, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if err != nil || len(result.Users) != 0 || len(docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v; want nothing asked or done", result, err)
	}
}

func TestStop_RefusesWhenAnotherNgHoldsTheService(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	locks := &servicetest.Locks{Held: "postgres-18"}
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, locks)}

	result, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if err != nil || !result.Failed() || result.Diagnostics[0].Reason != ng.ReasonAlreadyExists || !slices.Equal(locks.Waited, []bool{false}) {
		t.Errorf("Run() = %+v, %v, waited %v; want refused without waiting", result, err, locks.Waited)
	}
}

func TestStop_StopsARestartingContainer(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.State = ng.ContainerRestarting
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}

	_, err := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if err != nil || !slices.Equal(docker.Calls, []string{"stop-container"}) {
		t.Errorf("Run() error = %v, calls %q; want a stop", err, docker.Calls)
	}
}

func restarter(docker *servicetest.Docker, locks *servicetest.Locks, copies ...ng.ServiceCopy) service.Restart {
	start := starter(docker, locks, copies...)
	return service.Restart(start)
}

func TestRestart_StopsThenStartsUnderOneLock(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	locks := &servicetest.Locks{}

	result, err := restarter(docker, locks).Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18"})

	want := []string{"stop-container", "copy-script", "start-container"}
	if err != nil || result.Failed() || !slices.Equal(docker.Calls, want) {
		t.Errorf("Run() = %+v, %v, calls %q, want %q", result, err, docker.Calls, want)
	}
	if !slices.Equal(locks.Waited, []bool{false}) || locks.Released != 1 {
		t.Errorf("locks waited %v, released %d; want one take without waiting", locks.Waited, locks.Released)
	}
}

func TestRestart_NeverStopsAServiceItCannotStart(t *testing.T) {
	other := servicetest.Postgres()
	other.Where, other.Script = "./apps/web/.ng/services/postgres-18", []byte("#!/bin/sh\nexit 1\n")
	docker := servicetest.Running(servicetest.Postgres().Service)

	result, err := restarter(docker, &servicetest.Locks{}, servicetest.Postgres(), other).Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18", Yes: true})

	if err != nil || !result.Failed() || len(docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v, calls %q; want refused with nothing stopped", result, err, docker.Calls)
	}
}

func TestRestart_AsksAsStopDoes(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.Users = []ng.AgentContainer{servicetest.User("api-42")}

	_, err := restarter(docker, &servicetest.Locks{}).Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if !errors.Is(err, ng.ErrNoOneToAsk) || len(docker.Calls) != 0 {
		t.Errorf("Run() error = %v, calls %q; want ErrNoOneToAsk and nothing done", err, docker.Calls)
	}
}

func TestRestart_AppliesAChangedImageAndPullsBeforeStopping(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	changed := servicetest.Postgres()
	changed.Service.Image = "postgres:18.2-alpine"

	_, err := restarter(docker, &servicetest.Locks{}, changed).Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18"})

	want := []string{"stop-container", "remove-container", "create-volume /var/lib/postgresql", "create-container postgres:18.2-alpine", "copy-script", "start-container"}
	if err != nil || !slices.Equal(docker.Calls, want) || docker.Pulls != 1 {
		t.Errorf("Run() err %v, calls %q, pulls %d; want %q", err, docker.Calls, docker.Pulls, want)
	}
}

func TestStart_ARunningServiceThatNeverSaidReadyIsNotCalledRunning(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.NotReady = 1 << 30
	start := starter(docker, &servicetest.Locks{})
	start.Services.ReadyLimit = 20 * time.Millisecond

	result, err := start.Run(t.Context(), startInput())

	if err != nil || !result.Failed() || len(docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v, calls %q; want it failed with nothing changed", result, err, docker.Calls)
	}
}

func TestStart_AFailedStepEndsTheRunAndKeepsWhatWasDone(t *testing.T) {
	docker := &servicetest.Docker{Network: true, Declared: []string{"/data"}, FailOn: "copy-script"}

	result, err := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())

	want := []ng.ServiceAction{ng.ServiceCreateVolume, ng.ServiceCreateContainer}
	if err == nil || !slices.Equal(result.Actions, want) || docker.State != ng.ContainerStopped {
		t.Errorf("Run() = %+v, %v; want an error with %q done and the container kept", result, err, want)
	}
}

func TestStart_AContainersWordsReachTheErrorWithoutTheirControlCharacters(t *testing.T) {
	docker := &servicetest.Docker{Network: true, FailOn: "copy-script"}
	docker.FailWith = "copy-script failed: \x1b]52;c;x\a"

	_, err := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())

	if err == nil || strings.ContainsAny(err.Error(), "\x1b\a") {
		t.Errorf("Run() error = %q, want one with no control characters", err)
	}
}

func TestStart_WaitsForTheLockWhileStopAndRestartRefuseAtOnce(t *testing.T) {
	locks := &servicetest.Locks{Held: "postgres-18"}
	docker := servicetest.Running(servicetest.Postgres().Service)

	_, startErr := starter(docker, locks).Run(t.Context(), startInput())
	stopped, stopErr := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, locks)}.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})
	restarted, restartErr := restarter(docker, locks).Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if startErr != nil || stopErr != nil || restartErr != nil {
		t.Fatalf("errors %v, %v, %v", startErr, stopErr, restartErr)
	}
	if !slices.Equal(locks.Waited, []bool{true, false, false}) || !stopped.Failed() || !restarted.Failed() {
		t.Errorf("waited %v, stop %+v, restart %+v; want start to wait, the others refused", locks.Waited, stopped, restarted)
	}
}

func TestStop_AsksBeforeItTakesTheLock(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
	locks := &servicetest.Locks{}
	ask := &lockedAsker{locks: locks}

	_, err := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, locks)}.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18", Ask: ask})

	if err != nil || ask.takenWhenAsked != 0 || len(locks.Waited) != 1 {
		t.Errorf("Run() = %v; locks taken when asked %d, after %d; want asked before any lock", err, ask.takenWhenAsked, len(locks.Waited))
	}
}

type lockedAsker struct {
	locks          *servicetest.Locks
	takenWhenAsked int
}

func (a *lockedAsker) ConfirmStopService(context.Context, service.StopQuestion) (bool, error) {
	a.takenWhenAsked = len(a.locks.Waited)
	return true, nil
}

func TestStop_RefusesWhenAnAgentBeganToUseTheServiceWhileTheUserWasAsked(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
	ask := joinsWhileAsked{docker: docker}

	result, err := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18", Ask: ask})

	if err != nil || !result.Failed() || result.Diagnostics[0].Reason != ng.ReasonOutdated || len(docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v, calls %q; want it refused with nothing stopped", result, err, docker.Calls)
	}
}

// joinsWhileAsked says yes after another agent began to use the service.
type joinsWhileAsked struct{ docker *servicetest.Docker }

func (a joinsWhileAsked) ConfirmStopService(context.Context, service.StopQuestion) (bool, error) {
	a.docker.Users = append(a.docker.Users, servicetest.User("web-7"))
	return true, nil
}

func TestStart_WaitsOnWhileDockerRestartsTheService(t *testing.T) {
	docker := &servicetest.Docker{Network: true, States: []ng.ContainerState{ng.ContainerRestarting, ng.ContainerRestarting, ng.ContainerRunning}}

	result, err := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())

	if err != nil || result.Failed() || docker.Asks != 3 {
		t.Errorf("Run() = %+v, %v after %d asks; want it ready on the third", result, err, docker.Asks)
	}
}

func TestStop_WithNoOneToAskRefusesWhenAnAgentBeganToUseTheService(t *testing.T) {
	docker := &servicetest.Docker{Network: true, State: ng.ContainerStopped}
	locks := &servicetest.Locks{OnTake: func() {
		docker.State = ng.ContainerRunning
		docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
	}}

	_, err := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, locks)}.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if !errors.Is(err, ng.ErrNoOneToAsk) || len(docker.Calls) != 0 {
		t.Errorf("Run() error = %v, calls %q; want ng.ErrNoOneToAsk with nothing stopped", err, docker.Calls)
	}
}

func TestRestart_MakesADeadServiceAgain(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.State = ng.ContainerDead

	result, err := restarter(docker, &servicetest.Locks{}).Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18"})

	want := []string{"remove-container", "create-volume /var/lib/postgresql", "create-container postgres:18-alpine", "copy-script", "start-container"}
	if err != nil || result.Failed() || !slices.Equal(docker.Calls, want) {
		t.Errorf("Run() = %+v, %v, calls %q; want %q", result, err, docker.Calls, want)
	}
}

// checkout finds copies through fake, as ng finds them through the .ng files and their service.toml.
func checkout(fake servicetest.Checkout) service.Checkout {
	return service.Checkout{Tree: fake, Settings: fake, Git: fake}
}

const cliDir = servicetest.Dir + "/cli"

// twoRepos is a folder in no clone, with a clone of monorepo and one of cli below it that define postgres-18 differently.
func twoRepos() servicetest.Checkout {
	mono, cli := servicetest.Postgres(), servicetest.Postgres()
	mono.Where, cli.Where = "mono/.ng/services/postgres-18", "cli/.ng/services/postgres-18"
	cli.Service.Image = "postgres:18.2-alpine"
	return servicetest.Checkout{Outside: true, Copies: []ng.ServiceCopy{mono, cli}, Origins: map[string]string{
		servicetest.Dir + "/mono": servicetest.Monorepo().URL,
		cliDir:                    "git@github.com:northgain/cli.git",
	}}
}

func TestStart_ActsOnTheRepoNamedAmongTheCheckoutsBelow(t *testing.T) {
	for repo, image := range map[string]string{"northgain/monorepo": "postgres:18-alpine", "northgain/cli": "postgres:18.2-alpine"} {
		t.Run(repo, func(t *testing.T) {
			docker := &servicetest.Docker{Network: true}
			in := startInput()
			in.Repo = repo

			result, err := service.Start{Checkout: checkout(twoRepos()), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(), in)

			if err != nil || result.Failed() || result.Service.Repo.Path() != repo || docker.Calls[0] != "create-container "+image {
				t.Errorf("Run() = %+v, %v, calls %q; want %s's, made from %s", result, err, docker.Calls, repo, image)
			}
		})
	}
}

func TestStart_ANestedCloneOfAnotherRepoIsNoCopy(t *testing.T) {
	nested := servicetest.Postgres()
	nested.Where, nested.Service.Image = "cli/.ng/services/postgres-18", "postgres:18.2-alpine"
	fake := servicetest.Checkout{Copies: []ng.ServiceCopy{servicetest.Postgres(), nested}, Origins: map[string]string{cliDir: "https://github.com/northgain/cli"}}
	docker := &servicetest.Docker{Network: true}

	result, err := service.Start{Checkout: checkout(fake), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(), startInput())

	if err != nil || result.Failed() || docker.Calls[0] != "create-container postgres:18-alpine" {
		t.Errorf("Run() = %+v, %v, calls %q; want monorepo's copy alone", result, err, docker.Calls)
	}
}

func TestStart_RefusesARepoWithNoCheckoutHere(t *testing.T) {
	in := startInput()
	in.Repo = "northgain/web"
	docker := &servicetest.Docker{}

	result, err := service.Start{Checkout: checkout(twoRepos()), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(), in)

	if err != nil || !result.Failed() || result.Diagnostics[0].Reason != ng.ReasonNotFound || len(docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v; want it refused with nothing done", result, err)
	}
}

func TestStart_WarnsOfACloneGitCouldNotPlace(t *testing.T) {
	for repo, wantFailed := range map[string]bool{"northgain/monorepo": false, "northgain/cli": true} {
		t.Run(repo, func(t *testing.T) {
			fake := twoRepos()
			fake.GitErr = map[string]error{cliDir: errors.New("detected dubious ownership")}
			in := startInput()
			in.Repo = repo

			result, err := service.Start{Checkout: checkout(fake), Services: services(&servicetest.Docker{}, &servicetest.Locks{})}.Run(t.Context(), in)

			if err != nil || result.Failed() != wantFailed {
				t.Fatalf("Run() = %+v, %v, want failed %t", result, err, wantFailed)
			}
			if first := result.Diagnostics[0]; first.Severity != ng.SeverityWarning || !strings.Contains(first.Summary, "cli/") || first.Detail != "detected dubious ownership" {
				t.Errorf("first diagnostic = %+v, want a warning that names cli/ and says why", first)
			}
		})
	}
}

func TestStop_AsksAboutAndStopsTheNamedReposServiceAlone(t *testing.T) {
	cli := ng.Service{Repo: ngtest.Repo("https://github.com/northgain/cli"), Name: "postgres-18"}
	docker := servicetest.Running(servicetest.Postgres().Service)
	docker.Others = []ng.AgentContainer{servicetest.Held(cli)}
	docker.Users = []ng.AgentContainer{servicetest.User("api-42"), servicetest.UserOf(cli, "cli-7")}
	ask := &asker{answer: true}

	_, err := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(),
		service.StopInput{Dir: servicetest.Dir, Name: "postgres-18", Repo: "northgain/cli", Ask: ask})

	if err != nil || docker.State != ng.ContainerRunning || docker.Others[0].State != ng.ContainerStopped {
		t.Errorf("Run() = %v, monorepo's %q and cli's %q; want only cli's stopped", err, docker.State, docker.Others[0].State)
	}
	if len(ask.asked) != 1 || len(ask.asked[0].Users) != 1 || ask.asked[0].Users[0].Target != "cli-7" || !ask.asked[0].Service.Repo.Is(cli.Repo) {
		t.Errorf("asked %+v, want it asked about cli's one agent", ask.asked)
	}
}

func TestRestart_ActsOnTheRepoNamed(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)

	result, err := service.Restart{Checkout: checkout(twoRepos()), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(),
		service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18", Repo: "northgain/monorepo"})

	if err != nil || result.Failed() || !slices.Equal(docker.Calls, []string{"stop-container", "copy-script", "start-container"}) {
		t.Errorf("Run() = %+v, %v, calls %q; want monorepo's restarted", result, err, docker.Calls)
	}
}

func TestEachRun_OutsideARepoWithNoneNamedListsTheReposRunningIt(t *testing.T) {
	noOrigin := servicetest.Checkout{Origins: map[string]string{servicetest.Dir: "/srv/git/monorepo.git"}}
	for name, fake := range map[string]servicetest.Checkout{"in no clone": twoRepos(), "in a clone whose origin names no repo": noOrigin} {
		t.Run(name, func(t *testing.T) {
			docker := servicetest.Running(servicetest.Postgres().Service)
			s, folder := services(docker, &servicetest.Locks{}), checkout(fake)
			started, startErr := service.Start{Checkout: folder, Services: s}.Run(t.Context(), startInput())
			stopped, stopErr := service.Stop{Checkout: folder, Services: s}.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})
			restarted, restartErr := service.Restart{Checkout: folder, Services: s}.Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18"})

			if err := errors.Join(startErr, stopErr, restartErr); err != nil {
				t.Fatal(err)
			}
			for _, result := range []service.Result{started, stopped, restarted} {
				if !result.Failed() || result.Diagnostics[0].Detail != "it is running for: github.com/northgain/monorepo" || len(docker.Calls) != 0 {
					t.Errorf("Run() = %+v, calls %q; want it refused, listing monorepo", result, docker.Calls)
				}
			}
		})
	}
}

func TestStop_ActsOnTheRepoNamedFromAnyFolder(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	stop := service.Stop{Checkout: checkout(servicetest.Checkout{Outside: true}), Services: services(docker, &servicetest.Locks{})}

	mistyped, mistypedErr := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18", Repo: "northgain/monorep"})
	callsMistyped := slices.Clone(docker.Calls)
	named, namedErr := stop.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18", Repo: "northgain/monorepo"})

	if mistypedErr != nil || !mistyped.Failed() || len(callsMistyped) != 0 {
		t.Errorf("a repo with none: Run() = %+v, %v, calls %q; want it refused", mistyped, mistypedErr, callsMistyped)
	}
	if namedErr != nil || named.Failed() || !slices.Equal(docker.Calls, []string{"stop-container"}) {
		t.Errorf("Run() = %+v, %v, calls %q; want only a stop", named, namedErr, docker.Calls)
	}
}

func TestStop_AContainerOfTheNameThatIsAnotherServicesIsNoneOfThisOne(t *testing.T) {
	holder := ng.Service{Repo: ngtest.Repo("https://gitlab.com/northgain/monorepo"), Name: "postgres-18"}
	docker := servicetest.Running(holder)
	docker.Users = []ng.AgentContainer{servicetest.User("api-42")}
	ask := &asker{answer: true}

	result, err := service.Stop{Checkout: checkout(servicetest.Checkout{}), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18", Ask: ask})

	if err != nil || result.Failed() || result.Found || len(docker.Calls) != 0 || len(ask.asked) != 0 {
		t.Errorf("Run() = %+v, %v, calls %q, asked %d; want nothing found, asked or done", result, err, docker.Calls, len(ask.asked))
	}
}

func TestStartAndRestart_RefuseAContainerOfTheNameThatIsAnotherServices(t *testing.T) {
	docker := servicetest.Running(ng.Service{Repo: ngtest.Repo("https://gitlab.com/northgain/monorepo"), Name: "postgres-18"})
	ask := &asker{answer: true}

	started, startErr := starter(docker, &servicetest.Locks{}).Run(t.Context(), startInput())
	restarted, restartErr := service.Restart{Checkout: checkout(servicetest.Checkout{Copies: []ng.ServiceCopy{servicetest.Postgres()}}), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(), service.RestartInput{Dir: servicetest.Dir, Name: "postgres-18", Ask: ask})

	if startErr != nil || restartErr != nil || !started.Failed() || !restarted.Failed() || len(docker.Calls) != 0 || len(ask.asked) != 0 {
		t.Errorf("start %+v, %v, restart %+v, %v, calls %q, asked %d; want both refused before anything is asked or done", started, startErr, restarted, restartErr, docker.Calls, len(ask.asked))
	}
}

func TestStop_AFolderGitCannotReadSaysToNameTheRepo(t *testing.T) {
	docker := servicetest.Running(servicetest.Postgres().Service)
	fake := servicetest.Checkout{GitErr: map[string]error{servicetest.Dir: errors.New("detected dubious ownership")}}

	result, err := service.Stop{Checkout: checkout(fake), Services: services(docker, &servicetest.Locks{})}.Run(t.Context(), service.StopInput{Dir: servicetest.Dir, Name: "postgres-18"})

	if err != nil || !result.Failed() || !strings.Contains(result.Diagnostics[0].Detail, "dubious ownership") || !strings.Contains(result.Diagnostics[0].Fix, "--repo") {
		t.Errorf("Run() = %+v, %v; want it refused with git's words, saying to pass --repo", result, err)
	}
}
