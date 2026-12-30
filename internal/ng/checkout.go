package ng

import (
	"slices"
	"strconv"
	"strings"
)

// Checkout is the repos an agent clones, and the branch it works on in each. An agent on a ticket has its ticket's repo first.
type Checkout struct {
	Repos  []Repo
	Branch string
}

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
func (a Agent) HasRepo() bool { return len(a.Checkout.Repos) > 0 }

// MainRepo is the repo the agent's harness starts in: its ticket's, or the only one it clones.
// An agent on a name with several has none, since none of them is favoured.
func (a Agent) MainRepo() (Repo, bool) {
	if !a.HasRepo() || (len(a.Checkout.Repos) > 1 && !a.OnTicket) {
		return Repo{}, false
	}
	return a.Checkout.Repos[0], true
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
	repos := a.Checkout.Repos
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

// repoSource is where a start's repo names were written, for the words of a refusal.
type repoSource int

const (
	repoFlag repoSource = iota
	defaultRepos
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

// findNamed is the one repo of repos that name names, or why it names none or several, with the fix for where from says it was written.
func findNamed(name string, repos []Repo, from repoSource) (Repo, *Diagnostic) {
	var found []Repo
	for _, repo := range repos {
		if strings.EqualFold(name, repo.Name) {
			return repo, nil
		}
		if repo.shortened(name) {
			found = append(found, repo)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	refused := Diagnostic{Severity: SeverityError, Reason: ReasonNotFound}
	refused.Summary, refused.Detail = strconv.Quote(name)+" is not one of the repos ng works on", "ng works on: "+repoNames(repos)
	if len(found) > 1 {
		refused.Reason = ReasonUnusable
		refused.Summary, refused.Detail = strconv.Quote(name)+" names more than one repo", "it may be any of: "+repoNames(found)
	}
	ambiguous := refused.Reason == ReasonUnusable
	switch from {
	case repoFlag:
		refused.Fix = "ng repo add <url>"
		if ambiguous {
			refused.Fix = "name it whole, such as --repo " + found[0].Name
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

// withMain puts a ticket's own repo before those picked, since it is cloned whatever is picked. main is nil for an agent on a name.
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

// checkoutOf is what a new agent clones, all on branch. The refusal has no fix, since only its caller knows the command to run.
func checkoutOf(main *Repo, picked []Repo, branch string) (Checkout, *Diagnostic) {
	repos := withMain(main, picked)
	if len(repos) == 0 {
		return Checkout{}, nil
	}
	for _, repo := range repos[1:] {
		if repo.Site != repos[0].Site {
			return Checkout{Repos: repos}, &Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "One agent cannot clone both " + repos[0].Name + " and " + repo.Name,
				Detail:   "they are on different servers, and an agent holds the git token of one",
			}
		}
	}
	return Checkout{Repos: repos, Branch: branch}, nil
}

// refuseOthers refuses a start that names other repos than existing cloned.
// A name is matched to the agent's own repos first, so a start that worked is not refused once the listed repos change.
// Every repo is never refused, for the same reason: the agent took every repo listed when it started.
func (c RepoChoice) refuseOthers(existing Agent, listed []Repo) *Diagnostic {
	switch c.Pick {
	case ReposUnsaid, ReposAll:
		return nil
	case ReposNone, ReposNamed:
	default:
		panic("ng: unknown RepoPick")
	}
	cloned := existing.Checkout.Repos
	var picked []Repo
	for _, name := range c.Names {
		repo, refused := findNamed(name, cloned, repoFlag)
		if refused != nil {
			if repo, refused = findNamed(name, listed, repoFlag); refused != nil {
				return refused
			}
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
