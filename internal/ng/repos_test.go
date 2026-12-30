package ng

import (
	"reflect"
	"slices"
	"testing"
)

func repoNamed(name string) Repo {
	return Repo{URL: "https://" + name, Name: name, Site: "https://" + Repo{Name: name}.Host()}
}

func TestAgent_ClonesAndWhereItsHarnessStarts(t *testing.T) {
	cli, web := repoNamed("github.com/northgain/cli"), repoNamed("github.com/northgain/web")
	otherCLI := repoNamed("github.com/acme/cli")
	tests := []struct {
		name     string
		repos    []Repo
		onTicket bool
		main     bool
		want     []Clone
		wantDir  string
		wantMain Repo
	}{
		{name: "no repo starts in the agent's own folder", want: []Clone{}, wantDir: "/home/agent/ng-7"},
		{
			name: "one repo is the agent's own folder", repos: []Repo{cli},
			want:    []Clone{{Repo: cli, Mirror: "/mirror", Dir: "/home/agent/ng-7"}},
			wantDir: "/home/agent/ng-7", wantMain: cli,
		},
		{
			name: "several on a ticket start in the ticket's", repos: []Repo{cli, web}, onTicket: true,
			want:    []Clone{{Repo: cli, Mirror: "/mirror", Dir: "/home/agent/ng-7/cli"}, {Repo: web, Mirror: "/mirrors/2", Dir: "/home/agent/ng-7/web"}},
			wantDir: "/home/agent/ng-7/cli", wantMain: cli,
		},
		{
			name: "several on a name start above them", repos: []Repo{cli, web},
			want:    []Clone{{Repo: cli, Mirror: "/mirror", Dir: "/home/agent/ng-7/cli"}, {Repo: web, Mirror: "/mirrors/2", Dir: "/home/agent/ng-7/web"}},
			wantDir: "/home/agent/ng-7",
		},
		{
			name: "several on a name with a main repo start in it", repos: []Repo{web, cli}, main: true,
			want:    []Clone{{Repo: web, Mirror: "/mirror", Dir: "/home/agent/ng-7/web"}, {Repo: cli, Mirror: "/mirrors/2", Dir: "/home/agent/ng-7/cli"}},
			wantDir: "/home/agent/ng-7/web", wantMain: web,
		},
		{
			name: "two repos of one name are told apart by their whole names", repos: []Repo{cli, otherCLI},
			want: []Clone{
				{Repo: cli, Mirror: "/mirror", Dir: "/home/agent/ng-7/github.com+northgain+cli"},
				{Repo: otherCLI, Mirror: "/mirrors/2", Dir: "/home/agent/ng-7/github.com+acme+cli"},
			},
			wantDir: "/home/agent/ng-7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := Agent{Target: "ng-7", OnTicket: tt.onTicket, Repos: tt.repos, MainPicked: tt.main}

			clones, dir := agent.Clones(), agent.Dir()
			main, _ := agent.MainRepo()

			if !slices.Equal(clones, tt.want) || dir != tt.wantDir || main != tt.wantMain {
				t.Errorf("clones %+v, in %s, main %+v,\nwant %+v, in %s, main %+v", clones, dir, main, tt.want, tt.wantDir, tt.wantMain)
			}
		})
	}
}

