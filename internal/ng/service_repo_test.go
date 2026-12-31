package ng

import (
	"slices"
	"strings"
	"testing"
)

func serviceOf(t *testing.T, address, name string) Service {
	t.Helper()
	repo, err := ParseRepo(address)
	if err != nil {
		t.Fatal(err)
	}
	return Service{Repo: repo, Name: name}
}

func TestService_Container(t *testing.T) {
	const github = "https://github.com/"
	tests := []struct {
		name    string
		repo    string
		service string
		want    string
	}{
		{name: "the repo's owner and name, then the service's", repo: github + "northgain/monorepo", service: "postgres-18", want: "ng-service-northgain-monorepo-postgres-18"},
		{name: "capitals are lowered", repo: github + "NorthGain/Monorepo", service: "postgres-18", want: "ng-service-northgain-monorepo-postgres-18"},
		{name: "a dot is kept", repo: github + "northgain/site.js", service: "redis-8", want: "ng-service-northgain-site.js-redis-8"},
		{name: "a path of three parts", repo: "https://gitlab.com/team/sub/app", service: "redis-8", want: "ng-service-team-sub-app-redis-8"},
		{name: "63 characters are kept whole", repo: github + "northgain/" + strings.Repeat("a", 34), service: "redis-8", want: "ng-service-northgain-" + strings.Repeat("a", 34) + "-redis-8"},
		{name: "64 characters are cut", repo: github + "northgain/" + strings.Repeat("a", 35), service: "redis-8", want: "ng-service-northgain-" + strings.Repeat("a", 25) + "-b14d01bb-redis-8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := serviceOf(t, tt.repo, tt.service).Container()

			if got != tt.want || len(got) > 63 {
				t.Errorf("Container() = %q of %d characters, want %q", got, len(got), tt.want)
			}
		})
	}
}

func TestService_AContainersNameFitsTheLongestServiceAndTellsLongReposApart(t *testing.T) {
	long, service := "https://github.com/northgain/"+strings.Repeat("a", 90), strings.Repeat("s", 37)+"-18"
	one, other := serviceOf(t, long+"1", service).Container(), serviceOf(t, long+"2", service).Container()

	if one == other || len(one) > 63 || !strings.HasSuffix(one, "-"+service) {
		t.Errorf("containers %q and %q, want two names of at most 63 characters ending in the service's", one, other)
	}
}

func TestService_TwoReposShareNoNameOrLabel(t *testing.T) {
	cli, monorepo := serviceOf(t, "https://github.com/northgain/cli", "postgres-18"), serviceOf(t, "https://github.com/northgain/monorepo", "postgres-18")

	if cli.Container() == monorepo.Container() || cli.Volume("/data") == monorepo.Volume("/data") {
		t.Errorf("containers %q and %q, volumes %q and %q", cli.Container(), monorepo.Container(), cli.Volume("/data"), monorepo.Volume("/data"))
	}
	for label, of := range map[string]func(Service) map[string]string{
		"ng.service-repo": Service.Labels,
		"ng.uses.github.com/northgain/cli/postgres-18": Service.UsersSelector,
	} {
		if mine, others := of(cli)[label], of(monorepo)[label]; mine == "" || mine == others {
			t.Errorf("label %s = %q for cli and %q for monorepo, want it to tell them apart", label, mine, others)
		}
	}
	if got := cli.VolumeLabels("/data")["ng.service-repo"]; got != "github.com/northgain/cli" {
		t.Errorf("volume's repo label = %q", got)
	}
}

func TestService_TwoServicesOfOneContainerNameNeverShareAVolume(t *testing.T) {
	mine := serviceOf(t, "https://github.com/northgain/monorepo", "api-postgres-18")
	for _, other := range []Service{
		serviceOf(t, "https://github.com/northgain/monorepo-api", "postgres-18"),
		serviceOf(t, "https://github.com/northgain-monorepo/api", "postgres-18"),
		serviceOf(t, "https://gitlab.com/northgain/monorepo", "api-postgres-18"),
	} {
		if mine.Container() != other.Container() {
			t.Fatalf("containers %q and %q, want the one name this test is about", mine.Container(), other.Container())
		}
		if mine.Volume("/data") == other.Volume("/data") {
			t.Errorf("%s of %s shares the volume %s", other.Name, other.Repo.Name, mine.Volume("/data"))
		}
	}
}

