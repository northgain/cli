package screen

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestPress_NStartsAnAgentFromTheFormAndShowsEachStepOnItsRow(t *testing.T) {
	docker := &agenttest.Docker{}
	m, told := controlled(t, docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})

	m = openedForm(t, m)
	if got := text(m); !strings.Contains(got, "[worker]") || !strings.Contains(got, "‹ fake ›  default") {
		t.Fatalf("the form does not offer the worker on the default harness:\n%s", got)
	}
	m, start := update(t, press(t, m, "scratch"), tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := text(m); strings.Contains(got, "New agent") || !strings.Contains(got, "◌ scratch") || !strings.Contains(got, "Starting…") {
		t.Fatalf("the form stays, or the start has no row:\n%s", got)
	}
	ended := start()
	first := nextOf[stepMsg](t, told)
	m, _ = update(t, m, first)
	if want := fmt.Sprintf("[1/%d] %s…", first.of, first.step.Name); !strings.Contains(text(m), want) {
		t.Errorf("the row does not say %q:\n%s", want, text(m))
	}
	m, _ = update(t, m, ended)

	if got := text(m); strings.Contains(got, "◌ scratch") || !strings.Contains(got, "Started worker scratch.") {
		t.Errorf("the start did not end as started:\n%s", got)
	}
	if docker.Container != ng.ContainerRunning {
		t.Errorf("the container is %q, want it running", docker.Container)
	}
}

func TestPress_TheFormTakesEveryKeyItIsTyped(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})

	m, cmd := update(t, openedForm(t, m), key("x"))

	if cmd != nil || !strings.Contains(text(m), "New agent") || m.form.target != "x" {
		t.Errorf("x did not reach the form's field:\n%s", text(m))
	}
}

func TestPress_TheFormRefusesWhatItCannotStart(t *testing.T) {
	tests := []struct {
		name  string
		setup func(m model) model
		typed string
		want  string
	}{
		{name: "nothing typed", want: "Type a ticket or a name."},
		{
			name:  "an agent being started",
			setup: func(m model) model { return m.withStart(start{agent: ng.Agent{Kind: "worker", Target: "scratch"}}) },
			typed: "scratch",
			want:  "scratch is already starting.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
			if tt.setup != nil {
				m = tt.setup(m)
			}

			m, cmd := update(t, press(t, openedForm(t, m), tt.typed), tea.KeyPressMsg{Code: tea.KeyEnter})

			if got := text(m); cmd != nil || !strings.Contains(got, tt.want) {
				t.Errorf("the form does not say %q, or started anyway:\n%s", tt.want, got)
			}
		})
	}
}

func TestPress_TheFormSaysWhyItHasNoChoices(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m.controls.choices.Settings = agenttest.Settings{Held: ng.AgentSettings{File: ng.ConfigFile{Path: "/home/dev/.config/ng/config.toml"}}}

	m = openedForm(t, m)

	if got := text(m); !strings.Contains(got, "config.toml does not exist: run ng setup") {
		t.Errorf("the form does not say to run ng setup:\n%s", got)
	}
}

