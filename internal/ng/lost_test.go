package ng

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// losing is a repo with one file, one stash and one commit to lose.
func losing() RepoLost {
	return RepoLost{
		Repo: "northgain/api", Files: DiffList{Names: []string{"?? notes.md"}}, Stashes: DiffList{Names: []string{"abc1234 WIP on main"}},
		Commits: DiffList{Names: []string{"def5678 fix the login"}}, stats: "12 1767225600\x00",
	}
}

func TestPlanRequestedRemove_RemovesOnlyWhatLosesNothingOrWhatWasToldOf(t *testing.T) {
	worker, standing := ownWorker()
	lostOf := func(change func(*RepoLost)) *Lost {
		repo := losing()
		change(&repo)
		lost := LostOf(worker, []RepoLost{repo})
		return &lost
	}
	told := lostOf(func(*RepoLost) {})
	clean := LostOf(worker, []RepoLost{{Repo: "northgain/api"}})
	unread := lostOf(func(r *RepoLost) {
		*r = RepoLost{Repo: r.Repo, Unread: "ng could not read it", Why: "docker said one thing"}
	})
	unreadAgain := lostOf(func(r *RepoLost) {
		*r = RepoLost{Repo: r.Repo, Unread: "ng could not read it", Why: "docker said another"}
	})
	remove := []EndAction{RemoveContainer, RevokeHubToken}
	tests := []struct {
		name    string
		lost    *Lost
		discard string
		want    []EndAction
		reads   bool
		refused string
	}{
		{name: "not read yet", reads: true},
		{name: "clean", lost: &clean, want: remove},
		{name: "clean, whatever was told before", lost: &clean, discard: told.ID, want: remove},
		{name: "lost work", lost: told, refused: "would throw away work"},
		{name: "lost work it was told of", lost: told, discard: told.ID, want: remove},
		{name: "a commit more since", lost: lostOf(func(r *RepoLost) { r.Commits.Names = append([]string{"0000000 more"}, r.Commits.Names...) }), discard: told.ID, refused: "is not what you were told"},
		{name: "the same file written again since", lost: lostOf(func(r *RepoLost) { r.stats = "13 1767225660\x00" }), discard: told.ID, refused: "is not what you were told"},
		{name: "not known", lost: unread, refused: "ng could not check"},
		{name: "not known, and told so", lost: unread, discard: unreadAgain.ID, want: remove},
		{name: "known then, and not known now", lost: unread, discard: told.ID, refused: "is not what you were told"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := *asks(RequestRemove)
			request.Details = RemoveDetails{Discard: tt.discard}.Encode()

			plan := PlanRequestedRemove(RemoveAsked{Request: request, Standing: standing, Hub: worker.Hub, Lost: tt.lost}, worker, AgentContainer{State: ContainerRunning, Started: ranAt(0)})

			if !slices.Equal(plan.Actions, tt.want) || plan.ReadLost != tt.reads || !refusedWith(plan.Refused, tt.refused) {
				t.Errorf("PlanRequestedRemove() = %+v refused %+v, want %v, reads %t, refused with %q", plan, plan.Refused, tt.want, tt.reads, tt.refused)
			}
			if tt.refused != "" && !strings.Contains(plan.Refused.Fix, tt.lost.ID) {
				t.Errorf("the fix %q does not say the ID %s to discard with", plan.Refused.Fix, tt.lost.ID)
			}
		})
	}
}

func TestPlanRequestedRemove_LeavesAWorkerThatIsNotItsOwnOrRanSince(t *testing.T) {
	worker, stands := ownWorker()
	another := stands
	another.Owner = "other"
	gone := RequestStanding{Stands: true}
	tests := []struct {
		name      string
		standing  RequestStanding
		container AgentContainer
		refused   string
	}{
		{name: "another's worker", standing: another, container: AgentContainer{State: ContainerRunning, Started: ranAt(0)}, refused: "You have no worker named"},
		{name: "started again since the request was begun", standing: stands, container: AgentContainer{State: ContainerRunning, Started: ranAt(1)}, refused: "was started again since you asked"},
		{name: "no such worker", standing: gone, refused: "You have no worker named"},
		{name: "removed by this request, before its answer was kept", standing: RequestStanding{Stands: true, LastRun: ranAt(0)}},
		{name: "its own, whose container someone else removed", standing: stands},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clean, request := Lost{}, *asks(RequestRemove)
			request.Details = RemoveDetails{}.Encode()

			plan := PlanRequestedRemove(RemoveAsked{Request: request, Standing: tt.standing, Hub: worker.Hub, Lost: &clean}, worker, tt.container)

			if len(plan.Actions) != 0 || plan.ReadLost || !refusedWith(plan.Refused, tt.refused) {
				t.Errorf("PlanRequestedRemove() = %+v refused %+v, want nothing done, refused with %q", plan, plan.Refused, tt.refused)
			}
		})
	}
}

func refusedWith(refused *Diagnostic, want string) bool {
	if refused == nil || want == "" {
		return refused == nil && want == ""
	}
	return strings.Contains(refused.Summary, want)
}

func TestLostOf_AnotherWorkersIDIsNeverTheSame(t *testing.T) {
	worker, _ := ownWorker()
	other := worker
	other.HubToken = HashToken(NewSecret("another"))

	if a, b := LostOf(worker, []RepoLost{losing()}), LostOf(other, []RepoLost{losing()}); a.ID == b.ID {
		t.Errorf("both workers' lost work has the ID %s, want one each", a.ID)
	}
}

func TestRepoLost_RedactedIsSafeToShowOnOneLineEach(t *testing.T) {
	repo := losing()
	repo.Files.Names, repo.Commits.Failed = []string{"?? a\x1b[2J\nghp_s3cret"}, "git said ghp_s3cret"

	got := repo.Redacted(secretsOf([]string{"ghp_s3cret"}))

	if want := []string{"?? a[2J [redacted]"}; !slices.Equal(got.Files.Names, want) || got.Commits.Failed != "git said [redacted]" {
		t.Errorf("Redacted() = %q and %q, want %q and the secret replaced", got.Files.Names, got.Commits.Failed, want)
	}
}

func TestRequestAnswer_KeepsWhatWouldBeLostShortAndCountsTheRest(t *testing.T) {
	worker, _ := ownWorker()
	repo := losing()
	repo.Files.Names = slices.Repeat([]string{strings.Repeat(`"`, mostLostName)}, 5000)
	lost := LostOf(worker, []RepoLost{repo, {Repo: "northgain/web", Unread: "ng could not read it", Why: "/Users/dev/secret-place"}})

	text := RequestAnswer{Lost: &lost}.Encode()

	read, err := ParseRequestAnswer(text)
	if err != nil || read.Lost == nil || len(text) > 2*mostLost {
		t.Fatalf("Encode() is %d bytes, %v, want it short with what is lost", len(text), err)
	}
	files := read.Lost.Repos[0].Files
	if len(files.Names) == 0 || len(files.Names)+files.More != 5000 || read.Lost.ID != lost.ID || !reflect.DeepEqual(read.Lost.Repos[0].Commits, repo.Commits) {
		t.Errorf("it keeps %d files and %d more, ID %s, want 5000 in all and the same ID", len(files.Names), files.More, read.Lost.ID)
	}
	if strings.Contains(text, "secret-place") || read.Lost.Repos[1].Unread == "" {
		t.Errorf("it keeps %+v, want that web was not read, and nothing of why on the Mac", read.Lost.Repos[1])
	}
}
