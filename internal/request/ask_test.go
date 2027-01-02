package request

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// book is a store that holds one request, which an ng run takes and answers as a test says.
type book struct {
	workers []string
	request ng.HubRequest
	added   int
	heard   bool
	// starting is the worker a start is open for.
	starting string
	// run is what an ng run has done to the request once it is so old, and is nil when none runs.
	run func(age time.Duration, request *ng.HubRequest)
}

func (b *book) WorkersOf(context.Context, string) ([]string, error) { return b.workers, nil }

func (b *book) AddRequest(_ context.Context, request ng.HubRequest) (ng.HubRequest, error) {
	b.added++
	request.State = ng.RequestWaiting
	if b.request.Key == "" {
		b.request = request
	}
	return b.request, nil
}

func (b *book) Request(_ context.Context, key string) (ng.HubRequest, bool, error) {
	if b.run != nil {
		b.run(time.Since(b.request.MadeAt), &b.request)
	}
	return b.request, key == b.request.Key, nil
}

func (b *book) Starting(_ context.Context, _ ng.TokenHash, worker string) (bool, error) {
	return worker == b.starting, nil
}

func (b *book) WithdrawRequest(context.Context, string) (bool, error) {
	if b.request.State != ng.RequestWaiting {
		return false, nil
	}
	b.request.State = ng.RequestWithdrawn
	return true, nil
}

func (b *book) HearAnswer(context.Context, string) error {
	b.heard = true
	return nil
}

func lead() ng.HubAgent {
	return ng.HubAgent{Target: "lead", Role: ng.RoleOrchestrator, TokenHash: ng.HashToken(ng.NewSecret("lead-token"))}
}

// asking asks b in the test's bubble, and returns how long it took too.
func asking(t *testing.T, b *book, in AskInput) (ng.RequestAnswer, time.Duration, error) {
	t.Helper()
	in.Caller = lead()
	from := time.Now()                                                                                   //nolint:forbidigo // synctest gives it a clock of its own
	answer, err := Ask{Workers: b, Requests: b, Waiting: &Waiting{}, Now: time.Now}.Run(t.Context(), in) //nolint:forbidigo // synctest gives it a clock of its own
	return answer, time.Since(from), err
}

func TestAsk_WaitsForTheAnswerHoweverLongTheWorkTakes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &book{run: func(age time.Duration, r *ng.HubRequest) {
			switch {
			case age >= 51*time.Minute:
				r.State, r.Answer = ng.RequestAnswered, ng.RequestAnswer{Said: "Started worker scratch."}.Encode()
			case age >= time.Minute:
				r.State = ng.RequestTaken
			}
		}}

		answer, took, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestStart, Details: ng.StartDetails{Instruction: "Fix it."}})

		if err != nil || answer.Said != "Started worker scratch." || took < 51*time.Minute || !b.heard {
			t.Errorf("Run() = %+v, %v after %s, heard %t, want the answer once it came, and recorded as heard", answer, err, took, b.heard)
		}
		if got := b.request; got.Orchestrator != "lead" || got.OrchestratorToken != lead().TokenHash || !ng.IsRequestKey(got.Key) || got.Details != `{"instruction":"Fix it."}` {
			t.Errorf("it kept %+v, want who asked, a key and the choices", got)
		}
	})
}

func TestAsk_WithdrawsARequestNoRunTakes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &book{}

		answer, took, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestStart})

		if err != nil || !ng.Stopped(answer.Problems) || b.request.State != ng.RequestWithdrawn || took < ng.UntakenFor || took > ng.UntakenFor+time.Second {
			t.Errorf("Run() = %+v, %v after %s with the request %s, want it withdrawn after %s", answer, err, took, b.request.State, ng.UntakenFor)
		}
	})
}

func TestAsk_EndsItsWaitAndNotTheRequest(t *testing.T) {
	stopped := make(chan struct{})
	close(stopped)
	for name, stopping := range map[string]chan struct{}{"when the hub stops": stopped, "before the harness gives up": nil} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := &book{run: func(_ time.Duration, r *ng.HubRequest) { r.State = ng.RequestTaken }}

				_, took, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestStart, Stopping: stopping})

				if !errors.Is(err, ng.ErrStillAsked) || took >= ng.MostHubCall || b.request.State == ng.RequestWithdrawn {
					t.Errorf("Run() = %v after %s with the request %s, want %v and the request left", err, took, b.request.State, ng.ErrStillAsked)
				}
			})
		})
	}
}

func TestAsk_AStopWaitsItsTurnAfterAStartThatIsNotDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &book{starting: "scratch", run: func(_ time.Duration, r *ng.HubRequest) {
			r.State, r.Answer = ng.RequestAnswered, ng.RequestAnswer{Said: "Stopped worker scratch."}.Encode()
		}}

		answer, _, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestStop})

		if err != nil || answer.Said != "Stopped worker scratch." {
			t.Errorf("Run() = %+v, %v, want it asked for and answered", answer, err)
		}
	})
}

func TestAsk_SaysThatAnAnswerFromBeforeTheCallMayBeOld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &book{request: ng.HubRequest{Key: newKey(), State: ng.RequestAnswered, Answer: ng.RequestAnswer{Said: "Started worker scratch."}.Encode()}}

		answer, _, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestStart})

		if err != nil || answer.Said != "Started worker scratch." || len(answer.Problems) != 1 || ng.Stopped(answer.Problems) {
			t.Errorf("Run() = %+v, %v, want the answer with one warning", answer, err)
		}
	})
}

