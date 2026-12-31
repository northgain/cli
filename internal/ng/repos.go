package ng

import (
	"slices"
	"strconv"
	"strings"
)

// Where an agent finds its repos' mirrors, read-only: its first repo's is FirstMirror, and each other's a numbered folder of OtherMirrors.
// ng-base lets git read these paths alone.
const (
	FirstMirror  = "/mirror"
	OtherMirrors = "/mirrors"
)

// Clone is one repo an agent clones, and where in its container.
type Clone struct {
	Repo Repo
	// Mirror is where the repo's mirror is mounted, read-only.
	Mirror string
	Dir    string
}

// HasRepo says whether the agent clones any repo.
func (a Agent) HasRepo() bool { return len(a.Repos) > 0 }

// mainPickable says whether the agent's main repo is the one the user picked, if any: only an agent on a name with several has no other.
func (a Agent) mainPickable() bool { return !a.OnTicket && len(a.Repos) > 1 }

// MainRepo is the repo the agent's harness starts in: its ticket's, the one the user picked, or the only one it clones.
// An agent on a name with several and none picked has none, since none of them is favoured.
func (a Agent) MainRepo() (Repo, bool) {
	if !a.HasRepo() || (a.mainPickable() && !a.MainPicked) {
		return Repo{}, false
	}
	return a.Repos[0], true
}

// home is the agent's own folder: its one repo's clone, or the folder that holds each of several.
func (a Agent) home() string {
	return AgentHome + "/" + a.Target
}

// Dir is where the agent's harness runs, in its container: its main repo's clone, or its own folder when it has none.
func (a Agent) Dir() string {
	if _, has := a.MainRepo(); has {
		return a.Clones()[0].Dir
	}
	return a.home()
}

// Clones is every repo the agent clones and where. They follow from its labels alone, so a later start finds each clone where an earlier one put it.
func (a Agent) Clones() []Clone {
	repos := a.Repos
	clones := make([]Clone, 0, len(repos))
	for i, repo := range repos {
		clone := Clone{Repo: repo, Mirror: FirstMirror, Dir: a.home()}
		if i > 0 {
			clone.Mirror = OtherMirrors + "/" + strconv.Itoa(i+1)
		}
		if len(repos) > 1 {
			clone.Dir += "/" + folderOf(repo, repos)
		}
		clones = append(clones, clone)
	}
	return clones
}

// folderOf is the repo's own name, or its whole name when another of repos shares it.
// No repo's name holds a +, so no two repos share a folder.
func folderOf(repo Repo, repos []Repo) string {
	sharing := 0
	for _, other := range repos {
		if strings.EqualFold(other.short(), repo.short()) {
			sharing++
		}
	}
	if sharing > 1 {
		return strings.ReplaceAll(repo.Name, "/", "+")
	}
	return repo.short()
}

// RepoPick is how a choice picks among the listed repos.
type RepoPick int

// The ways to pick. ReposUnsaid leaves the pick to the next level down: a start's to default_repos, and default_repos's to every listed repo.
const (
	ReposUnsaid RepoPick = iota
	ReposAll
	ReposNone
	ReposNamed
)

// RepoChoice is which of the listed repos a new agent clones beside its ticket's.
type RepoChoice struct {
	Pick RepoPick
	// Names names each repo to clone when Pick is ReposNamed.
	Names []string
}

// repoSource is where a repo's name was written, for the words of a refusal: a flag, which a refusal names, or default_repos.
type repoSource string

const (
	repoFlag     repoSource = "--repo"
	mainFlag     repoSource = "--main"
	defaultRepos repoSource = "default_repos"
)

