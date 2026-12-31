package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// AppFiles reads the services an app uses from its app.toml.
type AppFiles interface {
	AppServices(repo ng.Repo, file ng.RepoFile) (ng.ServiceMappings, error)
}

// readApps reads every app.toml of each of repos from its mirror, which the start has already fetched, reporting every one ng cannot use.
func (s Start) readApps(ctx context.Context, repos []ng.Repo) ([]ng.RepoApps, []ng.Diagnostic, error) {
	var (
		found    []ng.RepoApps
		problems []ng.Diagnostic
	)
	for _, repo := range repos {
		read, err := s.Tickets.Git.ReadFiles(ctx, repo.Mirror(s.Tickets.Dir), ng.AppPathspec)
		refused, err := failedWith(ctx, err, ng.Diagnostic{
			Severity: ng.SeverityError,
			Summary:  "ng could not read the " + ng.AppSettingsName + " files of " + ng.Printable(repo.Name),
		})
		if err != nil {
			return nil, nil, err
		}
		apps, unusable := ng.ReadApps(repo, read, s.Apps.AppServices)
		found, problems = append(found, apps), append(append(problems, listed(refused)...), unusable...)
	}
	return found, problems, nil
}