func TestPlanStart_NewAgentClonesTheReposPicked(t *testing.T) {
	cli, web, otherWeb := repoNamed("github.com/northgain/cli"), repoNamed("github.com/northgain/web"), repoNamed("github.com/acme/web")
	api := repoNamed("gitlab.com/northgain/api")
	onCLI := &TicketLookup{
		Prefixes: TrackerIndex{Winners: map[string]TrackerFile{"ng": {Tracker: "github", Prefix: "ng"}}},
		Ticket:   &TicketDetails{Repo: cli},
	}
	tests := []struct {
		name     string
		listed   []Repo
		defaults RepoChoice
		choice   RepoChoice
		main     string
		lookup   *TicketLookup
		want     []Repo
		// marked means the plan marks the first repo as the main one the user picked.
		marked bool
		// refused is the summary of what refuses the start.
		refused string
	}{
		{name: "a name gets every repo", listed: []Repo{cli, web}, want: []Repo{cli, web}},
		{name: "a repo by its own name", listed: []Repo{cli, web}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"WEB"}}, want: []Repo{web}},
		{name: "a repo by its path", listed: []Repo{web, otherWeb}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"acme/web"}}, want: []Repo{otherWeb}},
		{name: "a repo by its address", listed: []Repo{cli, web}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"git@github.com:northgain/web.git"}}, want: []Repo{web}},
		{name: "several are cloned in the order they are listed", listed: []Repo{cli, web}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"web", "cli"}}, want: []Repo{cli, web}},
		{name: "no repo", listed: []Repo{cli}, choice: RepoChoice{Pick: ReposNone}},
		{name: "none listed"},
		{name: "a ticket's repo is first", listed: []Repo{web, cli}, lookup: onCLI, want: []Repo{cli, web}},
		{name: "a ticket's repo is cloned when another is picked", listed: []Repo{web, cli}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, lookup: onCLI, want: []Repo{cli, web}},
		{name: "a ticket's repo is cloned when none is picked", listed: []Repo{web, cli}, choice: RepoChoice{Pick: ReposNone}, lookup: onCLI, want: []Repo{cli}},
		{name: "a repo ng does not work on", listed: []Repo{cli}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, refused: `"web" is not one of the repos ng works on`},
		{name: "a name two repos share", listed: []Repo{web, otherWeb}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, refused: `"web" names more than one repo`},
		{name: "repos on two servers", listed: []Repo{cli, api}, refused: "One agent cannot clone both github.com/northgain/cli and gitlab.com/northgain/api"},
		{name: "a name gets only the repos default_repos names", listed: []Repo{cli, web}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, want: []Repo{cli}},
		{name: "an empty default_repos means no repo", listed: []Repo{cli, web}, defaults: RepoChoice{Pick: ReposNone}},
		{name: "every repo asked for over default_repos", listed: []Repo{cli, web}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, choice: RepoChoice{Pick: ReposAll}, want: []Repo{cli, web}},
		{name: "a repo asked for over default_repos", listed: []Repo{cli, web}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, want: []Repo{web}},
		{name: "no repo asked for over default_repos", listed: []Repo{cli, web}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, choice: RepoChoice{Pick: ReposNone}},
		{name: "a ticket's repo is cloned whatever default_repos names", listed: []Repo{web, cli}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, lookup: onCLI, want: []Repo{cli, web}},
		{name: "a ticket's repo is cloned when default_repos is empty", listed: []Repo{web, cli}, defaults: RepoChoice{Pick: ReposNone}, lookup: onCLI, want: []Repo{cli}},
		{name: "default_repos names a repo ng does not work on", listed: []Repo{cli}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, refused: `default_repos in config.toml: "web" is not one of the repos ng works on`},
		{name: "default_repos names a repo two repos share", listed: []Repo{web, otherWeb}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, refused: `default_repos in config.toml: "web" names more than one repo`},
		{name: "a repo asked for gets round a bad default_repos", listed: []Repo{cli}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, want: []Repo{cli}},
		{
			name: "a main repo among those default_repos names", listed: []Repo{cli, web, otherWeb}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"cli", "northgain/web"}}, main: "northgain/web",
			want: []Repo{web, cli}, marked: true,
		},
		{name: "a main repo default_repos leaves out", listed: []Repo{cli, web}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, main: "web", refused: "The main repo, github.com/northgain/web, is not one of the repos picked"},
		{name: "a main repo does not get round a bad default_repos", listed: []Repo{cli, web}, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"api"}}, main: "cli", refused: `default_repos in config.toml: "api" is not one of the repos ng works on`},
		{name: "a name's main repo is cloned first", listed: []Repo{cli, web}, main: "web", want: []Repo{web, cli}, marked: true},
		{
			name: "a main repo among those picked", listed: []Repo{cli, web, otherWeb}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"northgain/web", "cli"}}, main: "northgain/web",
			want: []Repo{web, cli}, marked: true,
		},
		{name: "a main repo that is the only one needs no mark", listed: []Repo{cli}, main: "cli", want: []Repo{cli}},
		{name: "a main repo not picked", listed: []Repo{cli, web}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, main: "web", refused: "The main repo, github.com/northgain/web, is not one of the repos picked"},
		{
			name: "a main repo by a short name only one of those picked has", listed: []Repo{web, otherWeb, cli}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"northgain/web", "cli"}}, main: "web",
			want: []Repo{web, cli}, marked: true,
		},
		{name: "a main repo on a ticket, though not picked", listed: []Repo{web, cli}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, main: "web", lookup: onCLI, refused: "An agent on a ticket cannot be given a main repo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}, Repos: tt.listed, DefaultRepos: tt.defaults, Git: GitIdentity{Name: "Dev", Email: "dev@example.com"}}
			asked := StartRequest{Target: "idea", Kind: "worker", Repos: tt.choice, Main: tt.main}
			if tt.lookup != nil {
				asked.Target = "ng-7"
			}

			plan := PlanStart(asked, settings, StartSnapshot{BaseImage: true, Network: true, Lookup: tt.lookup, MirrorsRead: true})

			refused := ""
			if plan.Refused != nil {
				refused = plan.Refused.Summary
			}
			if refused != tt.refused || !reflect.DeepEqual(plan.Agent.Repos, tt.want) || plan.Agent.MainPicked != tt.marked || slices.Contains(plan.Actions, CloneRepo) != plan.Agent.HasRepo() {
				t.Errorf("PlanStart() clones %+v, marked %t, with actions %v, refused %q,\nwant %+v, marked %t, refused %q", plan.Agent.Repos, plan.Agent.MainPicked, plan.Actions, refused, tt.want, tt.marked, tt.refused)
			}
		})
	}
}

