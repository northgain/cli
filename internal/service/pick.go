package service

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// pick fills in the result's service: its repo, then for a start its one copy in the checkouts of that repo, whose script it hands back.
// It reports false when the run was refused.
func (s Services) pick(ctx context.Context, checkout Checkout, r run, result *Result) (script []byte, picked bool, err error) {
	var repo ng.Repo
	var repos []ng.RepoServices
	var refused *ng.Diagnostic
	if r.Repo == "" {
		if repo, refused, err = s.folderRepo(ctx, checkout, r); err != nil || refused != nil {
			result.Diagnostics = listed(refused)
			return nil, false, err
		}
	}
	if r.Kind.starts() {
		if repos, result.Diagnostics, err = checkout.services(ctx, r.Dir); err != nil {
			return nil, false, err
		}
	}
	if r.Repo != "" {
		if repo, refused, err = s.namedRepo(ctx, r, repos); err != nil || refused != nil {
			result.Diagnostics = append(result.Diagnostics, listed(refused)...)
			return nil, false, err
		}
	}
	result.Service.Repo = repo
	if !r.Kind.starts() {
		return nil, true, nil
	}
	of := ng.ServicesOf(repos, repo)
	found, refused, ok := ng.PickServiceCopy(of.Reads, of.Unread, r.Name)
	switch {
	case !ok:
		return nil, false, ng.NameError{
			What: "a service " + repo.Path() + " defines here", Name: r.Name, Valid: ng.ServiceNames(of.Reads), Looked: []string{r.Dir},
			Empty: "no .ng/services/<name>/ folder of it is here or below: run this in a checkout that defines one",
		}
	case refused != nil:
		result.Diagnostics = append(result.Diagnostics, *refused)
		return nil, false, nil
	}
	result.Service, result.From = found.Service, found.Where
	result.Service.Repo = repo
	return found.Script, true, nil
}

// folderRepo is the repo of the checkout the run's folder is in, or the refusal of a run outside one.
func (s Services) folderRepo(ctx context.Context, checkout Checkout, r run) (ng.Repo, *ng.Diagnostic, error) {
	top, err := checkout.Tree.CheckoutTop(ctx, r.Dir)
	if err != nil {
		return ng.Repo{}, nil, fmt.Errorf("find the repo of this folder: %w", err)
	}
	var problem string
	if top != "" {
		origin, _, err := checkout.Git.CheckoutOrigin(ctx, top)
		switch {
		case ctx.Err() != nil:
			return ng.Repo{}, nil, fmt.Errorf("find the repo of this folder: %w", ctx.Err())
		case err != nil:
			problem = err.Error()
		default:
			if repo := ng.OriginRepo(origin); repo != nil {
				return *repo, nil, nil
			}
		}
	}
	containers, err := s.containers(ctx, r.Name)
	if err != nil {
		return ng.Repo{}, nil, err
	}
	refused := ng.OutsideServiceRepo(r.Name, top, problem, containers)
	return ng.Repo{}, &refused, nil
}

// namedRepo is the repo the user named: for a start, one of repos, whose checkouts were read, and for a stop, one with a container of the service.
func (s Services) namedRepo(ctx context.Context, r run, repos []ng.RepoServices) (ng.Repo, *ng.Diagnostic, error) {
	if r.Kind.starts() {
		repo, refused := ng.PickCheckoutRepo(r.Repo, r.Name, repos)
		return repo, refused, nil
	}
	containers, err := s.containers(ctx, r.Name)
	if err != nil {
		return ng.Repo{}, nil, err
	}
	repo, refused := ng.PickRunningRepo(r.Repo, r.Name, containers)
	return repo, refused, nil
}

func (s Services) containers(ctx context.Context, name string) ([]ng.AgentContainer, error) {
	containers, err := s.Docker.ServiceContainers(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	return containers, nil
}

// services reads what the checkouts in dir and below hold of services, by repo, and warns of each checkout git could not place, whose copies are left out.
func (c Checkout) services(ctx context.Context, dir string) ([]ng.RepoServices, []ng.Diagnostic, error) {
	found, err := c.Tree.NgFiles(ctx, dir)
	if err != nil {
		return nil, nil, fmt.Errorf("read the services: %w", err)
	}
	var warnings []ng.Diagnostic
	checkouts := make([]ng.CheckoutChecked, 0, len(found.Checkouts))
	for _, files := range found.Checkouts {
		read := ng.CheckoutChecked{CheckoutFiles: files, Services: ng.ServiceReads(files.RepoFiles, c.Settings.Service)}
		if read.NeedsOrigin(found.Unread) {
			origin, _, err := c.Git.CheckoutOrigin(ctx, files.Top)
			read = read.Placed(origin, err)
		}
		checkouts = append(checkouts, read)
		warnings = append(warnings, listed(read.Unplaced())...)
	}
	// A git run a cancel cut short looks like a checkout git could not place.
	if err := ctx.Err(); err != nil {
		return nil, nil, fmt.Errorf("read the services: %w", err)
	}
	return ng.ServicesByRepo(checkouts, found.Unread), warnings, nil
}
