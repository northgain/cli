package docker

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

const requestKey = "0123456789abcdef0123456789abcdef"

func inHubRequest(flags []string, args ...string) []string {
	return slices.Concat([]string{"docker", "container", "exec"}, flags, []string{"ng-hub", "/ng", "hub", "request"}, args, []string{"--store", "/data/hub.db"})
}

func TestTakeRequest_ReadsARequestAndRefusesOneNgCannotUse(t *testing.T) {
	hash := ng.HashToken(ng.NewSecret("a token"))
	request := func(key, worker string) string {
		return `{"key":"` + key + `","orchestrator":"lead","orchestrator_token":"` + hash.String() + `","worker":"` + worker + `","action":"start","details":"{}","made_at":"2027-01-01T09:00:00Z","state":"taken"}`
	}
	tests := []struct {
		name    string
		printed string
		wantErr bool
		// needsYes is whether the user has to say yes, which the flags say.
		needsYes bool
		flags    []string
	}{
		{name: "a request", printed: request(requestKey, "scratch")},
		{name: "a request the user has to say yes to", printed: request(requestKey, "scratch"), needsYes: true, flags: []string{"--needs-yes"}},
		{name: "another request", printed: request("f"+requestKey[1:], "scratch"), wantErr: true},
		{name: "a worker no agent may be named", printed: request(requestKey, "../x"), wantErr: true},
		{name: "not JSON", printed: "hello", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.printed}, nil)}

			got, err := New(runner).TakeRequest(t.Context(), testHub(), requestKey, tt.needsYes)

			if (err != nil) != tt.wantErr || !tt.wantErr && (got.Worker != "scratch" || got.OrchestratorToken != hash) {
				t.Errorf("TakeRequest() = %+v, %v, want an error: %t", got, err, tt.wantErr)
			}
			if want := inHubRequest(nil, append([]string{"take", requestKey}, tt.flags...)...); !slices.Equal(runner.Last().Command(), want) {
				t.Errorf("ran %q, want %q", runner.Last().Command(), want)
			}
		})
	}
}

func TestShowRequest_GivesWhatTheUserReadsOnTheInputAlone(t *testing.T) {
	runner := &commandtest.Runner{}

	err := New(runner).ShowRequest(t.Context(), testHub(), requestKey, ng.ApprovalDetails{Running: true, Harness: "fake"})

	call := runner.Last()
	if want := inHubRequest([]string{"--interactive"}, "show", requestKey); err != nil || !slices.Equal(call.Command(), want) || !strings.Contains(call.Options.Input, `"harness":"fake"`) {
		t.Errorf("ShowRequest() = %v running %q with %q, want %q with the details on its input", err, call.Command(), call.Options.Input, want)
	}
}

func TestHubApprovals_ReadsThemWholeAndRefusesOneNgCannotUse(t *testing.T) {
	waits := func(key, shown string) string {
		return `{"key":"` + key + `","orchestrator":"lead","orchestrator_token":"` + ng.HashToken(ng.NewSecret("a token")).String() + `","worker":"scratch","action":"stop","made_at":"2027-01-01T09:00:00Z","state":"taken","approval":"waiting","shown":"` + shown + `"}`
	}
	for name, tt := range map[string]struct {
		printed string
		want    int
		wantErr bool
	}{
		"none":                      {printed: `[]`},
		"one":                       {printed: `[` + waits(requestKey, "{}") + `]`, want: 1},
		"a key that is an option":   {printed: `[` + waits("--store", "{}") + `]`, wantErr: true},
		"what the user cannot read": {printed: `[` + waits(requestKey, "hello") + `]`, wantErr: true},
		"not JSON":                  {printed: "hello", wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.printed}, nil)}

			got, err := New(runner).HubApprovals(t.Context(), testHub())

			if (err != nil) != tt.wantErr || len(got) != tt.want {
				t.Errorf("HubApprovals() = %+v, %v, want %d and an error: %t", got, err, tt.want, tt.wantErr)
			}
			if call := runner.Last(); !slices.Equal(call.Command(), inHubRequest(nil, "waiting")) || !call.Options.KeepAll {
				t.Errorf("ran %q keeping all it prints: %t, want it whole", call.Command(), call.Options.KeepAll)
			}
		})
	}
}