func TestPress_TheDefaultHarnessIsLeftToTheAgentAsNgStartLeavesIt(t *testing.T) {
	other := ng.Agent{Target: "scratch", Kind: "worker", Harness: "other"}
	docker := &agenttest.Docker{Container: ng.ContainerStopped, Labels: other.Labels(), Status: "ready"}
	m, _ := controlled(t, docker, agenttest.Keychain{"fake.acme": "tok-s3cret", "other.acme": "tok-s3cret"})
	m.controls.start.Harnesses = append(m.controls.start.Harnesses, ngtest.Harness{HarnessID: "other"})
	m.controls.choices.Harnesses = m.controls.start.Harnesses
	settings := agenttest.AddedSettings()
	settings.Held.File.Harnesses = []string{"fake", "other"}
	m.controls.start.Settings, m.controls.choices.Settings = settings, settings

	m, start := update(t, press(t, openedForm(t, m), "scratch"), tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = update(t, m, start())

	if got := text(m); !strings.Contains(got, "Started worker scratch.") {
		t.Errorf("the stopped agent on another harness was not started again:\n%s", got)
	}
}

func TestUpdate_AFailedStartKeepsItsRowWithTheFixUntilXClearsIt(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m, start := update(t, press(t, openedForm(t, m), "scratch"), tea.KeyPressMsg{Code: tea.KeyEnter})

	m, _ = update(t, m, start())
	m = press(t, m, "j")

	got := text(m)
	for _, want := range []string{"✗ scratch", "Run ng harness login fake in", "Run: ng harness login fake", "Press enter to start it again, or X to clear this.", "X clear"} {
		if !strings.Contains(got, want) {
			t.Errorf("the failed start does not say %q:\n%s", want, got)
		}
	}
	m, cmd := update(t, m, key("X"))
	if cmd != nil || strings.Contains(text(m), "scratch") {
		t.Errorf("x did not clear the failed start:\n%s", text(m))
	}
}

func TestPress_XAsksTheRemovalQuestionThenDoesWhatTheAnswerSays(t *testing.T) {
	tests := []struct {
		answer tea.KeyPressMsg
		want   string
		left   ng.ContainerState
	}{
		{answer: key("y"), want: "Removed worker scratch.", left: ng.ContainerMissing},
		{answer: key("n"), want: "Nothing removed.", left: ng.ContainerRunning},
		{answer: tea.KeyPressMsg{Code: tea.KeyEscape}, want: "Nothing removed.", left: ng.ContainerRunning},
		{answer: key("S"), want: "Stopped worker scratch.", left: ng.ContainerStopped},
	}
	for _, tt := range tests {
		t.Run(tt.answer.String(), func(t *testing.T) {
			docker := agenttest.Ready(agenttest.Scratch())
			m, told := controlled(t, &docker, agenttest.Keychain{})
			m, _ = chooseFirst(t, m, list(listed("scratch", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})))
			m, removal := update(t, m, key("X"))
			removed := make(chan tea.Msg, 1)
			go func() { removed <- removal() }()

			m, _ = update(t, m, nextOf[askMsg](t, told))
			m = settled(t, m)
			got := text(m)
			for _, want := range []string{"Remove worker scratch?", "worker scratch is still running.", "press S to stop it instead.", "y remove", "S stop instead"} {
				if !strings.Contains(got, want) {
					t.Errorf("the question does not say %q:\n%s", want, got)
				}
			}
			m, _ = update(t, m, tt.answer)
			m, then := update(t, m, nextOf[endMsg](t, removed))
			if then != nil {
				m, _ = update(t, m, then())
			}

			if got := text(m); strings.Contains(got, "Remove worker scratch?") || !strings.Contains(got, tt.want) {
				t.Errorf("the screen does not say %q, or still asks:\n%s", tt.want, got)
			}
			if docker.Container != tt.left {
				t.Errorf("the container is %q, want %q", docker.Container, tt.left)
			}
		})
	}
}

func TestUpdate_ARemovalsQuestionListsItsLostWorkAndKeepsItsKeysOnTheScreen(t *testing.T) {
	cloning := agenttest.Scratch()
	cloning.Repos = []ng.Repo{ngtest.Repo("https://github.com/northgain/api")}
	lost := ng.LostOf(cloning, []ng.RepoLost{{
		Repo: "northgain/api", Commits: ng.CloneList{Names: []string{"def5678 fix the login"}}, Files: ng.CloneList{Names: slices.Repeat([]string{"?? notes.md"}, 90)},
	}})
	m := shown(t, 100, 24)

	m, _ = update(t, m, askMsg{dialog: removeDialog(agent.RemoveQuestion{Agent: cloning, Running: true, Lost: lost}), answer: make(chan reply, 1)})

	got := text(m)
	for _, want := range []string{"Remove worker scratch?", "1 commit not pushed", "def5678 fix the login", "90 files not committed", "files outside its repos (not checked)", "commits only on a tag or in the reflog (not checked)", "y remove"} {
		if !strings.Contains(got, want) {
			t.Errorf("the question does not say %q:\n%s", want, got)
		}
	}
}

func TestPress_SStopsTheSelectedAgent(t *testing.T) {
	docker := agenttest.Ready(agenttest.Scratch())
	m, _ := controlled(t, &docker, agenttest.Keychain{})
	m, _ = chooseFirst(t, m, list(listed("scratch", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})))

	m, stop := update(t, m, key("S"))
	if !strings.Contains(text(m), "Stopping worker scratch…") {
		t.Errorf("nothing says the agent is stopping:\n%s", text(m))
	}
	m, _ = update(t, m, stop())

	if got := text(m); !strings.Contains(got, "Stopped worker scratch.") || docker.Container != ng.ContainerStopped {
		t.Errorf("the agent was not stopped (%q):\n%s", docker.Container, got)
	}
}

func TestPress_QAsksBeforeCancellingAStart(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m = m.withStart(start{agent: ng.Agent{Kind: "worker", Target: "scratch"}})

	m, cmd := update(t, m, key("q"))
	if got := text(m); cmd != nil || !strings.Contains(got, "1 agent is still starting: scratch") {
		t.Fatalf("q did not ask before quitting:\n%s", got)
	}
	m, _ = update(t, m, key("n"))
	if strings.Contains(text(m), "Quit ng?") {
		t.Fatalf("n did not keep the screen:\n%s", text(m))
	}
	m, _ = update(t, m, key("q"))
	_, cmd = update(t, m, key("y"))

	if cmd == nil {
		t.Fatal("y did not quit")
	}
	if _, quits := cmd().(tea.QuitMsg); !quits {
		t.Error("y did not quit")
	}
}

// settled is the screen once the user paused.
func settled(t *testing.T, m model) model {
	t.Helper()
	m, _ = update(t, m, settledMsg{typed: m.typed})
	return m
}