func TestAsk_LimitsHowManyCallsOfOneOrchestratorWaitReadsApartFromTheRest(t *testing.T) {
	for _, tt := range []struct{ action, other ng.RequestAction }{{ng.RequestStart, ng.RequestLogs}, {ng.RequestLogs, ng.RequestStart}} {
		t.Run(string(tt.action), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := &book{workers: []string{"scratch"}, run: func(_ time.Duration, r *ng.HubRequest) { r.State = ng.RequestTaken }}
				ask := Ask{Workers: b, Requests: b, Waiting: &Waiting{}, Now: time.Now} //nolint:forbidigo // synctest gives it a clock of its own
				in, other := AskInput{Caller: lead(), Worker: "scratch", Action: tt.action}, AskInput{Caller: lead(), Worker: "scratch", Action: tt.other}
				for range tt.action.MostOpen() {
					if !ask.Waiting.add(in.Caller.Target, tt.action) {
						t.Fatal("a call within the limit was refused")
					}
				}

				_, err := ask.Run(t.Context(), in)
				_, besides := ask.Run(t.Context(), other)
				ask.Waiting.done(in.Caller.Target, tt.action)
				_, after := ask.Run(t.Context(), in)

				if !errors.Is(err, ng.ErrTooManyWaiting) || !errors.Is(besides, ng.ErrStillAsked) || !errors.Is(after, ng.ErrStillAsked) {
					t.Errorf("Run() = %v, %v for a %s, and %v once another ended; want only the first refused", err, besides, tt.other, after)
				}
			})
		})
	}
}

func TestAsk_RefusesBeforeItAsks(t *testing.T) {
	tests := []struct {
		name string
		in   AskInput
	}{
		{name: "a stop of an agent that is not its worker", in: AskInput{Worker: "others", Action: ng.RequestStop}},
		{name: "a restart of one that is not", in: AskInput{Worker: "others", Action: ng.RequestRestart}},
		{name: "a log of one that is not", in: AskInput{Worker: "others", Action: ng.RequestLogs}},
		{name: "the changes of one that is still starting", in: AskInput{Worker: "starting", Action: ng.RequestDiff}},
		{name: "a log before a place no page gave", in: AskInput{Worker: "scratch", Action: ng.RequestLogs, Before: "--rm"}},
		{name: "a name no agent may have", in: AskInput{Worker: "--rm", Action: ng.RequestStart}},
		{name: "a choice ng cannot use", in: AskInput{Worker: "scratch", Action: ng.RequestStart, Details: ng.StartDetails{Model: "--print"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := &book{workers: []string{"scratch"}, starting: "starting"}

			answer, _, err := asking(t, b, tt.in)

			if err != nil || !ng.Stopped(answer.Problems) || b.added != 0 {
				t.Errorf("Run() = %+v, %v after %d requests, want it refused with none", answer, err, b.added)
			}
		})
	}
}

func TestAsk_ARemovalKeepsWhatItDiscardsAndIsAskedOfTheMacWhateverTheHubKnows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &book{run: func(_ time.Duration, r *ng.HubRequest) {
			r.State, r.Answer = ng.RequestAnswered, ng.RequestAnswer{Said: "Removed worker scratch."}.Encode()
		}}

		answer, _, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestRemove, Discard: "0123456789abcdef"})
		refused, _, refusedErr := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestRemove, Discard: "true"})

		if err != nil || answer.Said != "Removed worker scratch." || b.request.Details != `{"discard":"0123456789abcdef"}` {
			t.Errorf("Run() = %+v, %v keeping %+v, want it asked for, with what it discards", answer, err, b.request)
		}
		if refusedErr != nil || !ng.Stopped(refused.Problems) || b.added != 1 {
			t.Errorf("a discard of no ID = %+v, %v after %d requests, want it refused and not kept", refused, refusedErr, b.added)
		}
	})
}

func TestAsk_ARequestThatWaitsForTheUserEndsTheCallAndStays(t *testing.T) {
	for name, tt := range map[string]struct {
		approval ng.ApprovalState
		says     string
	}{"asked about": {ng.ApprovalWaiting, "say yes"}, "approved and under way": {ng.ApprovalGiven, "said yes"}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := &book{run: func(age time.Duration, r *ng.HubRequest) {
					if r.State = ng.RequestTaken; age >= 2*time.Second {
						r.Approval = tt.approval
					}
				}}

				answer, took, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestStart})

				if err != nil || !ng.Stopped(answer.Problems) || answer.Problems[0].Reason != ng.ReasonWaitsForUser || !strings.Contains(answer.Problems[0].Summary, tt.says) {
					t.Errorf("Run() = %+v, %v, want it to say that the user has to %q", answer, err, tt.says)
				}
				if took > 3*time.Second || b.request.State != ng.RequestTaken || b.heard {
					t.Errorf("it took %s, leaving the request %s and heard: %t; want it ended at once and the request open", took, b.request.State, b.heard)
				}
			})
		})
	}
}

func TestAsk_ANoIsToldToACallMadeAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &book{request: ng.HubRequest{Key: newKey(), State: ng.RequestAnswered, Approval: ng.ApprovalWaiting, Answer: ng.Declined().Encode()}}

		answer, _, err := asking(t, b, AskInput{Worker: "scratch", Action: ng.RequestStart})

		if err != nil || !ng.Stopped(answer.Problems) || answer.Problems[0].Reason != ng.ReasonDeclined {
			t.Errorf("Run() = %+v, %v, want the user's no", answer, err)
		}
	})
}