// pick is each repo of listed the choice means, in the order they are listed. from is where its names were written.
func (c RepoChoice) pick(listed []Repo, from repoSource) ([]Repo, *Diagnostic) {
	switch c.Pick {
	case ReposUnsaid, ReposAll:
		return listed, nil
	case ReposNone:
		return nil, nil
	case ReposNamed:
	default:
		panic("ng: unknown RepoPick")
	}
	var meant []Repo
	for _, name := range c.Names {
		repo, refused := findNamed(name, listed, from)
		if refused != nil {
			return nil, refused
		}
		meant = append(meant, repo)
	}
	return slices.DeleteFunc(slices.Clone(listed), func(repo Repo) bool { _, is := FindRepo(meant, repo); return !is }), nil
}

// calledBy is each of repos the user may mean by name: the one it names whole, or else every one it shortens.
func calledBy(name string, repos []Repo) []Repo {
	var found []Repo
	for _, repo := range repos {
		if strings.EqualFold(name, repo.Name) {
			return []Repo{repo}
		}
		if repo.shortened(name) {
			found = append(found, repo)
		}
	}
	return found
}

// findNamed is the one of repos that name calls, or why it calls none or several, with the fix for where from says it was written.
func findNamed(name string, repos []Repo, from repoSource) (Repo, *Diagnostic) {
	found := calledBy(name, repos)
	if len(found) == 1 {
		return found[0], nil
	}
	ambiguous := len(found) > 1
	refused := Diagnostic{Severity: SeverityError}
	if ambiguous {
		refused.Reason, refused.Summary, refused.Detail = ReasonUnusable, strconv.Quote(name)+" names more than one repo", "it may be any of: "+repoNames(found)
	} else {
		refused.Reason, refused.Summary, refused.Detail = ReasonNotFound, strconv.Quote(name)+" is not one of the repos ng works on", "ng works on: "+repoNames(repos)
	}
	switch from {
	case repoFlag, mainFlag:
		refused.Fix = "ng repo add <url>"
		if ambiguous {
			refused.Fix = "name it whole, such as " + string(from) + " " + found[0].Name
		}
	case defaultRepos:
		refused.Summary = "default_repos in config.toml: " + refused.Summary
		refused.Fix = "ng repo add <url>, or take the name out of default_repos in config.toml"
		if ambiguous {
			refused.Fix = "name it whole in default_repos in config.toml, such as " + strconv.Quote(found[0].Name)
		}
	default:
		panic("ng: unknown repoSource")
	}
	return Repo{}, &refused
}

// mainOf is the repo of picked that name calls, for agent, new and on a name, to start in.
func mainOf(agent Agent, name string, picked, listed []Repo) (Repo, *Diagnostic) {
	repo, refused := findOwn(name, picked, listed, mainFlag)
	if refused != nil {
		return Repo{}, refused
	}
	if _, has := FindRepo(picked, repo); !has {
		fix := agent.StartCommand()
		for _, other := range append(slices.Clone(picked), repo) {
			fix += " --repo " + other.Name
		}
		return Repo{}, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "The main repo, " + repo.Name + ", is not one of the repos picked",
			Detail:   "the agent clones " + repoNames(picked),
			Fix:      fix + " --main " + repo.Name,
		}
	}
	return repo, nil
}

// mainOnTicket refuses a main repo for an agent on a ticket, whose ticket's repo is its main repo.
// ticketRepo is nil for an agent made on a ticket before agents cloned.
func mainOnTicket(agent Agent, ticketRepo *Repo) *Diagnostic {
	detail := "its main repo is always its ticket's"
	if ticketRepo != nil {
		detail += ", " + ticketRepo.Name
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "An agent on a ticket cannot be given a main repo",
		Detail:   detail,
		Fix:      agent.StartCommand(),
	}
}

// findOwn is the repo name calls, matched to own first: an agent's repos, or those picked for it,
// so a start is not refused for a repo listed beside them, or once the listed repos change.
// A name two of own share stays refused, since the listed repos may no longer hold the one meant.
func findOwn(name string, own, listed []Repo, from repoSource) (Repo, *Diagnostic) {
	if repo, refused := findNamed(name, own, from); refused == nil || refused.Reason != ReasonNotFound {
		return repo, refused
	}
	return findNamed(name, listed, from)
}

