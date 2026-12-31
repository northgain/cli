package ng

import (
	"slices"
	"strconv"
)

// OutsideServiceRepo is why a run that names no repo cannot tell whose service it is asked for: it runs in no checkout,
// or in the one at top, whose origin names no repo or, for problem, could not be read. containers are those of every service of the name.
func OutsideServiceRepo(service, top, problem string, containers []AgentContainer) Diagnostic {
	reason, why, detail := ReasonNotFound, "this folder is in no repo", runningFor(containers)
	fix := "run this in the repo's folder, or pass " + string(repoFlag) + " <owner>/<name>"
	switch {
	case problem != "":
		why, detail = "git could not read the origin of "+Printable(top), Printable(problem)+"; "+detail
		reason, fix = ReasonCheckFailed, "mend what git says, then run this again; a stop can pass "+string(repoFlag)+" <owner>/<name> instead"
	case top != "":
		why = Printable(top) + " has no origin that names one"
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   reason,
		Summary:  "ng cannot tell which repo's " + service + " you mean, since " + why,
		Detail:   detail,
		Fix:      fix,
	}
}

// PickRunningRepo is the repo asked names among those containers, which are every service's of the name, are of, or why it names none or several.
func PickRunningRepo(asked, service string, containers []AgentContainer) (Repo, *Diagnostic) {
	repos := serviceRepos(containers)
	if len(calledBy(asked, repos)) == 0 {
		return Repo{}, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  strconv.Quote(asked) + " has no " + service,
			Detail:   runningFor(containers),
			Fix:      "pass " + string(repoFlag) + " with the repo whose " + service + " you mean",
		}
	}
	return findNamed(asked, repos, repoFlag)
}

// PickCheckoutRepo is the repo asked names among those whose checkouts were read, or why it names none or several.
func PickCheckoutRepo(asked, service string, repos []RepoServices) (Repo, *Diagnostic) {
	var origins []Repo
	for _, r := range repos {
		if r.Origin != nil {
			origins = append(origins, *r.Origin)
		}
	}
	if len(calledBy(asked, origins)) == 0 {
		return Repo{}, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "no checkout of " + strconv.Quote(asked) + " here or below defines " + service,
			Detail:   "a service is started from its folder in a checkout",
			Fix:      "run this in a checkout of that repo, in the folder that holds .ng/services/" + service + "/ or one above it",
		}
	}
	return findNamed(asked, origins, repoFlag)
}

func runningFor(containers []AgentContainer) string {
	running := serviceRepos(slices.DeleteFunc(slices.Clone(containers), func(c AgentContainer) bool { return !c.State.Up() }))
	return "it is running for: " + repoNames(running)
}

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