func TestUpdate_AKeyMeantForTheFormDoesNotAnswerAQuestionThatOpensOverIt(t *testing.T) {
	docker := agenttest.Ready(agenttest.Scratch())
	m, _ := controlled(t, &docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})
	m = openedForm(t, m)
	answer := make(chan reply, 1)

	m, _ = update(t, m, askMsg{dialog: removeDialog(agent.RemoveQuestion{Agent: agenttest.Scratch(), Running: true}), answer: answer})
	m = press(t, m, "yS")

	if len(answer) != 0 {
		t.Fatal("keys typed as the question opened answered it")
	}
	if press(t, settled(t, m), "y"); len(answer) != 1 {
		t.Error("y did not answer the question once the user paused")
	}
}

func TestUpdate_AQuestionWaitsWhileTheUserTypesToASession(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})), "hello")

	m, _ = update(t, m, askMsg{dialog: removeDialog(agent.RemoveQuestion{Agent: agenttest.Scratch()}), answer: make(chan reply, 1)})

	if _, open := m.dialog(); open {
		t.Error("a dialog opened over the session the user types to")
	}
}

func TestClick_AKeyTypedRightAfterLeavingASessionDoesNotAnswerAWaitingQuestion(t *testing.T) {
	m := onSession(t, shown(t, 140, 42, someAgents(t)...), "")
	answer := make(chan reply, 1)
	m, _ = update(t, m, askMsg{dialog: removeDialog(agent.RemoveQuestion{Agent: agenttest.Scratch(), Running: true}), answer: answer})

	m = press(t, click(t, m, rowOf(t, m, "ng-94")), "S")

	if _, open := m.dialog(); !open || len(answer) != 0 {
		t.Errorf("open = %t with %d answers, want the question still waiting", open, len(answer))
	}
}

func TestAsker_GivesUpWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := asker{send: func(tea.Msg) {}, said: new(reply)}.ConfirmRemoveAgent(ctx, agent.RemoveQuestion{})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

// controlled is a screen whose keys run the agent use cases on fakes, at once, and whose use cases tell it what they say on told.
func controlled(t *testing.T, docker *agenttest.Docker, keychain agenttest.Keychain) (model, <-chan tea.Msg) {
	t.Helper()
	told := make(chan tea.Msg, 100)
	harnesses := []ng.Harness{ngtest.Harness{}}
	tracker := agenttest.TicketTracker()
	tickets := agent.Tickets{Mirrors: agent.Mirrors{Git: tracker, Locks: tracker, Dir: agenttest.MirrorsDir}, Files: tracker, Trackers: tracker, Seeds: tracker, Tokens: &agenttest.Tokens{}}
	hubs := agenttest.HubUp(agenttest.Hub())
	m := sized(t, 140, 42)
	m.controls = controls{
		choices: agent.Choices{Settings: agenttest.AddedSettings(), Kinds: agenttest.Kinds{"worker": {Prompt: "Work.\n"}, "griller": {}}, Harnesses: harnesses},
		start: agent.Start{
			Settings: agenttest.AddedSettings(), Kinds: agenttest.Kinds{"worker": {Prompt: "Work.\n"}}, Keychain: keychain, Locks: &agenttest.Locks{},
			Base: agenttest.Base(), Images: docker, Docker: docker, Containers: docker, Sandbox: docker, Status: docker, Secrets: docker, UserStops: &agenttest.UserStops{},
			Harnesses: harnesses, Poll: time.Millisecond,
			Tickets: tickets,
			Hubs:    agent.Hubs{Hub: agenttest.Hub(), Locks: hubs, Images: hubs, Containers: hubs, Store: hubs, Networks: docker, Members: docker}, HubTokens: agenttest.HubTokens{}, Apps: agenttest.Apps{},
		},
		pickKind: agent.PickKind{Settings: agenttest.AddedSettings(), Tickets: tickets},
		stop:     agent.Stop{Locks: &agenttest.Locks{}, Containers: docker, UserStops: &agenttest.UserStops{}, Now: agenttest.StoppedAt},
		remove:   agent.Remove{Locks: &agenttest.Locks{}, Reading: agent.Reading{Containers: docker, Readers: docker, Cleanup: docker, Inspector: docker, Now: agenttest.StoppedAt}, UserStops: &agenttest.UserStops{}},
		hand: agent.Hand{
			Locks: &agenttest.Locks{}, Kinds: agenttest.Kinds{}, Containers: docker, Teams: docker,
			Hubs: agent.Hubs{Hub: agenttest.Hub(), Locks: hubs, Containers: hubs, Members: docker},
		},
		decide: agent.Decide{Hub: agenttest.Hub(), Containers: hubs, Approvals: docker, Runner: &ngtest.Launchd{Found: ng.LaunchAgentFound{Runs: true}}, Now: agenttest.StoppedAt},
		inBackground: func(do func(context.Context) tea.Msg) tea.Cmd {
			return func() tea.Msg { return do(t.Context()) }
		},
		send: func(msg tea.Msg) { told <- msg },
	}
	m, _ = update(t, m, list())
	return m, told
}

