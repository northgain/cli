package runner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

var errHubDown = errors.New("no such container: ng-hub")

// onlySettings reads approve_requests as the test sets it, or fails.
type onlySettings struct {
	approve bool
	err     error
}

func (s *onlySettings) Agents(context.Context) (ng.AgentSettings, error) {
	return ng.AgentSettings{ApproveRequests: s.approve}, s.err
}

// openKeys is the key of each request with no answer. h.mu is held.
func (h *hub) openKeys() []string {
	var keys []string
	for _, r := range h.requests {
		if r.State != ng.RequestAnswered {
			keys = append(keys, r.Key)
		}
	}
	return keys
}

// errHangs has a take wait until it is given up.
var errHangs = errors.New("docker hangs")

// TakeRequest has the workers' hub hold a request that needs the user's yes, unless they gave it.
func (h *hub) TakeRequest(ctx context.Context, _ ng.Hub, key string, needsYes bool) (ng.HubRequest, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.takes) > 0 {
		failure := h.takes[0]
		h.takes = h.takes[1:]
		if errors.Is(failure, errHangs) {
			h.mu.Unlock()
			<-ctx.Done()
			h.mu.Lock()
		}
		return ng.HubRequest{}, failure
	}
	at := slices.IndexFunc(h.requests, func(r ng.HubRequest) bool { return r.Key == key && r.State != ng.RequestAnswered })
	if at < 0 || h.down {
		return ng.HubRequest{}, errHubDown
	}
	h.requests[at].State = ng.RequestTaken
	if needsYes && h.standing != nil && h.standing.Approval == "" && !h.requests[at].Action.Reads() {
		h.standing.Approval = ng.ApprovalWaiting
	}
	return h.requests[at], nil
}

func (h *hub) AnswerRequest(_ context.Context, _ ng.Hub, key string, answer ng.RequestAnswer) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.down {
		return errHubDown
	}
	at := slices.IndexFunc(h.requests, func(r ng.HubRequest) bool { return r.Key == key })
	h.requests[at].State = ng.RequestAnswered
	h.answers = append(h.answers, answer)
	h.tell()
	return nil
}

// ask has lead request each action of scratch, in order.
func (h *hub) ask(actions ...ng.RequestAction) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, action := range actions {
		request := agenttest.Asked(action)
		request.Key = request.Key[:31] + string("0123456789abcdef"[len(h.requests)])
		h.requests = append(h.requests, request)
	}
	h.tell()
}

// setDown has the hub's commands fail, or answer again.
func (h *hub) setDown(down bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.down = down
}

func (h *hub) said() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var said []string
	for _, answer := range h.answers {
		if ng.Stopped(answer.Problems) {
			said = append(said, answer.Problems[len(answer.Problems)-1].Summary)
			continue
		}
		said = append(said, answer.Said)
	}
	return said
}

// onWorkers gives the runner the use cases of requests, over the Docker that holds the workers.
func onWorkers(r Runner, workers *agenttest.Docker) Runner {
	tracker, hubs, locks, stops := agenttest.TicketTracker(), agenttest.HubUp(agenttest.Hub()), &agenttest.Locks{}, &agenttest.UserStops{}
	r.Start = agent.Start{
		Settings: agenttest.AddedSettings(), Kinds: agenttest.Kinds{"worker": {Prompt: "You are a worker.\n"}}, Keychain: agenttest.Keychain{"fake.acme": "tok-s3cret"}, Locks: locks,
		Base: agenttest.Base(), Images: workers, Docker: workers, Containers: workers, Sandbox: workers, Status: workers, Requests: workers, Secrets: workers,
		Reservations: locks, UserStops: stops,
		Harnesses: []ng.Harness{ngtest.Harness{}},
		Tickets:   agent.Tickets{Mirrors: agent.Mirrors{Git: tracker, Locks: tracker, Dir: agenttest.MirrorsDir}, Files: tracker, Trackers: tracker, Seeds: tracker, Tokens: &agenttest.Tokens{}},
		Apps:      agenttest.Apps{},
		Hubs:      agent.Hubs{Hub: agenttest.Hub(), Locks: hubs, Images: hubs, Containers: hubs, Store: hubs, Networks: workers, Members: workers},
		HubTokens: agenttest.HubTokens{},
		Poll:      time.Millisecond,
	}
	r.Stop = agent.Stop{Locks: locks, Containers: workers, Requests: workers, Hub: agenttest.Hub(), UserStops: stops, Now: agenttest.StoppedAt}
	reading := agent.Reading{
		Containers: workers, Readers: workers, Cleanup: workers, Inspector: workers, Requests: workers, Hub: agenttest.Hub(), Harnesses: r.Start.Harnesses,
		Now: time.Now, //nolint:forbidigo // synctest gives it a clock of its own
	}
	r.Remove = agent.Remove{Locks: locks, Hubs: r.Start.Hubs, Requests: workers, UserStops: stops, Reading: reading}
	r.Logs, r.Diff = agent.Logs{Reading: reading, Screens: workers}, agent.Diff{Reading: reading}
	r.Children = agent.Children{Containers: workers, Settings: r.Start.Settings, Tickets: r.Start.Tickets, Requests: workers, Hub: agenttest.Hub()}
	r.Workers = agent.Workers{
		List: agent.List{Containers: workers}, Heads: workers, Secrets: workers, Settings: r.Start.Settings, Starts: locks, Requests: workers, Hub: agenttest.Hub(), Harnesses: r.Start.Harnesses,
	}
	return r
}

