package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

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

func databaseFrom(service string) ng.ServiceMappings {
	return ng.ServiceMappings{service: {"url": "DATABASE_URL"}}
}

func TestStart_TwoReposMayPutDifferentValuesInOneVariable(t *testing.T) {
	w := newWorld()
	withWeb(w)
	withApps(w, monorepo(), map[string]ng.ServiceMappings{".ng/app.toml": databaseFrom("postgres-18")})
	withApps(w, webRepo(), map[string]ng.ServiceMappings{".ng/app.toml": databaseFrom("postgres-19")})

	result, err := w.start().Run(t.Context(), StartInput{Request: ticketRequest()})

	if err != nil || result.Failed() || !result.Created {
		t.Errorf("Run() = %+v, %v, want it started", result, err)
	}
}

func TestStart_EveryAppNgCannotUseInEveryRepoIsReportedBeforeAnythingIsMade(t *testing.T) {
	for name, asked := range map[string]ng.StartRequest{
		"on a ticket":                     ticketRequest(),
		"on a name with another main one": {Target: "scratch", Kind: "worker", Main: "web"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			withWeb(w)
			withApps(w, monorepo(), map[string]ng.ServiceMappings{"a/.ng/app.toml": databaseFrom("postgres-18"), "b/.ng/app.toml": databaseFrom("postgres-19")})
			w.tracker.Unread = map[string]ng.FilesRead{monorepo().Mirror(mirrorsDir): {NotFiles: []string{"link/.ng/app.toml"}}}
			w.tracker.RepoFiles[webRepo().Mirror(mirrorsDir)] = []ng.RepoFile{{Path: ".ng/app.toml"}}

			result, err := w.start().Run(t.Context(), StartInput{Request: asked})

			var got []string
			for _, problem := range result.Diagnostics {
				got = append(got, problem.Summary)
			}
			slices.Sort(got)
			want := []string{
				"apps of github.com/northgain/monorepo put different values in DATABASE_URL",
				"ng cannot use github.com/northgain/monorepo/link/.ng/app.toml",
				"ng cannot use github.com/northgain/web/.ng/app.toml",
			}
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("Run() reported %q, %v, want %q", got, err, want)
			}
			if len(w.docker.Calls) != 0 || slices.Contains(w.tracker.Calls, "start fake api-42") {
				t.Errorf("calls = %q and %q, want nothing made and no tracker told", w.docker.Calls, w.tracker.Calls)
			}
		})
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
		Fix:     "ng setup",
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
