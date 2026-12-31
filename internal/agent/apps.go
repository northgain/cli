package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// AppFiles reads the services an app uses from its app.toml.
type AppFiles interface {
	AppServices(repo ng.Repo, file ng.RepoFile) (ng.ServiceMappings, error)
}

// checkApps relies on the start having fetched each repo's mirror.
func (s Start) checkApps(ctx context.Context, repos []ng.Repo) ([]ng.Diagnostic, error) {
	var problems []ng.Diagnostic
	for _, repo := range repos {
		read, err := s.Tickets.Git.ReadFiles(ctx, repo.Mirror(s.Tickets.Dir), ng.AppPathspec)
		unread, err := failedWith(ctx, err, ng.Diagnostic{
			Severity: ng.SeverityError,
			Summary:  "ng could not read the " + ng.AppSettingsName + " files of " + ng.Printable(repo.Name),
			Fix:      "ng setup",
		})
		if err != nil {
			return nil, err
		}
		if unread != nil {
			problems = append(problems, *unread)
			continue
		}
		_, refused := ng.ReadApps(repo, read, s.Apps.AppServices)
		problems = append(problems, refused...)
	}
	return problems, nil
}
