package ng

import (
	"slices"
	"strconv"
)

// OutsideServiceRepo is why a run that names no repo cannot tell whose service it is asked for: it runs in no checkout,
// or in the one at top, whose origin names no repo. containers are those of every service of the name.
func OutsideServiceRepo(service, top string, containers []AgentContainer) Diagnostic {
	summary := "ng cannot tell which repo's " + service + " you mean, since this folder is in no repo"
	if top != "" {
		summary = "ng cannot tell which repo's " + service + " you mean, since " + Printable(top) + " has no origin that names one"
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  summary,
		Detail:   runningFor(containers),
		Fix:      "run this in the repo's folder, or pass " + string(repoFlag) + " <owner>/<name>",
	}
}

// PickRunningRepo is the repo asked names among those containers, which are every service's of the name, are of, or why it names none or several.
func PickRunningRepo(asked, service string, containers []AgentContainer) (Repo, *Diagnostic) {
	repo, refused := findNamed(asked, serviceRepos(containers), repoFlag)
	if refused != nil && refused.Reason == ReasonNotFound {
		refused = &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  strconv.Quote(asked) + " has no " + service,
			Detail:   runningFor(containers),
		}
	}
	return repo, refused
}

// PickCheckoutRepo is the repo asked names among those whose checkouts were read, or why it names none or several.
func PickCheckoutRepo(asked, service string, repos []RepoServices) (Repo, *Diagnostic) {
	var origins []Repo
	for _, r := range repos {
		if r.Origin != nil {
			origins = append(origins, *r.Origin)
		}
	}
	repo, refused := findNamed(asked, origins, repoFlag)
	if refused != nil && refused.Reason == ReasonNotFound {
		refused = &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "no checkout of " + strconv.Quote(asked) + " here or below defines " + service,
			Detail:   "a service is started from its folder in a checkout",
			Fix:      "run this in a checkout of that repo",
		}
	}
	return repo, refused
}

// runningFor lists the repos whose service runs, among containers.
func runningFor(containers []AgentContainer) string {
	running := serviceRepos(slices.DeleteFunc(slices.Clone(containers), func(c AgentContainer) bool { return !c.State.Up() }))
	return "it is running for: " + repoNames(running)
}

// serviceRepos is the repo of each service's container among containers, by name.
func serviceRepos(containers []AgentContainer) []Repo {
	var repos []Repo
	for _, container := range containers {
		if service, ok := ServiceFromLabels(container.Labels); ok {
			repos = append(repos, service.Repo)
		}
	}
	slices.SortFunc(repos, Repo.Compare)
	return slices.CompactFunc(repos, Repo.Is)
}
