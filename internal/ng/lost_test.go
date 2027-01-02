package ng

import (
	"archive/tar"
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// losing is a repo with one file, one stash and one commit to lose.
func losing() RepoLost {
	return RepoLost{
		Repo: "northgain/api", Files: CloneList{Names: []string{"?? notes.md"}}, Stashes: CloneList{Names: []string{"abc1234 WIP on main"}},
		Commits: CloneList{Names: []string{"def5678 fix the login"}}, sum: "one",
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
		{name: "a change that the lists do not show", lost: lostOf(func(r *RepoLost) { r.sum = "two" }), discard: told.ID, refused: "is not what you were told"},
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

func TestLostLines_FitTheRoomAndCountWhatTheyLeaveOut(t *testing.T) {
	repo := losing()
	repo.Files = CloneList{Names: slices.Repeat([]string{"?? notes.md"}, 30), Cut: true}
	lost := LostOf(Agent{}, []RepoLost{repo})
	for _, room := range []int{8, 12, 40} {
		lines := lost.lines(room)

		if len(lines) > room || !strings.Contains(lines[len(lines)-1], "… and ") {
			t.Errorf("lines(%d) = %q, want at most %d that end by saying there is more", room, lines, room)
		}
	}
}

func TestLostLines_NameEveryRepoTheyHaveRoomForBeforeAnyOfItsWork(t *testing.T) {
	api, web := losing(), losing()
	web.Repo = "northgain/web"
	lost := LostOf(Agent{}, []RepoLost{api, web})
	tests := []struct {
		name string
		room int
		want []string
	}{
		{name: "room for both", room: 2, want: []string{"  · any work in northgain/api it has not pushed", "  · any work in northgain/web it has not pushed"}},
		{name: "no room", room: -3, want: []string{"  · any work in 2 more repos it has not pushed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := lost.lines(tt.room); !slices.Equal(got, tt.want) {
				t.Errorf("lines(%d) = %q, want %q", tt.room, got, tt.want)
			}
		})
	}
	if got := (Lost{}).lines(-3); len(got) != 0 {
		t.Errorf("lines of nothing lost = %q, want none", got)
	}
}

func TestRepoLostRedacted_KeepsTheMarksAndSpacesOfAFile(t *testing.T) {
	lost := RepoLost{Files: CloneList{Names: []string{" M a  b.txt", "?? two\nlines tok-s3cret"}}}

	got := lost.Redacted([]Secret{NewSecret("tok-s3cret")}).Files.Names

	if want := []string{" M a  b.txt", "?? two lines [redacted]"}; !slices.Equal(got, want) {
		t.Errorf("Files = %q, want %q", got, want)
	}
}

func TestParseLost_RefusesAnEntryThatClaimsMoreThanTheArchiveHolds(t *testing.T) {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	// Go's tar reads a sparse entry and refuses to write one, so its records are written under another name.
	records := map[string]string{"XNU.sparse.major": "0", "XNU.sparse.minor": "1", "XNU.sparse.numblocks": "1", "XNU.sparse.map": "0,4", "XNU.sparse.size": "1073741824"}
	header := &tar.Header{Typeflag: tar.TypeReg, Name: "./files", PAXRecords: records, Mode: 0o600, Size: 4}
	if err := writer.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("?? a")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	printed := strings.ReplaceAll(archive.String(), "XNU.sparse", "GNU.sparse")

	_, err := ParseLost(printed, Clone{Repo: Repo{Name: "northgain/api"}})

	if err == nil || !strings.Contains(err.Error(), "larger than the archive") {
		t.Errorf("ParseLost() = %v, want a sparse entry of 1 GiB refused", err)
	}
}