func openedForm(t *testing.T, m model) model {
	t.Helper()
	m, read := update(t, m, key("N"))
	m, _ = update(t, m, read())
	return m
}

func TestUpdate_ASecondQuestionWaitsUntilTheFirstIsAnswered(t *testing.T) {
	first, second := make(chan reply, 1), make(chan reply, 1)
	m := shown(t, 140, 42)
	m, _ = update(t, m, askMsg{dialog: removeDialog(agent.RemoveQuestion{Agent: ng.Agent{Kind: "worker", Target: "alpha"}}), answer: first})
	m, _ = update(t, m, askMsg{dialog: removeDialog(agent.RemoveQuestion{Agent: ng.Agent{Kind: "worker", Target: "bravo"}}), answer: second})
	m = settled(t, m)
	if got := text(m); !strings.Contains(got, "Remove worker alpha?") {
		t.Fatalf("the first question is not asked first:\n%s", got)
	}

	m = press(t, m, "yy")

	if len(second) != 0 {
		t.Error("a doubled y answered the second question too")
	}
	if said := <-first; said != goAhead {
		t.Error("the first removal was not told yes")
	}
	if got := text(m); !strings.Contains(got, "Remove worker bravo?") {
		t.Errorf("the second question is not asked once the first is answered:\n%s", got)
	}
}

func TestControls_AStartCancelledWithTheScreenSaysWhatItLeftBehind(t *testing.T) {
	docker := &agenttest.Docker{BootFails: "killed", RemoveErr: errors.New("remove ng-scratch: the daemon did not answer")}
	m, _ := controlled(t, docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})
	ctx, quit := context.WithCancel(t.Context())
	docker.OnCall = func(call string) {
		if strings.HasPrefix(call, "boot") {
			quit()
		}
	}
	left := &leftBehind{}
	m.controls.left = left
	m.controls.inBackground = func(do func(context.Context) tea.Msg) tea.Cmd {
		return func() tea.Msg { return do(ctx) }
	}

	_ = m.controls.startAgent(ng.StartRequest{Kind: "worker", Target: "scratch"})()

	problems := left.all()
	if !slices.ContainsFunc(problems, func(d ng.Diagnostic) bool {
		return strings.Contains(d.Summary, "may still be there") && d.Fix == "ng rm scratch"
	}) {
		t.Errorf("left behind %+v, want that the container may still be there, fixed by ng rm scratch", problems)
	}
}

func TestPress_EnterStartsAStoppedAgentAndShowsItsStepsOnItsRow(t *testing.T) {
	stopped := agenttest.Container("scratch", ng.ContainerStopped)
	docker := &agenttest.Docker{Container: ng.ContainerStopped, Labels: stopped.Labels}
	m, told := controlled(t, docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})
	m, _ = chooseFirst(t, m, list(listed("scratch", "worker", ng.Repo{}, ng.Activity{State: ng.AgentStopped})))

	m, start := update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := text(m); !strings.Contains(got, "◌ scratch") || !strings.Contains(got, "Starting…") {
		t.Fatalf("enter did not start the stopped agent:\n%s", got)
	}
	ended := start()
	m, _ = update(t, m, nextOf[stepMsg](t, told))
	m, _ = update(t, m, ended)

	if got := text(m); !strings.Contains(got, "Started worker scratch.") || docker.Container != ng.ContainerRunning {
		t.Errorf("the container is %q, and the screen says:\n%s", docker.Container, got)
	}
}

