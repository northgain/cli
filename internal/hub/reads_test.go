package hub

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/ng"
)

// reading calls tool as an orchestrator, hands what it asked for to answer in place of an ng run, and returns what the tool gave.
func reading(t *testing.T, hub testHub, tool string, arguments map[string]any, answer func(ng.HubRequest) ng.RequestAnswer) *mcp.CallToolResult {
	t.Helper()
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	answered := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
		if err != nil {
			t.Error(err)
		}
		answered <- result
	}()
	key := waitForRequest(t, hub.store)
	asked, found, err := hub.store.TakeRequest(t.Context(), key, false, calledAt())
	if err != nil || !found {
		t.Fatalf("TakeRequest = %t, %v, want it taken", found, err)
	}
	if _, err := hub.store.AnswerRequest(t.Context(), key, answer(asked).Encode(), calledAt()); err != nil {
		t.Fatal(err)
	}
	return <-answered
}

func TestHub_AnothersWorkerIsReadByNoToolAndRefusedLikeOneThatDoesNotExist(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	for _, tool := range []string{"ng_logs", "ng_diff"} {
		others := structured[refusal](t, call(t, session, tool, map[string]any{"worker": otherWorker}))
		missing := structured[refusal](t, call(t, session, tool, map[string]any{"worker": "999"}))

		if len(others.Problems) != 1 || others.Problems[0].Severity != ng.SeverityError {
			t.Fatalf("%s of another's worker = %+v, want it refused", tool, others)
		}
		for i := range missing.Problems {
			missing.Problems[i].Summary = strings.ReplaceAll(missing.Problems[i].Summary, "999", otherWorker)
		}
		if !reflect.DeepEqual(others, missing) {
			t.Errorf("%s of another's worker = %+v, and of none %+v; want the same words", tool, others, missing)
		}
	}

	named := call(t, session, "ng_workers", map[string]any{"worker": otherWorker})

	if !named.IsError {
		t.Errorf("ng_workers of another's worker = %+v, want it refused, since it takes no name", named)
	}
	if calls := audited(t, hub.store); slices.ContainsFunc(calls, func(c ng.AuditedCall) bool { return c.Output == "" }) {
		t.Errorf("the audit holds %+v, want each refusal", calls)
	}
}

type refusal struct {
	Problems []problem `json:"problems"`
}

func saidOf(texts ...string) []ng.LogEntry {
	var turns []ng.Turn
	for i, text := range texts {
		turns = append(turns, ng.Turn{ID: strconv.Itoa(i), Words: &ng.Words{Speaker: ng.SpeakerAgent, Text: text}})
	}
	return ng.LogEntries(turns, nil)
}

func TestHub_ASecondPageOfALogCarriesOnWhereTheFirstEndedWhileTheWorkerWorks(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	var texts []string
	for i := range 40 {
		texts = append(texts, strconv.Itoa(i)+strings.Repeat(" word", 300))
	}
	page := func(before string) logView {
		return structured[logView](t, reading(t, hub, "ng_logs", map[string]any{"worker": worker, "before": before}, func(asked ng.HubRequest) ng.RequestAnswer {
			details, refused := asked.LogDetails()
			if refused != nil || asked.Worker != worker || asked.Orchestrator != splitEpic {
				t.Fatalf("it asked for %+v, %+v, want the log of its worker", asked, refused)
			}
			log, refused := ng.LogRead{Entries: saidOf(texts...)}.Page(details.Before)
			if refused != nil {
				t.Fatalf("the page before %q was refused: %+v", details.Before, refused)
			}
			return ng.RequestAnswer{Log: &log}
		}))
	}

	first := page("")
	texts = append(texts, "40 said since the first page")
	second := page(first.Older)

	var got []string
	for _, e := range slices.Concat(first.Entries, second.Entries) {
		number, _, _ := strings.Cut(e.Text, " ")
		got = append(got, number)
	}
	var want []string
	for i := range got {
		want = append(want, strconv.Itoa(39-i))
	}
	if len(first.Entries) == 0 || len(second.Entries) == 0 || !slices.Equal(got, want) {
		t.Errorf("the two pages gave %v, want each once, newest first from 39", got)
	}
	if first.Notice != workerNotice || second.Notice != workerNotice {
		t.Errorf("the pages are marked %q and %q, want the worker's output", first.Notice, second.Notice)
	}
}

func TestHub_ALogGivesItsScreenItsToolsAndWhatWasLeftOut(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	page := ng.LogPage{Screen: []string{"Tea or co"}, ScreenCut: true, LeftOut: 7, Entries: []ng.LogEntry{{Cut: true, Tool: &ng.ToolShown{Name: "Bash", Input: "ls", Output: []string{"a"}, LinesLeft: 3}}}}

	got := structured[logView](t, reading(t, hub, "ng_logs", map[string]any{"worker": worker}, func(ng.HubRequest) ng.RequestAnswer { return ng.RequestAnswer{Log: &page} }))

	want := logView{Notice: workerNotice, Screen: page.Screen, ScreenCut: true, LeftOut: 7, Entries: []entryView{{Tool: "Bash", Input: "ls", Output: []string{"a"}, LinesLeft: 3, Cut: true}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ng_logs gave %+v, want %+v", got, want)
	}
}

func TestHub_WorkersAndTheirChangesAreGivenWithWhoseWordsTheyAre(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	room := 0
	team := ng.TeamShown{MayStart: &room, Workers: []ng.WorkerShown{{
		Worker: worker, State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea or coffee?", Ticket: "ng-301",
		Repos: []ng.WorkerRepo{{Repo: "github.com/northgain/cli", CloneHead: ng.CloneHead{Branch: "301-tea"}}},
	}}}
	changes := ng.ChangesOf([]ng.RepoDiff{{Repo: ng.Repo{Name: "github.com/northgain/cli"}, Default: "main", Commits: ng.DiffPart{Text: "+tea", Cut: true}, Untracked: ng.CloneList{Names: []string{"cup.go"}}}})

	workers := structured[workersView](t, reading(t, hub, "ng_workers", nil, func(asked ng.HubRequest) ng.RequestAnswer {
		if asked.Worker != splitEpic {
			t.Errorf("it asked about %s, want the caller itself", asked.Worker)
		}
		return ng.RequestAnswer{Team: &team}
	}))
	diff := structured[diffView](t, reading(t, hub, "ng_diff", map[string]any{"worker": worker}, func(ng.HubRequest) ng.RequestAnswer { return ng.RequestAnswer{Changes: changes} }))

	wantWorkers := workersView{Notice: workerNotice, MayStart: &room, Workers: []workerView{{
		Worker: worker, State: "blocked", BlockedOn: "question", Message: "Tea or coffee?", Ticket: "ng-301", Repos: []repoOnView{{Repo: "github.com/northgain/cli", Branch: "301-tea"}},
	}}}
	wantDiff := diffView{Notice: workerNotice, Repos: []repoDiffView{{
		Repo: "github.com/northgain/cli", Default: "main", Commits: partView{Text: "+tea", Cut: true}, Untracked: &cloneList{Names: []string{"cup.go"}},
	}}}
	if !reflect.DeepEqual(workers, wantWorkers) || !reflect.DeepEqual(diff, wantDiff) {
		t.Errorf("the tools gave %+v and %+v, want %+v and %+v", workers, diff, wantWorkers, wantDiff)
	}
}
