package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// withApps puts an app.toml at each path of repo's mirror, read as the services it maps.
func withApps(w *world, repo ng.Repo, apps map[string]ng.ServiceMappings) {
	mirror := repo.Mirror(mirrorsDir)
	if w.tracker.RepoFiles == nil {
		w.tracker.RepoFiles = map[string][]ng.RepoFile{}
	}
	for path, services := range apps {
		w.tracker.RepoFiles[mirror] = append(w.tracker.RepoFiles[mirror], ng.RepoFile{Path: path})
		w.apps[repo.FileWhere(path)] = services
	}
}

// databaseURL is an app that puts its Postgres address in DATABASE_URL.
func databaseURL() ng.ServiceMappings {
	return ng.ServiceMappings{"postgres-18": {"url": "DATABASE_URL"}}
}

func TestStart_ANewAgentReadsTheAppsOfEveryRepoItClonesAndASecondRunReadsNone(t *testing.T) {
	for name, asked := range map[string]ng.StartRequest{
		"on a ticket":                  ticketRequest(),
		"on a name with no main repo":  {Target: "scratch", Kind: "worker"},
		"on a name with one main repo": {Target: "scratch", Kind: "worker", Main: "web"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			withWeb(w)
			withApps(w, monorepo(), map[string]ng.ServiceMappings{".ng/app.toml": databaseURL()})
			withApps(w, webRepo(), map[string]ng.ServiceMappings{"apps/web/.ng/app.toml": databaseURL()})

			result, err := w.start().Run(t.Context(), StartInput{Request: asked})

			if err != nil || result.Failed() || !result.Created {
				t.Fatalf("Run() = %+v, %v, want it started, since repos never clash", result, err)
			}
			var got []string
			for _, repo := range result.Apps {
				got = append(got, repo.Repo.Name+" "+strings.Join(repo.Services(), " "))
			}
			slices.Sort(got)
			if want := []string{"github.com/northgain/monorepo postgres-18", "github.com/northgain/web postgres-18"}; !slices.Equal(got, want) {
				t.Errorf("services = %q, want %q", got, want)
			}

			w.tracker.Calls = nil
			again, err := w.start().Run(t.Context(), StartInput{Request: asked})

			if err != nil || again.Failed() || len(w.tracker.Calls) != 0 {
				t.Errorf("second Run() = %+v, %v with calls %q, want no app.toml read", again, err, w.tracker.Calls)
			}
		})
	}
}

func TestStart_AppsNgCannotUseAreAllReportedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	withWeb(w)
	withApps(w, monorepo(), map[string]ng.ServiceMappings{"a/.ng/app.toml": databaseURL(), "b/.ng/app.toml": {"postgres-19": {"url": "DATABASE_URL"}}})
	w.tracker.NotFiles = map[string][]string{monorepo().Mirror(mirrorsDir): {"link/.ng/app.toml"}}
	w.tracker.RepoFiles[webRepo().Mirror(mirrorsDir)] = []ng.RepoFile{{Path: ".ng/app.toml"}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := []string{
		"ng cannot use github.com/northgain/monorepo/link/.ng/app.toml",
		"apps of github.com/northgain/monorepo put different values in DATABASE_URL",
		"ng cannot use github.com/northgain/web/.ng/app.toml",
	}
	if got := summaries(result); err != nil || !slices.Equal(got, want) {
		t.Errorf("Run() reported %q, %v, want %q", got, err, want)
	}
	if len(w.docker.Calls) != 0 || slices.Contains(w.tracker.Calls, "start fake api-42") {
		t.Errorf("calls = %q and %q, want nothing made and no tracker told", w.docker.Calls, w.tracker.Calls)
	}
}

func TestStart_AppsAMirrorCannotGiveAreRefusedBeforeAnythingIsMade(t *testing.T) {
	w := newWorld()
	w.tracker.AppsErr = errors.New("git cat-file: bad object")

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	want := ng.Diagnostic{
		Severity: ng.SeverityError, Reason: ng.ReasonCheckFailed,
		Summary: "ng could not read the app.toml files of github.com/northgain/monorepo",
		Detail:  "git cat-file: bad object",
	}
	if err != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{want}) || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v with calls %q, want %+v and nothing made", result.Diagnostics, err, w.docker.Calls, want)
	}
}

func TestStart_CancelledWhileItReadsTheAppsIsNoRefusal(t *testing.T) {
	w := newWorld()
	ctx, cancel := context.WithCancel(t.Context())
	w.tracker.AppsErr = context.Canceled
	w.tracker.OnCall = func(call string) {
		if strings.HasSuffix(call, ng.AppPathspec) {
			cancel()
		}
	}

	result, err := w.start().Run(ctx, StartInput{Request: ticketRequest()})

	if !errors.Is(err, context.Canceled) || result.Failed() || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v with calls %q, want the cancel and nothing made", result, err, w.docker.Calls)
	}
}

func TestStart_ARepoFileOfAKindNgCannotReadIsRefusedByName(t *testing.T) {
	const prompt = ".ng/agents/worker/prompt.md"
	mirror := monorepo().Mirror(mirrorsDir)
	tests := []struct {
		name  string
		spoil func(*agenttest.Tracker)
		want  string
	}{
		{name: "a link", spoil: func(t *agenttest.Tracker) { t.NotFiles = map[string][]string{mirror: {prompt}} }, want: ng.NotAFile(prompt).Error()},
		{name: "a file too large", spoil: func(t *agenttest.Tracker) { t.TooLarge = map[string][]string{mirror: {prompt}} }, want: ng.FileTooLarge(prompt).Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			tt.spoil(w.tracker)

			result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

			if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Detail != tt.want || len(w.docker.Calls) != 0 {
				t.Errorf("Run() = %+v, %v with calls %q, want %q and nothing made", result.Diagnostics, err, w.docker.Calls, tt.want)
			}
		})
	}
}

func TestStart_ATrackerFileTooLargeRefusesTheTicketAndALinkedOneIsPassedOver(t *testing.T) {
	const file = ".ng/trackers/fake/api.toml"
	mirror := monorepo().Mirror(mirrorsDir)
	w := newWorld()
	w.tracker.TrackersRead = map[string]ng.FilesRead{mirror: {TooLarge: []string{file}}}

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Detail != ng.FileTooLarge(file).Error() || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v with calls %q, want %s refused and nothing made", result.Diagnostics, err, w.docker.Calls, file)
	}

	w.tracker.TrackersRead = map[string]ng.FilesRead{mirror: {NotFiles: []string{file}}}
	if result, err = w.start().Run(t.Context(), StartInput{Request: ticketRequest()}); err != nil || result.Failed() {
		t.Errorf("Run() with a link = %+v, %v, want it started", result, err)
	}
}

func summaries(result StartResult) []string {
	var got []string
	for _, problem := range result.Diagnostics {
		got = append(got, problem.Summary)
	}
	return got
}