func TestPress_EnterOnAFailedStartAsksForTheSameStartAgain(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m = press(t, openedForm(t, m), "scratch")
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, start := update(t, press(t, m, "opus"), tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = update(t, m, start())
	m = press(t, m, "j")

	m, again := update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if again == nil || !strings.Contains(text(m), "◌ scratch") {
		t.Errorf("enter did not start the failed agent again:\n%s", text(m))
	}
	if got := m.requestFor(ng.Agent{Kind: "worker", Target: "scratch"}); got.Model != "opus" {
		t.Errorf("enter asks for %+v, want the model the failed start asked for", got)
	}
}

// withRepos gives the form and the start count repos of northgain, repo-0 and on, and the default_repos defaults.
func withRepos(m model, count int, defaults ng.RepoChoice) model {
	settings := agenttest.AddedSettings()
	settings.Held.File.Repos, settings.Held.File.DefaultRepos = nil, defaults
	origins := map[string]string{}
	for i := range count {
		repo := ngtest.Repo(fmt.Sprintf("https://github.com/northgain/repo-%d", i))
		settings.Held.File.Repos = append(settings.Held.File.Repos, repo)
		origins[repo.Mirror(agenttest.MirrorsDir)] = repo.URL
	}
	tracker := agenttest.TicketTracker()
	tracker.Origins = origins
	m.controls.choices.Settings, m.controls.start.Settings = settings, settings
	m.controls.start.Tickets.Git = tracker
	return m
}

func TestPress_TheFormStartsAnAgentOnTheReposTicked(t *testing.T) {
	down, space := tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	tests := []struct {
		name string
		// defaults is what default_repos picks.
		defaults ng.RepoChoice
		// keys are pressed from the first repo.
		keys []tea.KeyPressMsg
		want []string
	}{
		{name: "every repo when none is touched", want: []string{"repo-0", "repo-1", "repo-2"}},
		{name: "all but one unticked", keys: []tea.KeyPressMsg{down, space}, want: []string{"repo-0", "repo-2"}},
		{name: "one ticked again", keys: []tea.KeyPressMsg{space, space}, want: []string{"repo-0", "repo-1", "repo-2"}},
		{name: "none when each is unticked", keys: []tea.KeyPressMsg{space, down, space, down, space}},
		{name: "only those default_repos names when none is touched", defaults: ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"repo-1"}}, want: []string{"repo-1"}},
		{name: "every repo when the rest are ticked", defaults: ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"repo-1"}}, keys: []tea.KeyPressMsg{space, down, down, space}, want: []string{"repo-0", "repo-1", "repo-2"}},
		{name: "none when default_repos is empty and none is touched", defaults: ng.RepoChoice{Pick: ng.ReposNone}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := &agenttest.Docker{}
			m, _ := controlled(t, docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})
			m = press(t, openedForm(t, withRepos(m, 3, tt.defaults)), "scratch")
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
			for _, k := range tt.keys {
				m, _ = update(t, m, k)
			}

			_, start := update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
			start()

			var got []string
			for _, repo := range docker.Spec.Agent.Repos {
				got = append(got, strings.TrimPrefix(repo.Name, "github.com/northgain/"))
			}
			if docker.Container != ng.ContainerRunning || !slices.Equal(got, tt.want) {
				t.Errorf("the agent is %q and clones %q, want it running with %q", docker.Container, got, tt.want)
			}
		})
	}
}

func TestPress_TheFormStartsAnAgentInTheMainRepoChosen(t *testing.T) {
	down, up, space := tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyUp}, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	left, right := tea.KeyPressMsg{Code: tea.KeyLeft}, tea.KeyPressMsg{Code: tea.KeyRight}
	toMain := []tea.KeyPressMsg{down, down, down}
	tests := []struct {
		name string
		// keys are pressed from the first repo.
		keys []tea.KeyPressMsg
		// want is the repos cloned, the main one first when there is one.
		want     []string
		wantMain bool
	}{
		{name: "none when it is not touched", keys: toMain, want: []string{"repo-0", "repo-1", "repo-2"}},
		{name: "the one chosen", keys: append(slices.Clone(toMain), right, right), want: []string{"repo-1", "repo-0", "repo-2"}, wantMain: true},
		{name: "left goes round to the last", keys: append(slices.Clone(toMain), left), want: []string{"repo-2", "repo-0", "repo-1"}, wantMain: true},
		{name: "none again after the last", keys: append(slices.Clone(toMain), right, right, right, right), want: []string{"repo-0", "repo-1", "repo-2"}},
		{name: "only among those ticked", keys: []tea.KeyPressMsg{space, down, down, down, right}, want: []string{"repo-1", "repo-2"}, wantMain: true},
		{name: "none once the one chosen is unticked", keys: append(slices.Clone(toMain), right, up, up, up, space), want: []string{"repo-1", "repo-2"}},
		{name: "none once the one chosen is unticked and ticked again", keys: append(slices.Clone(toMain), right, up, up, up, space, space), want: []string{"repo-0", "repo-1", "repo-2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := &agenttest.Docker{}
			m, _ := controlled(t, docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})
			m = press(t, openedForm(t, withRepos(m, 3, ng.RepoChoice{})), "scratch")
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
			for _, k := range tt.keys {
				m, _ = update(t, m, k)
			}

			_, start := update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
			start()

			var got []string
			for _, repo := range docker.Spec.Agent.Repos {
				got = append(got, strings.TrimPrefix(repo.Name, "github.com/northgain/"))
			}
			if !slices.Equal(got, tt.want) || docker.Spec.Agent.MainPicked != tt.wantMain {
				t.Errorf("the agent clones %q with a main repo %t, want %q with one %t", got, docker.Spec.Agent.MainPicked, tt.want, tt.wantMain)
			}
		})
	}
}

func TestDraw_TheFormOffersAMainRepoOnlyForANameWithSeveralTicked(t *testing.T) {
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	tests := []struct {
		name   string
		target string
		repos  int
		// unticked is how many repos are unticked, from the first.
		unticked int
		want     bool
	}{
		{name: "a name with several", target: "scratch", repos: 3, want: true},
		{name: "a ticket", target: "ng-141", repos: 3},
		{name: "a name with one", target: "scratch", repos: 1},
		{name: "a name with one of several ticked", target: "scratch", repos: 2, unticked: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
			m = press(t, openedForm(t, withRepos(m, tt.repos, ng.RepoChoice{})), tt.target)
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
			for range tt.unticked {
				m, _ = update(t, m, space)
				m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
			}
			for range tt.repos - 1 - tt.unticked {
				m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
			}

			shows := strings.Contains(text(m), "Main repo  ‹ none ›")
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})

			if shows != tt.want || (m.form.field == mainField) != tt.want {
				t.Errorf("the form offers a main repo %t, and down from the last repo goes to field %d, want it offered %t:\n%s", shows, m.form.field, tt.want, text(m))
			}
		})
	}
}