func TestServiceFromLabels(t *testing.T) {
	labelled := func(key, value string) map[string]string {
		labels := postgres().Labels()
		labels[key] = value
		return labels
	}
	tests := []struct {
		name   string
		labels map[string]string
		want   bool
	}{
		{name: "a service's", labels: postgres().Labels(), want: true},
		{name: "none"},
		{name: "not ng's", labels: labelled("ng", "")},
		{name: "a repo that is no repo's name", labels: labelled("ng.service-repo", "github.com/../x")},
		{name: "a name that is no service's", labels: labelled("ng.service", "Postgres")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ServiceFromLabels(tt.labels)

			if ok != tt.want || ok && (!got.Repo.Is(monorepo()) || got.Name != "postgres-18") {
				t.Errorf("ServiceFromLabels() = %+v, %t, want %t", got, ok, tt.want)
			}
		})
	}
}

func TestServiceFromLabels_KeepsTheRepoAsItsOriginWritesIt(t *testing.T) {
	written := serviceOf(t, "https://github.com/NorthGain/Monorepo", "postgres-18")

	if got, _ := ServiceFromLabels(written.Labels()); got.Repo.Name != "github.com/NorthGain/Monorepo" {
		t.Errorf("repo = %q, want it as the origin writes it", got.Repo.Name)
	}
	if taken := postgres().NameTaken(written.Labels()); taken != nil {
		t.Errorf("NameTaken() = %+v, want one repo however it is written", taken)
	}
}

func TestService_NameTaken(t *testing.T) {
	mine := serviceOf(t, "https://github.com/northgain/monorepo", "api-postgres-18")
	other := serviceOf(t, "https://github.com/northgain/monorepo-api", "postgres-18")

	for _, labels := range []map[string]string{nil, mine.Labels(), {"ng": "1"}} {
		if taken := mine.NameTaken(labels); taken != nil {
			t.Errorf("NameTaken(%v) = %+v, want nil", labels, taken)
		}
	}
	taken := mine.NameTaken(other.Labels())
	want := "ng service stop postgres-18 --repo github.com/northgain/monorepo-api && docker container rm ng-service-northgain-monorepo-api-postgres-18"
	if taken == nil || taken.Reason != ReasonAlreadyExists || taken.Fix != want {
		t.Errorf("NameTaken() = %+v, want it refused with the fix %q", taken, want)
	}
}

func TestService_NameTaken_SaysOneRepoMayBeCountedByTwoHosts(t *testing.T) {
	alias := serviceOf(t, "git@github-work:northgain/monorepo.git", "postgres-18")

	taken := alias.NameTaken(postgres().Labels())

	if taken == nil || !strings.Contains(taken.Detail, "origins name two hosts") {
		t.Errorf("NameTaken() = %+v, want it to say the origins name two hosts", taken)
	}
}

func held(s Service, state ContainerState) AgentContainer {
	return AgentContainer{Name: s.Container(), Labels: s.Labels(), State: state}
}

func TestPickRunningRepo(t *testing.T) {
	cli := held(serviceOf(t, "https://github.com/northgain/cli", "postgres-18"), ContainerStopped)
	containers := []AgentContainer{held(postgres(), ContainerRunning), cli}
	elsewhere := append(slices.Clone(containers), held(serviceOf(t, "https://gitlab.com/northgain/cli", "postgres-18"), ContainerRunning))
	tests := []struct {
		name       string
		asked      string
		containers []AgentContainer
		want       string
		wantReason Reason
		wantDetail string
	}{
		{name: "the owner and name", asked: "northgain/monorepo", containers: containers, want: "github.com/northgain/monorepo"},
		{name: "a stopped service's repo", asked: "NorthGain/CLI", containers: containers, want: "github.com/northgain/cli"},
		{name: "the whole name where two hosts share a path", asked: "gitlab.com/northgain/cli", containers: elsewhere, want: "gitlab.com/northgain/cli"},
		{name: "a path two hosts share", asked: "northgain/cli", containers: elsewhere, wantReason: ReasonUnusable, wantDetail: "it may be any of: github.com/northgain/cli, gitlab.com/northgain/cli"},
		{name: "a repo with none lists only those that run", asked: "northgain/monorep", containers: containers, wantReason: ReasonNotFound, wantDetail: "it is running for: github.com/northgain/monorepo"},
		{name: "no repo has one", asked: "northgain/monorepo", wantReason: ReasonNotFound, wantDetail: "it is running for: none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := PickRunningRepo(tt.asked, "postgres-18", tt.containers)

			if got.Name != tt.want || (refused != nil) != (tt.wantReason != "") {
				t.Fatalf("PickRunningRepo() = %q, %+v, want %q", got.Name, refused, tt.want)
			}
			if refused != nil && (refused.Reason != tt.wantReason || refused.Detail != tt.wantDetail) {
				t.Errorf("refused %+v, want %s: %s", refused, tt.wantReason, tt.wantDetail)
			}
		})
	}
}