func TestDecideRequest_SaysWhichAnswerAndWhetherItWasKept(t *testing.T) {
	for allow, want := range map[bool][]string{true: inHubRequest(nil, "decide", requestKey, "--yes=true"), false: inHubRequest(nil, "decide", requestKey, "--yes=false")} {
		runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `{"decided":true}`}, nil)}

		kept, err := New(runner).DecideRequest(t.Context(), testHub(), requestKey, allow)

		if err != nil || !kept || !slices.Equal(runner.Last().Command(), want) {
			t.Errorf("DecideRequest() = %t, %v running %q, want %q", kept, err, runner.Last().Command(), want)
		}
	}
}

func TestBeginRequest_GivesWhenTheWorkerLastRan(t *testing.T) {
	ran := time.Date(2027, 1, 1, 9, 0, 0, 123456789, time.UTC)
	for name, tt := range map[string]struct {
		lastRun time.Time
		want    []string
	}{
		"a worker that ran":       {ran, inHubRequest(nil, "begin", requestKey, "--last-run", "2027-01-01T09:00:00.123456789Z", "--running")},
		"a worker that never ran": {time.Time{}, inHubRequest(nil, "begin", requestKey)},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `{"last_run":"2027-01-01T09:00:00.123456789Z","stands":true,"owner":"lead","worker_token":"` + ng.TokenHash{}.String() + `"}`}, nil)}

			got, err := New(runner).BeginRequest(t.Context(), testHub(), requestKey, ng.WorkerRun{Started: tt.lastRun, Running: !tt.lastRun.IsZero()})

			if want := (ng.RequestStanding{LastRun: ran, Stands: true, Owner: "lead"}); err != nil || got != want {
				t.Errorf("BeginRequest() = %+v, %v, want %+v", got, err, want)
			}
			if !slices.Equal(runner.Last().Command(), tt.want) {
				t.Errorf("ran %q, want %q", runner.Last().Command(), tt.want)
			}
		})
	}
}

func TestLinkWorker_TellsARefusalFromAHubThatDidNotAnswer(t *testing.T) {
	hash := ng.HashToken(ng.NewSecret("a token"))
	down := errors.New("the hub is down")
	for name, tt := range map[string]struct {
		printed string
		err     error
		want    bool
	}{
		"linked":    {printed: `{"linked":true}`, want: true},
		"refused":   {printed: `{"linked":false}`},
		"no answer": {err: down},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.printed}, tt.err)}

			got, err := New(runner).LinkWorker(t.Context(), testHub(), requestKey, hash)

			if got != tt.want || !errors.Is(err, tt.err) {
				t.Errorf("LinkWorker() = %t, %v, want %t, %v", got, err, tt.want, tt.err)
			}
			if want := inHubRequest(nil, "link", requestKey, "--token-hash", hash.String()); !slices.Equal(runner.Last().Command(), want) {
				t.Errorf("ran %q, want %q", runner.Last().Command(), want)
			}
		})
	}
}

func TestAnswerRequest_GivesTheAnswerOnTheInputAlone(t *testing.T) {
	runner := &commandtest.Runner{}

	err := New(runner).AnswerRequest(t.Context(), testHub(), requestKey, ng.RequestAnswer{Said: "Started scratch."})

	call := runner.Last()
	if want := inHubRequest([]string{"--interactive"}, "answer", requestKey); err != nil || !slices.Equal(call.Command(), want) || call.Options.Input != `{"said":"Started scratch."}` {
		t.Errorf("AnswerRequest() = %v running %q with %q, want %q with the answer on its input", err, call.Command(), call.Options.Input, want)
	}
}