func TestDraw_TheFormScrollsItsReposAndFitsTheSmallestScreen(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m.width, m.height = leastWidth, leastHeight
	m = openedForm(t, withRepos(m, 6, ng.RepoChoice{}))
	if got := text(m); !strings.Contains(got, "Repos      ● northgain/repo-0") || !strings.Contains(got, "↓ 2 more") || strings.Contains(got, "repo-4") {
		t.Fatalf("the form does not list the first four repos, ticked:\n%s", got)
	}
	m = press(t, m, "-bad")

	for range 6 {
		m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	}

	got := text(m)
	for _, want := range []string{"▸             ● northgain/repo-5", "↑ 2 more", "New agent", "cannot be used", "space tick", "esc cancel"} {
		if !strings.Contains(got, want) {
			t.Errorf("the form does not show %q:\n%s", want, got)
		}
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
	if got := text(m); m.form.field != mainField || !strings.Contains(got, "▸  Main repo  ‹ none ›") || !strings.Contains(got, "esc cancel") {
		t.Errorf("down from the last repo goes to field %d, want the main repo, shown with the keys:\n%s", m.form.field, got)
	}
}

func TestUpdate_TheQuitQuestionGoesOnceNothingIsStarting(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m = m.withStart(start{agent: ng.Agent{Kind: "worker", Target: "scratch"}})
	m, _ = update(t, m, key("q"))

	m, _ = update(t, m, startedMsg{target: "scratch", err: errors.New("docker is gone")})

	if _, open := m.dialog(); open {
		t.Errorf("the quit question stays with nothing starting:\n%s", text(m))
	}
}

func TestDraw_AFailedStartWhoseFixIsToStartAgainSaysEnterNotACommand(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	scratch := ng.Agent{Kind: "worker", Target: "scratch"}
	failed := scratch.NotRunning("The sandbox of worker scratch stopped before it was sealed", "killed")
	m = m.withStart(start{agent: scratch, failed: true, problems: []ng.Diagnostic{failed}})
	m = press(t, m, "j")

	got := text(m)

	if strings.Contains(got, "ng start worker scratch") || !strings.Contains(got, "Press enter to start it again, or X to clear this.") {
		t.Errorf("the failed start says to run ng start, or not to press enter:\n%s", got)
	}
}

func TestDraw_AFailedStartSaysEnterNotACommandForAWarningTheNextStartFixes(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	scratch := ng.Agent{Kind: "worker", Target: "scratch", OnTicket: true}
	refused := ng.Diagnostic{Severity: ng.SeverityError, Reason: ng.ReasonNotAuthenticated, Summary: "acme refused the login of fake", Fix: "ng harness login fake"}
	untold := ng.Diagnostic{Severity: ng.SeverityWarning, Summary: "No tracker will be told work on scratch has begun", Detail: "no tracker file defines it", Fix: scratch.TellAgain()}
	m = m.withStart(start{agent: scratch, failed: true, problems: []ng.Diagnostic{refused, untold}})
	m = press(t, m, "j")

	got := text(m)

	if strings.Contains(got, "tells it again") || !strings.Contains(got, "No tracker will be told") {
		t.Errorf("the failed start says the next start as a command, or drops the warning:\n%s", got)
	}
}

func TestDraw_TheBottomBarOffersStopOnlyForAnAgentThatRuns(t *testing.T) {
	for state, want := range map[ng.AgentState]bool{ng.AgentWorking: true, ng.AgentStopped: false, ng.AgentStarting: false} {
		m := shown(t, 140, 42, listed("alpha", "worker", ng.Repo{}, ng.Activity{State: state}))

		lines := strings.Split(text(m), "\n")
		if got := strings.Contains(lines[len(lines)-1], "S stop"); got != want {
			t.Errorf("for a %s agent the bottom bar offers stop: %t, want %t", state, got, want)
		}
	}
}

func TestControls_ARemovalCancelledWithTheScreenSaysItMayNotHaveHappened(t *testing.T) {
	scratch := agenttest.Scratch()
	docker := agenttest.Ready(scratch)
	m, told := controlled(t, &docker, agenttest.Keychain{})
	ctx, quit := context.WithCancel(t.Context())
	docker.RemoveErr = context.Canceled
	docker.OnCall = func(call string) {
		if strings.HasPrefix(call, "remove") {
			quit()
		}
	}
	left := &leftBehind{}
	m.controls.left = left
	m.controls.inBackground = func(do func(context.Context) tea.Msg) tea.Cmd {
		return func() tea.Msg { return do(ctx) }
	}

	removal := m.controls.removeAgent(scratch)
	ended := make(chan tea.Msg, 1)
	go func() { ended <- removal() }()
	nextOf[askMsg](t, told).answer <- goAhead
	<-ended

	if problems := left.all(); len(problems) != 1 || problems[0] != scratch.EndCancelled(ng.RemoveContainer) {
		t.Errorf("left behind %+v, want that the removal may not have happened", problems)
	}
}

func TestPress_OnlyCapitalNOpensTheForm(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})

	lower, _ := update(t, m, key("n"))
	upper, _ := update(t, m, key("N"))

	if lower.form != nil || upper.form == nil {
		t.Errorf("n opens the form: %t, N opens it: %t; want only N", lower.form != nil, upper.form != nil)
	}
}