// noWorkers is a Docker with no agent on a hub that knows lead.
func noWorkers() *agenttest.Docker {
	return &agenttest.Docker{Standing: ng.RequestStanding{Stands: true}}
}

// carrying starts a runner over h and workers, and returns what ends it, as the test's end does.
func carrying(t *testing.T, h *hub, workers *agenttest.Docker) (stop func()) {
	t.Helper()
	return carryingOver(t, h, workers, &agenttest.ChangingDocker{})
}

// carryingOver is carrying with the Docker that lists the hub, for a test that takes the hub away.
func carryingOver(t *testing.T, h *hub, workers *agenttest.Docker, docker *agenttest.ChangingDocker) (stop func()) {
	t.Helper()
	show(docker, ng.AgentWaiting, ng.HealthHealthy)
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- onWorkers(runnerOf(h, docker), workers).Run(ctx, func() {}) }()
	stop = func() {
		cancel()
		synctest.Wait()
	}
	t.Cleanup(func() {
		if err := <-ended; err != nil {
			t.Errorf("Run() = %v, want no error once it is stopped", err)
		}
	})
	wait(t, time.Second)
	return stop
}

func newHub() *hub {
	return &hub{Terminal: &agenttest.Terminal{}, changed: make(chan struct{}), stopped: make(chan struct{})}
}

func times(calls []string, call string) int {
	count := 0
	for _, c := range calls {
		if c == call {
			count++
		}
	}
	return count
}

func TestRunner_CarriesOutEachRequestInOrderAndAnswersItOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		carrying(t, h, workers)

		h.ask(ng.RequestStart, ng.RequestRestart, ng.RequestStop)
		wait(t, 10*time.Second)

		want := []string{"Started worker scratch.", "Restarted worker scratch.", "Stopped worker scratch."}
		if got := h.said(); !slices.Equal(got, want) {
			t.Errorf("answered %q, want %q", got, want)
		}
		if made, booted := times(workers.Calls, "create ng-scratch"), times(workers.Calls, "boot ng-scratch"); made != 1 || booted != 2 {
			t.Errorf("it made %d workers and booted them %d times, want 1 and 2: %q", made, booted, workers.Calls)
		}
	})
}

func TestRunner_ARunThatDiedMidRequestIsFinishedByTheNextAndMakesOneWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		workers.Harness = agenttest.HangsUnready
		stop := carrying(t, h, workers)
		h.ask(ng.RequestStart)
		wait(t, time.Second)

		stop()
		between := h.said()
		workers.Harness = agenttest.BecomesReady
		carrying(t, h, workers)
		wait(t, 10*time.Second)

		if got := h.said(); len(between) != 0 || !slices.Equal(got, []string{"Started worker scratch."}) || workers.Container != ng.ContainerRunning {
			t.Errorf("answered %q, then %q, with the worker %q; want one answer, by the second runner", between, got, workers.Container)
		}
	})
}