func TestPlanStart_ARefusedRepoOrMainRepoSaysWhatToRun(t *testing.T) {
	web, otherWeb := repoNamed("github.com/northgain/web"), repoNamed("github.com/acme/web")
	tests := []struct {
		name  string
		asked StartRequest
		want  string
	}{
		{name: "a name two repos share", asked: StartRequest{Repos: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}}, want: "name it whole, such as --repo github.com/northgain/web"},
		{name: "a main repo two repos share", asked: StartRequest{Main: "web"}, want: "name it whole, such as --main github.com/northgain/web"},
		{name: "a main repo ng does not work on", asked: StartRequest{Main: "api"}, want: "ng repo add <url>"},
		{
			name: "a main repo not picked", asked: StartRequest{Repos: RepoChoice{Pick: ReposNamed, Names: []string{"acme/web"}}, Main: "northgain/web"},
			want: "ng start worker idea --repo github.com/acme/web --repo github.com/northgain/web --main github.com/northgain/web",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}, Repos: []Repo{web, otherWeb}}
			asked := tt.asked
			asked.Target, asked.Kind = "idea", "worker"

			plan := PlanStart(asked, settings, StartSnapshot{})

			if plan.Refused == nil || plan.Refused.Fix != tt.want {
				t.Errorf("PlanStart() refused %+v, want the fix %q", plan.Refused, tt.want)
			}
		})
	}
}

func TestPlanStart_AnAgentOnANameAsksForTheMirrorsItNeeds(t *testing.T) {
	cli, web := repoNamed("github.com/northgain/cli"), repoNamed("github.com/northgain/web")
	settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}, Repos: []Repo{cli, web}, Git: GitIdentity{Name: "Dev", Email: "dev@example.com"}}
	existing := func(repos ...Repo) StartSnapshot {
		return StartSnapshot{Container: ContainerRunning, Existing: Agent{Target: "idea", Kind: "worker", Harness: "alpha", Repos: repos}}
	}
	withMain := existing(web, cli)
	withMain.Existing.MainPicked = true
	tests := []struct {
		name  string
		found StartSnapshot
		want  []Repo
	}{
		{name: "a new one needs every repo's", found: StartSnapshot{BaseImage: true, Network: true}, want: []Repo{cli, web}},
		{name: "one whose harness never came up needs its main repo's, for its kind's files", found: existing(cli), want: []Repo{cli}},
		{name: "one whose harness never came up, with no main repo, needs none", found: existing(cli, web)},
		{name: "one whose harness never came up, with a main repo of several, needs its", found: withMain, want: []Repo{web}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := PlanStart(StartRequest{Target: "idea", Kind: "worker"}, settings, tt.found)

			if !slices.Equal(plan.ReadMirrors, tt.want) || (len(tt.want) > 0) != (len(plan.Actions) == 0) || plan.Refused != nil {
				t.Errorf("PlanStart() = %+v, want it to ask for the mirrors of %v", plan, tt.want)
			}
		})
	}
}