func TestPress_TheFormSaysANameCannotBeUsedAsItIsTyped(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})

	m = press(t, openedForm(t, m), "-bad")
	if got := text(m); !strings.Contains(got, "The agent's name cannot be used") {
		t.Fatalf("the form does not refuse the name as it is typed:\n%s", got)
	}
	m, cmd := update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || m.form == nil {
		t.Fatal("enter started an agent the form refused")
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := text(press(t, m, "bad")); strings.Contains(got, "cannot be used") {
		t.Errorf("the refusal stays once the name can be used:\n%s", got)
	}
}

func TestPress_OnlyCapitalSAndXStopAndRemove(t *testing.T) {
	for _, lower := range []string{"s", "x"} {
		docker := agenttest.Ready(agenttest.Scratch())
		m, _ := controlled(t, &docker, agenttest.Keychain{})
		m, _ = chooseFirst(t, m, list(listed("scratch", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})))

		if _, cmd := update(t, m, key(lower)); cmd != nil {
			t.Errorf("%s acts on the agent, want only %s", lower, strings.ToUpper(lower))
		}
	}
}

func TestPress_TheFormStartsAStoppedAgentWithOtherReposThanDefaultRepos(t *testing.T) {
	tests := []struct {
		name     string
		defaults ng.RepoChoice
	}{
		{name: "default_repos names fewer", defaults: ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"repo-1"}}},
		{name: "default_repos names a repo ng does not work on", defaults: ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"web"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stopped := agenttest.Scratch()
			for i := range 3 {
				stopped.Repos = append(stopped.Repos, ngtest.Repo(fmt.Sprintf("https://github.com/northgain/repo-%d", i)))
			}
			docker := agenttest.Ready(stopped)
			docker.Container, docker.Runs = ng.ContainerStopped, false
			m, _ := controlled(t, &docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})
			m = press(t, openedForm(t, withRepos(m, 3, tt.defaults)), "scratch")

			_, start := update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
			start()

			if docker.Container != ng.ContainerRunning {
				t.Errorf("the agent is %q, want it started again with the repos it has", docker.Container)
			}
		})
	}
}

func TestDraw_TheFormListsEveryKindWithTheWorkerPicked(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})

	m = openedForm(t, m)

	if got := text(m); !strings.Contains(got, "Kind       [worker]  griller") {
		t.Errorf("the form does not list the kinds with the worker picked:\n%s", got)
	}
}

func TestDraw_TheFormKeepsThePickedKindInViewWhenTheKindsDoNotFit(t *testing.T) {
	tests := []struct {
		name  string
		moves []tea.KeyPressMsg
		want  string
	}{
		{name: "the first picked, with a mark for those after", want: "Kind       [worker]  alpha-reviewer  bravo-reviewer …"},
		{
			name:  "one in the middle picked, with a mark on either side",
			moves: slices.Repeat([]tea.KeyPressMsg{{Code: tea.KeyRight}}, 3),
			want:  "Kind       … bravo-reviewer  [charlie-reviewer] …",
		},
		{
			name:  "the last picked, with a mark for those before",
			moves: []tea.KeyPressMsg{{Code: tea.KeyLeft}},
			want:  "Kind       … charlie-reviewer  delta-reviewer  [echo-reviewer]",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
			m.width, m.height = leastWidth, leastHeight
			kinds := agenttest.Kinds{"worker": {}}
			for _, kind := range []string{"alpha-reviewer", "bravo-reviewer", "charlie-reviewer", "delta-reviewer", "echo-reviewer"} {
				kinds[kind] = agenttest.Kind{}
			}
			m.controls.choices.Kinds = kinds
			m = openedForm(t, m)
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})

			for _, move := range tt.moves {
				m, _ = update(t, m, move)
			}

			if got := text(m); !strings.Contains(got, tt.want) {
				t.Errorf("the form does not show %q:\n%s", tt.want, got)
			}
		})
	}
}

func TestDraw_TheFormWarnsOfABadDefaultReposUntilARepoIsTicked(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m = openedForm(t, withRepos(m, 2, ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"web"}}))
	if got := text(m); !strings.Contains(got, "default_repos") {
		t.Fatalf("the form does not warn of default_repos:\n%s", got)
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})

	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})

	if got := text(m); strings.Contains(got, "default_repos") {
		t.Errorf("the form still warns of default_repos once a repo is ticked:\n%s", got)
	}
}

