package config

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/northgain/cli/internal/ng"
)

// AddRepo adds a [[repos]] table for url to the end of the settings file, and changes no other line.
// A repo the file already lists, by any of its addresses, changes nothing. The file must be there and readable.
func (f Files) AddRepo(ctx context.Context, url string) error {
	repo, err := ng.ParseRepo(url)
	if err != nil {
		return fmt.Errorf("add the repo: its address %w", err)
	}
	return f.editLines(ctx, "add the repo", func(s *settings) []keyLine {
		listed, err := s.repos()
		if err != nil || slices.ContainsFunc(listed, func(r ng.Repo) bool { return r.Name == repo.Name }) {
			return nil
		}
		s.Repos = append(slices.Clone(s.Repos), repoSettings{URL: url})
		return []keyLine{{line: "\n[[" + reposTable + "]]\nurl = " + strconv.Quote(url) + "\n"}}
	})
}