// refuseOtherMain refuses a start that names another main repo than existing has.
func refuseOtherMain(name string, existing Agent, listed []Repo) *Diagnostic {
	if name == "" {
		return nil
	}
	main, has := existing.MainRepo()
	if existing.OnTicket {
		var ticketRepo *Repo
		if has {
			ticketRepo = &main
		}
		return mainOnTicket(existing, ticketRepo)
	}
	repo, refused := findOwn(name, existing.Repos, listed, mainFlag)
	if refused != nil {
		return refused
	}
	if has && repo.Is(main) {
		return nil
	}
	detail := "it has no main repo"
	if has {
		detail = "its main repo is " + main.Name
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  existing.Named() + " already exists with another main repo",
		Detail:   detail + ", and an agent keeps the main repo it started with",
		Fix:      existing.RemoveCommand() + ", then start it again",
	}
}

// withMain puts the main repo, a ticket's or the one the user picked, before those picked; a ticket's is cloned whatever is picked.
// main is nil for an agent on a name with none picked.
func withMain(main *Repo, picked []Repo) []Repo {
	var repos []Repo
	if main != nil {
		repos = append(repos, *main)
	}
	for _, repo := range picked {
		if _, has := FindRepo(repos, repo); !has {
			repos = append(repos, repo)
		}
	}
	return repos
}

// reposOf is the repos a new agent clones. The refusal has no fix, since only its caller knows the command to run.
func reposOf(main *Repo, picked []Repo) ([]Repo, *Diagnostic) {
	repos := withMain(main, picked)
	if len(repos) == 0 {
		return nil, nil
	}
	for _, repo := range repos[1:] {
		if repo.Site != repos[0].Site {
			return repos, &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "One agent cannot clone both " + repos[0].Name + " and " + repo.Name,
				Detail:   "they are on different servers, and an agent holds the git token of one",
			}
		}
	}
	return repos, nil
}

// refuseOthers refuses a start that names other repos than existing cloned.
// Every repo is never refused, as a start that leaves the repos unsaid is not: an agent keeps its repos, whatever is listed now.
func (c RepoChoice) refuseOthers(existing Agent, listed []Repo) *Diagnostic {
	switch c.Pick {
	case ReposUnsaid, ReposAll:
		return nil
	case ReposNone, ReposNamed:
	default:
		panic("ng: unknown RepoPick")
	}
	cloned := existing.Repos
	var picked []Repo
	for _, name := range c.Names {
		repo, refused := findOwn(name, cloned, listed, repoFlag)
		if refused != nil {
			return refused
		}
		picked = append(picked, repo)
	}
	var main *Repo
	if existing.OnTicket && existing.HasRepo() {
		main = &cloned[0]
	}
	wanted := withMain(main, picked)
	other := func(repo Repo) bool { _, has := FindRepo(cloned, repo); return !has }
	if len(wanted) == len(cloned) && !slices.ContainsFunc(wanted, other) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  existing.Named() + " already exists with other repos",
		Detail:   "it cloned " + repoNames(cloned) + ", and an agent keeps the repos it started with",
		Fix:      existing.StartCommand(),
	}
}

// RepoDefaults is each listed repo a new agent clones when its start leaves the repos unsaid, or why default_repos cannot be used.
func (s StartSettings) RepoDefaults() ([]Repo, *Diagnostic) {
	return s.DefaultRepos.pick(s.Repos, defaultRepos)
}

// pickRepos is each listed repo a new agent clones beside its ticket's. default_repos is read only when the start leaves the repos unsaid, so a flag gets round a bad one.
func (s StartSettings) pickRepos(asked RepoChoice) ([]Repo, *Diagnostic) {
	if asked.Pick == ReposUnsaid {
		return s.RepoDefaults()
	}
	return asked.pick(s.Repos, repoFlag)
}