func TestDraw_TheFormWarnsOfABadDefaultReposWithNoRepoListed(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})

	m = openedForm(t, withRepos(m, 0, ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"cli"}}))

	if got := text(m); !strings.Contains(got, "default_repos") {
		t.Errorf("the form does not warn of default_repos:\n%s", got)
	}
}

func TestDraw_TheFormWithABadDefaultReposFitsTheSmallestScreen(t *testing.T) {
	m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
	m.width, m.height = leastWidth, leastHeight

	m = press(t, openedForm(t, withRepos(m, 6, ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"web"}})), "-bad")

	got := text(m)
	for _, want := range []string{"New agent", "default_repos", "cannot be used", "esc cancel"} {
		if !strings.Contains(got, want) {
			t.Errorf("the form does not show %q:\n%s", want, got)
		}
	}
}

func TestPress_KeysThatActOnTheSelectionActOnAnOrchestrator(t *testing.T) {
	tests := []struct {
		name string
		key  tea.KeyPressMsg
		// says is what the screen says at once, or empty for a key that works in the background, as X asks its question there.
		says string
	}{
		{name: "S stops it", key: key("S"), says: "Stopping orchestrator scratch…"},
		{name: "X starts its removal", key: key("X")},
		{name: "enter attaches", key: tea.KeyPressMsg{Code: tea.KeyEnter}, says: "no session opens for scratch in this test"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := agenttest.Ready(agenttest.Scratch())
			m, _ := controlled(t, &docker, agenttest.Keychain{})
			m.openSession = sized(t, 140, 42).openSession
			m, _ = chooseFirst(t, m, list(listed("scratch", ng.OrchestratorKind, ng.Repo{}, ng.Activity{State: ng.AgentWorking}), listed("ng-125", ng.WorkerKind, ng.Repo{}, ng.Activity{State: ng.AgentWorking})))

			m, act := update(t, press(t, m, "0"), tt.key)

			if got := text(m); tt.says != "" && !strings.Contains(got, tt.says) || tt.says == "" && act == nil {
				t.Errorf("the key did nothing on the orchestrator, want %q or a command:\n%s", tt.says, got)
			}
		})
	}
}

func TestUpdate_AStartThatWarnsSaysItStartedThenTheFirstWarning(t *testing.T) {
	scratch := ng.Agent{Kind: "worker", Target: "scratch"}
	outdated := ng.Diagnostic{Severity: ng.SeverityWarning, Summary: "the fake tracker on this Mac is outdated", Fix: "ng setup, then Install tracker"}
	notTold := ng.Diagnostic{Severity: ng.SeverityWarning, Summary: "fake was not told", Detail: "rate limited", Fix: scratch.TellAgain()}
	tests := []struct {
		name     string
		warnings []ng.Diagnostic
		want     string
	}{
		{name: "no warning", want: "Started worker scratch."},
		{
			name:     "the first of several warnings, with its fix",
			warnings: []ng.Diagnostic{outdated, notTold},
			want:     "Started worker scratch. Run ng setup, then Install tracker in another terminal: the fake tracker on this Mac is outdated.",
		},
		{
			name:     "a warning whose fix is the next start, saying the start command, since enter now attaches",
			warnings: []ng.Diagnostic{notTold},
			want:     "Started worker scratch. Run ng start worker scratch in another terminal: fake was not told.",
		},
		{
			name:     "a warning over several lines, on one",
			warnings: []ng.Diagnostic{{Severity: ng.SeverityWarning, Summary: "git may not commit as Dev", Detail: "exit 1\nno such file"}},
			want:     "Started worker scratch. git may not commit as Dev: exit 1; no such file",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := controlled(t, &agenttest.Docker{}, agenttest.Keychain{})
			m = m.withStart(start{agent: scratch})

			m, _ = update(t, m, startedMsg{target: "scratch", result: agent.StartResult{Agent: scratch, Actions: []ng.StartAction{ng.WaitForReady}, Diagnostics: tt.warnings}})

			if m.note.text != tt.want || m.starting("scratch") {
				t.Errorf("note = %q, starting %t, want %q and the start ended", m.note.text, m.starting("scratch"), tt.want)
			}
		})
	}
}

func TestPress_SSaysWhenTheStopWasNotRecorded(t *testing.T) {
	docker := agenttest.Ready(agenttest.Scratch())
	m, _ := controlled(t, &docker, agenttest.Keychain{})
	m.controls.stop.UserStops = &agenttest.UserStops{WriteErr: errors.New("the disk is full")}
	m, _ = chooseFirst(t, m, list(listed("scratch", "worker", ng.Repo{}, ng.Activity{State: ng.AgentWorking})))

	m, stop := update(t, m, key("S"))
	m, _ = update(t, m, stop())

	if got := text(m); !strings.Contains(got, "Stopped worker scratch.") || !strings.Contains(got, "could not record") || docker.Container != ng.ContainerStopped {
		t.Errorf("want the agent stopped (%q) and the warning shown:\n%s", docker.Container, got)
	}
}