func TestOutsideServiceRepo_SaysWhyAndListsTheReposRunningIt(t *testing.T) {
	containers := []AgentContainer{held(postgres(), ContainerRunning)}

	outside, noOrigin := OutsideServiceRepo("postgres-18", "", "", containers), OutsideServiceRepo("postgres-18", "/code/x", "", containers)
	unread := OutsideServiceRepo("postgres-18", "/code/x", "dubious ownership", containers)

	if !strings.Contains(outside.Summary, "in no repo") || !strings.Contains(noOrigin.Summary, "/code/x has no origin") {
		t.Errorf("summaries %q and %q", outside.Summary, noOrigin.Summary)
	}
	if want := "it is running for: github.com/northgain/monorepo"; outside.Detail != want || noOrigin.Detail != want {
		t.Errorf("details %q and %q, want %q", outside.Detail, noOrigin.Detail, want)
	}
	if want := "dubious ownership; it is running for: github.com/northgain/monorepo"; unread.Reason != ReasonCheckFailed || unread.Detail != want || !strings.Contains(unread.Summary, "could not read the origin of /code/x") {
		t.Errorf("git failed: %+v, want the detail %q", unread, want)
	}
}

func TestCheckCheckouts_EachRepoHasItsOwnServices(t *testing.T) {
	cli, web := Repo{Name: "github.com/northgain/cli"}, Repo{Name: "github.com/northgain/web"}
	clone := func(dir string, origin *Repo, image string) CheckoutChecked {
		files := checkout(dir, redis("a", image)...)
		return CheckoutChecked{CheckoutFiles: CheckoutFiles{RepoFiles: files}, Services: ServiceReads(files, settings), Origin: origin}
	}
	hidden := []Unread{{Repo: Repo{Name: "web"}, Path: ".ng", Why: "it is a link"}}
	tests := []struct {
		name      string
		checkouts []CheckoutChecked
		unread    []Unread
		want      map[string]CheckState
	}{
		{
			name:      "two repos may differ, and each is named",
			checkouts: []CheckoutChecked{clone("web", &web, "redis:8.2"), clone("cli", &cli, "redis:8")},
			want:      map[string]CheckState{"redis-8 of github.com/northgain/cli": CheckOK, "redis-8 of github.com/northgain/web": CheckOK},
		},
		{
			name:      "two clones of one repo may not",
			checkouts: []CheckoutChecked{clone("cli", &cli, "redis:8"), clone("cli-2", &cli, "redis:8.2")},
			want:      map[string]CheckState{"redis-8": CheckBroken},
		},
		{
			name:      "a checkout with no origin is a repo of its own",
			checkouts: []CheckoutChecked{clone("a", nil, "redis:8"), clone("b", nil, "redis:8.2")},
			want:      map[string]CheckState{"redis-8 of a/": CheckOK, "redis-8 of b/": CheckOK},
		},
		{
			name:      "a place not read hides only its own repo's copies",
			checkouts: []CheckoutChecked{clone("cli", &cli, "redis:8"), clone("web", &web, "redis:8")},
			unread:    hidden,
			want:      map[string]CheckState{"redis-8 of github.com/northgain/cli": CheckOK, "redis-8 of github.com/northgain/web": CheckBroken},
		},
		{
			name:      "a place not read in a second clone hides the repo's",
			checkouts: []CheckoutChecked{clone("cli", &cli, "redis:8"), {CheckoutFiles: CheckoutFiles{RepoFiles: checkout("web")}, Origin: &cli}},
			unread:    hidden,
			want:      map[string]CheckState{"redis-8": CheckBroken},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := map[string]CheckState{}
			for _, check := range CheckCheckouts(CheckoutSnapshot{Checkouts: tt.checkouts, Unread: tt.unread}) {
				if check.Group == servicesGroup {
					got[check.Name] = check.State
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("services %v, want %v", got, tt.want)
			}
			for name, state := range tt.want {
				if got[name] != state {
					t.Errorf("%s = %q, want %q of %v", name, got[name], state, got)
				}
			}
		})
	}
}