func TestPlanStart_AnAgentKeepsTheReposItStartedWith(t *testing.T) {
	cli, web := repoNamed("github.com/northgain/cli"), repoNamed("github.com/northgain/web")
	settings := StartSettings{Supported: []string{"alpha"}, Added: []string{"alpha"}, Repos: []Repo{cli, web}, Git: GitIdentity{Name: "Dev", Email: "dev@example.com"}}
	onTicket := Agent{Target: "ng-7", Kind: "worker", Harness: "alpha", OnTicket: true, Repos: []Repo{cli}}
	onName := Agent{Target: "idea", Kind: "worker", Harness: "alpha", Repos: []Repo{cli, web}}
	onCLI := Agent{Target: "idea", Kind: "worker", Harness: "alpha", Repos: []Repo{cli}}
	bare := Agent{Target: "idea", Kind: "worker", Harness: "alpha"}
	mainWeb := Agent{Target: "idea", Kind: "worker", Harness: "alpha", Repos: []Repo{web, cli}, MainPicked: true}
	otherWeb := repoNamed("github.com/acme/web")
	twoWebs := Agent{Target: "idea", Kind: "worker", Harness: "alpha", Repos: []Repo{otherWeb, web}, MainPicked: true}
	tests := []struct {
		name     string
		existing Agent
		// listed is cli and web when nil.
		listed   []Repo
		defaults RepoChoice
		choice   RepoChoice
		main     string
		// refused is what the refusal says the agent has, and is empty for none.
		refused string
	}{
		{name: "asked for with nothing picked", existing: bare},
		{name: "asked for with its own repos", existing: onName, choice: RepoChoice{Pick: ReposNamed, Names: []string{"web", "cli"}}},
		{name: "asked for with fewer", existing: onName, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, refused: "it cloned github.com/northgain/cli, github.com/northgain/web, and an agent keeps the repos it started with"},
		{name: "asked for with none", existing: onName, choice: RepoChoice{Pick: ReposNone}, refused: "it cloned github.com/northgain/cli, github.com/northgain/web, and an agent keeps the repos it started with"},
		{name: "with none, asked for with one", existing: bare, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}, refused: "it cloned none, and an agent keeps the repos it started with"},
		{name: "asked for by a name another listed repo now shares", existing: onCLI, listed: []Repo{cli, repoNamed("github.com/acme/cli")}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}},
		{name: "asked for by the name of a repo no longer listed", existing: onCLI, listed: []Repo{web}, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}},
		{name: "on a ticket, asked for with none", existing: onTicket, choice: RepoChoice{Pick: ReposNone}},
		{name: "on a ticket, asked for with its ticket's", existing: onTicket, choice: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}},
		{name: "on a ticket, asked for with another", existing: onTicket, choice: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}, refused: "it cloned github.com/northgain/cli, and an agent keeps the repos it started with"},
		{name: "asked for with every repo", existing: onName, choice: RepoChoice{Pick: ReposAll}},
		{name: "with one, asked for with every repo once more are listed", existing: onCLI, choice: RepoChoice{Pick: ReposAll}},
		{name: "with other repos than default_repos, asked for with nothing picked", existing: onName, defaults: RepoChoice{Pick: ReposNamed, Names: []string{"cli"}}},
		{name: "with a main repo, asked for with no main repo", existing: mainWeb},
		{name: "with a main repo, asked for with it", existing: mainWeb, main: "web"},
		{name: "with a main repo, asked for with it once it is no longer listed", existing: mainWeb, listed: []Repo{cli}, main: "web"},
		{name: "with a main repo, asked for with another", existing: mainWeb, main: "cli", refused: "its main repo is github.com/northgain/web, and an agent keeps the main repo it started with"},
		{name: "with no main repo, asked for with one", existing: onName, main: "cli", refused: "it has no main repo, and an agent keeps the main repo it started with"},
		{name: "with two repos of one name, asked for by it once one is no longer listed", existing: twoWebs, listed: []Repo{web}, main: "web", refused: "it may be any of: github.com/acme/web, github.com/northgain/web"},
		{name: "on a ticket, asked for with a main repo", existing: onTicket, main: "cli", refused: "its main repo is always its ticket's, github.com/northgain/cli"},
		{name: "on a ticket, made before agents cloned, asked for with a main repo", existing: Agent{Target: "ng-7", Kind: "worker", Harness: "alpha", OnTicket: true}, main: "cli", refused: "its main repo is always its ticket's"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := StartSnapshot{Container: ContainerRunning, Harness: HarnessReady, TicketStarted: true, Existing: tt.existing}
			settings := settings
			settings.DefaultRepos = tt.defaults
			if tt.listed != nil {
				settings.Repos = tt.listed
			}

			plan := PlanStart(StartRequest{Target: tt.existing.Target, Kind: "worker", Repos: tt.choice, Main: tt.main}, settings, found)

			refused := ""
			if plan.Refused != nil {
				refused = plan.Refused.Detail
			}
			if refused != tt.refused {
				t.Errorf("PlanStart() refused %q, want %q", refused, tt.refused)
			}
		})
	}
}

func TestStartSettings_RepoDefaultsSaysHowToFixDefaultRepos(t *testing.T) {
	web, otherWeb := repoNamed("github.com/northgain/web"), repoNamed("github.com/acme/web")
	tests := []struct {
		name   string
		listed []Repo
		want   string
	}{
		{name: "a repo ng does not work on", listed: []Repo{repoNamed("github.com/acme/api")}, want: "ng repo add <url>, or take the name out of default_repos in config.toml"},
		{name: "a name two repos share", listed: []Repo{web, otherWeb}, want: `name it whole in default_repos in config.toml, such as "github.com/northgain/web"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := StartSettings{Repos: tt.listed, DefaultRepos: RepoChoice{Pick: ReposNamed, Names: []string{"web"}}}

			_, refused := settings.RepoDefaults()

			if refused == nil || refused.Fix != tt.want {
				t.Errorf("RepoDefaults() refused %+v, want the fix %q", refused, tt.want)
			}
		})
	}
}