func TestRunner_AHubThatDropsDuringAStartIsAnsweredOnceItIsBackAndTheWorkIsNotDoneAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		workers.OnCall = func(call string) {
			if call == "boot ng-scratch" {
				h.setDown(true)
			}
		}
		carrying(t, h, workers)
		h.ask(ng.RequestStart)
		wait(t, 20*time.Second)
		down := h.said()

		h.setDown(false)
		wait(t, 10*time.Second)

		if got := h.said(); len(down) != 0 || !slices.Equal(got, []string{"Started worker scratch."}) {
			t.Errorf("answered %q while down and %q after, want one answer once back", down, got)
		}
		if booted := times(workers.Calls, "begin-request"); booted != 1 {
			t.Errorf("it was carried out %d times, want once: %q", booted, workers.Calls)
		}
	})
}

func TestRunner_AHubThatDropsBeforeTheWorkerIsLinkedHasItsStartFinishedLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		failed := false
		workers.OnCall = func(call string) {
			workers.LinkErr = nil
			if call == "link-worker" && !failed {
				failed, workers.LinkErr = true, errHubDown
			}
		}
		carrying(t, h, workers)

		h.ask(ng.RequestStart)
		wait(t, 20*time.Second)

		if got := h.said(); !failed || !slices.Equal(got, []string{"Started worker scratch."}) || times(workers.Calls, "create ng-scratch") != 1 {
			t.Errorf("answered %q after %q, want one worker made and started", got, workers.Calls)
		}
	})
}

func TestRunner_ARequestTheHubDidNotGiveYetIsNotOvertaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		h.takes = []error{errHubDown}
		carrying(t, h, workers)

		h.ask(ng.RequestStart, ng.RequestStop)
		wait(t, 20*time.Second)

		if got, want := h.said(), []string{"Started worker scratch.", "Stopped worker scratch."}; !slices.Equal(got, want) {
			t.Errorf("answered %q, want %q", got, want)
		}
	})
}

func TestRunner_ACommandOfTheHubThatHangsIsGivenUpAndTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		h.takes = []error{errHangs}
		carrying(t, h, workers)

		h.ask(ng.RequestStart)
		wait(t, mostTelling+20*time.Second)

		if got, want := h.said(), []string{"Started worker scratch."}; !slices.Equal(got, want) {
			t.Errorf("answered %q, want %q", got, want)
		}
	})
}

func TestRunner_AFailureOnTheMacIsLoggedThereAndNotToldToTheOrchestrator(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), noWorkers()
		workers.BuildErr = errors.New("/Users/dev/secret-place: no space left")
		carrying(t, h, workers)

		h.ask(ng.RequestStart)
		wait(t, 10*time.Second)

		if got := h.said(); len(got) != 1 || strings.Contains(got[0], "secret-place") || !strings.Contains(h.log.String(), "secret-place") {
			t.Errorf("answered %q and logged %q, want the cause only in the log", got, h.log.String())
		}
	})
}

func TestRunner_ARemovalIsToldWhatItLosesThenDiscardsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, workers := newHub(), agenttest.LeadsWorker()
		worker := agenttest.Joined(agenttest.Scratch())
		worker.Repos = []ng.Repo{ngtest.Repo("https://github.com/northgain/api")}
		workers.Labels = worker.Labels()
		workers.Printed = map[string]string{worker.Clones()[0].Dir: agenttest.LostArchive(map[string]string{"commits": "def5678 fix the login\x00"})}
		carrying(t, h, workers)

		h.ask(ng.RequestRemove)
		wait(t, 10*time.Second)
		told := h.answers[0]
		stands := workers.Container
		h.mu.Lock()
		again := agenttest.Asked(ng.RequestRemove)
		again.Key, again.Details = strings.Repeat("f", 32), ng.RemoveDetails{Discard: told.Lost.ID}.Encode()
		h.requests = append(h.requests, again)
		h.tell()
		h.mu.Unlock()
		wait(t, 10*time.Second)

		if !ng.Stopped(told.Problems) || stands != ng.ContainerRunning {
			t.Errorf("the first answer is %+v leaving it %q, want it refused and nothing changed", told, stands)
		}
		if got := h.answers[1]; got.Said != "Removed worker scratch and revoked its token for the hub." || got.Lost == nil || got.Lost.ID != told.Lost.ID || workers.Container != ng.ContainerMissing {
			t.Errorf("the second answer is %+v leaving it %q, want it removed, saying what was lost", got, workers.Container)
		}
	})
}
