package ng

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSkipsFolder(t *testing.T) {
	tests := []struct {
		name   string
		folder string
		want   bool
	}{
		{name: "an app's folder is walked", folder: "api"},
		{name: "an app's .ng is walked", folder: ".ng"},
		{name: "git's folder is skipped", folder: ".git", want: true},
		{name: "any other hidden folder is skipped", folder: ".venv", want: true},
		{name: "node's dependencies are skipped", folder: "node_modules", want: true},
		{name: "vendored dependencies are skipped", folder: "vendor", want: true},
		{name: "bower's dependencies are skipped", folder: "bower_components", want: true},
		{name: "python's cache is skipped", folder: "__pycache__", want: true},
		{name: "a name that only starts like one is walked", folder: "vendors"},
		{name: "a dependency folder below an app is skipped", folder: "apps/web/node_modules", want: true},
		{name: "the folder ng check runs in is walked", folder: "."},
		{name: "a dependency folder inside a .ng is walked", folder: "apps/web/.ng/services/pg-18/vendor"},
		{name: "a hidden folder inside a .ng is walked", folder: ".ng/services/pg-18/.conf"},
		{name: "a tracker named vendor is walked", folder: ".ng/trackers/vendor"},
		{name: "a service folder inside a .ng is walked", folder: ".ng/services/pg-18"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SkipsFolder(tt.folder); got != tt.want {
				t.Errorf("SkipsFolder(%q) = %t, want %t", tt.folder, got, tt.want)
			}
		})
	}
}

func TestInSkippedFolder(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "the root's .ng", path: ".ng/app.toml"},
		{name: "an app's .ng", path: "apps/api/.ng/app.toml"},
		{name: "an app below a dependency folder", path: "vendor/x/.ng/app.toml", want: true},
		{name: "a dependency folder below an app", path: "apps/web/node_modules/x/.ng/app.toml", want: true},
		{name: "a file named like a skipped folder", path: "apps/web/vendor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InSkippedFolder(tt.path); got != tt.want {
				t.Errorf("InSkippedFolder(%q) = %t, want %t", tt.path, got, tt.want)
			}
		})
	}
}

func TestUnderNg(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "a file in the root's .ng", path: ".ng/services/redis-8/service.toml", want: true},
		{name: "a file in an app's .ng", path: "apps/api/.ng/trackers/github-projects/api.toml", want: true},
		{name: "a file beside .ng", path: "apps/api/main.go"},
		{name: "a file named .ng", path: "apps/.ng"},
		{name: "a folder whose name ends in .ng", path: "apps/x.ng/service.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := UnderNg(tt.path); got != tt.want {
				t.Errorf("UnderNg(%q) = %t, want %t", tt.path, got, tt.want)
			}
		})
	}
}

func TestInNg(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "an app's .ng", path: "apps/api/.ng", want: true},
		{name: "a file in a .ng", path: "apps/api/.ng/services/redis-8/service.toml", want: true},
		{name: "a folder beside .ng", path: "apps/api"},
		{name: "a folder whose name ends in .ng", path: "apps/x.ng"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InNg(tt.path); got != tt.want {
				t.Errorf("InNg(%q) = %t, want %t", tt.path, got, tt.want)
			}
		})
	}
}

func checkout(name string, files ...RepoFile) RepoFiles {
	return RepoFiles{Repo: Repo{Name: name}, Files: files}
}

func file(path, data string) RepoFile {
	return RepoFile{Path: path, Data: []byte(data)}
}

func TestCheckCheckouts_TwoCheckoutsOfOneRepoAreOne(t *testing.T) {
	cli, web := Repo{Name: "github.com/northgain/cli"}, Repo{Name: "github.com/northgain/web"}
	clone := func(dir string, origin *Repo) CheckoutChecked {
		return CheckoutChecked{
			CheckoutFiles: CheckoutFiles{RepoFiles: checkout(dir)},
			Trackers:      []TrackerFile{{Tracker: "github-projects", Repo: Repo{Name: dir}, Path: ".ng/trackers/github-projects/api.toml", Level: TrackerInRoot, Prefix: "api"}},
			Origin:        origin,
		}
	}
	tests := []struct {
		name      string
		checkouts []CheckoutChecked
		want      CheckState
	}{
		{name: "two clones of one repo pass", checkouts: []CheckoutChecked{clone("cli", &cli), clone("cli-2", &cli)}, want: CheckOK},
		{name: "one repo's address written another way is still one repo", checkouts: []CheckoutChecked{clone("cli-2", &Repo{Name: "github.com/Northgain/CLI"}), clone("cli", &cli)}, want: CheckOK},
		{name: "two repos fail", checkouts: []CheckoutChecked{clone("cli", &cli), clone("cli-2", &web)}, want: CheckBroken},
		{name: "two folders with no origin are two repos", checkouts: []CheckoutChecked{clone("cli", nil), clone("cli-2", nil)}, want: CheckBroken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckCheckouts(CheckoutSnapshot{Checkouts: tt.checkouts})

			if got[1].Name != "api" || got[1].State != tt.want {
				t.Errorf("CheckCheckouts() prefix line = %+v, want api %s", got[1], tt.want)
			}
		})
	}
}

func TestCheckCheckouts_ACheckoutWhoseOriginGitCannotTellIsAWarning(t *testing.T) {
	got := CheckCheckouts(CheckoutSnapshot{Checkouts: []CheckoutChecked{{
		RepoFiles:     checkout("cli"),
		Trackers:      []TrackerFile{{Tracker: "github-projects", Repo: Repo{Name: "cli"}, Path: ".ng/trackers/github-projects/api.toml", Level: TrackerInRoot, Prefix: "api"}},
		OriginProblem: "git rev-parse: git not found",
	}}})

	want := []Check{
		{Name: "Services", State: CheckOK},
		{Name: "cli/", Group: "Tracker files", State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityWarning, Reason: ReasonCheckFailed,
			Summary: "ng could not tell which repo cli/ was cloned from, so it counts it as a repo of its own",
			Detail:  "git rev-parse: git not found",
		}},
		{Name: "api", Group: "Trackers", State: CheckOK},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CheckCheckouts() =\n%#v\nwant\n%#v", got, want)
	}
}

func TestCheckCheckouts_PlacesNotReadOutsideEveryNgAreOneWarning(t *testing.T) {
	here := Repo{Name: "."}
	got := CheckCheckouts(snapshot(CheckoutsFound{Unread: []Unread{
		{Repo: here, Path: "Library/Mail", Why: "permission denied"},
		{Repo: here, Path: "apps/api/.ng/services/redis-8/ng-service", Why: "it is a link, which is not followed"},
		{Repo: here, Path: "Library/Safari", Why: "permission denied"},
	}}))

	want := []Check{
		{Name: "./apps/api/.ng/services/redis-8/ng-service", Group: "Not read", State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityWarning, Reason: ReasonCheckFailed,
			Summary: "ng could not read ./apps/api/.ng/services/redis-8/ng-service, so it checked nothing in it",
			Detail:  "it is a link, which is not followed",
		}},
		{Name: "outside every .ng", Group: "Not read", State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityWarning, Reason: ReasonCheckFailed,
			Summary: "ng could not read 2 places outside every .ng, so it checked nothing there",
			Detail:  "the first is ./Library/Mail: permission denied",
		}},
	}
	if !reflect.DeepEqual(got[2:], want) {
		t.Errorf("CheckCheckouts() not-read lines =\n%#v\nwant\n%#v", got[2:], want)
	}
}

func TestCheckCheckouts_APlaceNotReadInACheckoutInsideANgIsNamed(t *testing.T) {
	got := CheckCheckouts(snapshot(CheckoutsFound{Unread: []Unread{{Repo: Repo{Name: ".ng/services/vendor"}, Path: "sub", Why: "permission denied"}}}))

	if last := got[len(got)-1]; last.Name != ".ng/services/vendor/sub" {
		t.Errorf("CheckCheckouts() last line = %+v, want it to name .ng/services/vendor/sub", last)
	}
}

func TestServiceFoldersIn(t *testing.T) {
	toml := file("apps/api/.ng/services/redis-8/service.toml", "a")
	script := file("apps/api/.ng/services/redis-8/ng-service", "s")
	got := serviceFoldersIn([]RepoFile{
		file("apps/web/.ng/services/redis-8/service.toml", "a"),
		script,
		file("apps/api/.ng/services/redis-8/README.md", "mine"),
		toml,
		file("apps/odd/.ng/services/redis-8/ng-service", "no service.toml beside it"),
	})

	want := []serviceFolder{
		{Path: "apps/api/.ng/services/redis-8", Name: "redis-8", Settings: toml, Script: &script},
		{Path: "apps/web/.ng/services/redis-8", Name: "redis-8", Settings: file("apps/web/.ng/services/redis-8/service.toml", "a")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("serviceFoldersIn() =\n%#v\nwant\n%#v", got, want)
	}
}

// settings reads a service.toml as if it named its image in its text, and refuses one that says "broken".
func settings(repo Repo, f RepoFile) (Service, error) {
	if string(f.Data) == "broken" {
		return Service{}, errors.New(repo.FileWhere(f.Path) + `: unknown key "imgae"`)
	}
	name, _ := ServiceOf(f.Path) // ServiceReads hands it only a service.toml
	return Service{Name: name, Image: string(f.Data)}, nil
}

// reads reads every copy of a service in repos.
func reads(repos ...RepoFiles) []ServiceRead {
	var all []ServiceRead
	for _, r := range repos {
		all = append(all, ServiceReads(r, settings)...)
	}
	return all
}

// snapshot is what ng check found in the files, with their services read and before reading any tracker file or origin.
func snapshot(found CheckoutsFound) CheckoutSnapshot {
	s := CheckoutSnapshot{Unread: found.Unread}
	for _, files := range found.Checkouts {
		s.Checkouts = append(s.Checkouts, CheckoutChecked{CheckoutFiles: files, Services: ServiceReads(files.RepoFiles, settings)})
	}
	return s
}

// clones is each of repos as a clone.
func clones(repos ...RepoFiles) []CheckoutFiles {
	var all []CheckoutFiles
	for _, r := range repos {
		all = append(all, CheckoutFiles{RepoFiles: r, Clone: true})
	}
	return all
}

// tracked is a checkout with no origin for each tracker file's repo, holding that file.
func tracked(files ...TrackerFile) CheckoutSnapshot {
	var s CheckoutSnapshot
	for _, file := range files {
		s.Checkouts = append(s.Checkouts, CheckoutChecked{CheckoutFiles: CheckoutFiles{RepoFiles: checkout(file.Repo.Name)}, Trackers: []TrackerFile{file}})
	}
	return s
}

// redis is the files of a copy of redis-8 in the folder app: a service.toml naming image, and an ng-service.
func redis(app, image string) []RepoFile {
	return []RepoFile{file(app+"/.ng/services/redis-8/service.toml", image), file(app+"/.ng/services/redis-8/ng-service", "#!/bin/sh")}
}

func TestServiceReads(t *testing.T) {
	const toml, script = "a/.ng/services/redis-8/service.toml", "a/.ng/services/redis-8/ng-service"
	tests := []struct {
		name  string
		files []RepoFile
		want  ServiceRead
	}{
		{
			name:  "a copy with its ng-service is read",
			files: []RepoFile{file(toml, "redis:8"), file(script, "#!/bin/sh")},
			want: ServiceRead{Name: "redis-8", Copy: ServiceCopy{
				Where: "./a/.ng/services/redis-8", Service: Service{Name: "redis-8", Image: "redis:8"}, Script: []byte("#!/bin/sh"),
			}},
		},
		{
			name:  "a service.toml refused cannot be used",
			files: []RepoFile{file(toml, "broken"), file(script, "#!/bin/sh")},
			want:  ServiceRead{Name: "redis-8", Copy: ServiceCopy{Where: "./a/.ng/services/redis-8"}, Problem: `./a/.ng/services/redis-8/service.toml: unknown key "imgae"`},
		},
		{
			name:  "a copy with no ng-service cannot be used",
			files: []RepoFile{file(toml, "redis:8")},
			want:  ServiceRead{Name: "redis-8", Copy: ServiceCopy{Where: "./a/.ng/services/redis-8"}, Problem: "./a/.ng/services/redis-8: holds no ng-service"},
		},
		{
			name:  "an ng-service of the most bytes is read",
			files: []RepoFile{file(toml, "redis:8"), file(script, strings.Repeat("#", MostServiceScript))},
			want: ServiceRead{Name: "redis-8", Copy: ServiceCopy{
				Where: "./a/.ng/services/redis-8", Service: Service{Name: "redis-8", Image: "redis:8"}, Script: []byte(strings.Repeat("#", MostServiceScript)),
			}},
		},
		{
			name:  "an ng-service one byte larger cannot be used",
			files: []RepoFile{file(toml, "redis:8"), file(script, strings.Repeat("#", MostServiceScript+1))},
			want:  ServiceRead{Name: "redis-8", Copy: ServiceCopy{Where: "./a/.ng/services/redis-8"}, Problem: "./a/.ng/services/redis-8/ng-service: larger than 65536 bytes"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ServiceReads(checkout(".", tt.files...), settings)

			if !reflect.DeepEqual(got, []ServiceRead{tt.want}) {
				t.Errorf("ServiceReads() =\n%#v\nwant\n%#v", got, []ServiceRead{tt.want})
			}
		})
	}
}

func TestServiceNames(t *testing.T) {
	got := ServiceNames(reads(checkout(".", slices.Concat(redis("b", "redis:8"), redis("a", "redis:8"),
		[]RepoFile{file("c/.ng/services/Bad_Name/service.toml", "x"), file("c/.ng/services/postgres-18/service.toml", "broken")})...)))

	if want := []string{"postgres-18", "redis-8"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ServiceNames() = %v, want %v", got, want)
	}
}

func TestPickServiceCopy(t *testing.T) {
	tests := []struct {
		name        string
		repos       []RepoFiles
		unread      []Unread
		wantWhere   string
		wantRefusal *Diagnostic
	}{
		{name: "one copy is picked", repos: []RepoFiles{checkout(".", redis("a", "redis:8")...)}, wantWhere: "./a/.ng/services/redis-8"},
		{
			name:      "copies that run as one pick the first",
			repos:     []RepoFiles{checkout(".", slices.Concat(redis("b", "redis:8"), redis("a", "redis:8"), []RepoFile{file("b/.ng/services/redis-8/README.md", "not compared")})...)},
			wantWhere: "./a/.ng/services/redis-8",
		},
		{
			name:  "copies that differ are refused, naming every group",
			repos: []RepoFiles{checkout(".", slices.Concat(redis("a", "redis:8"), redis("b", "redis:8.2"), redis("c", "redis:8"))...)},
			wantRefusal: &Diagnostic{
				Severity: SeverityError, Reason: ReasonAlreadyExists,
				Summary: "the copies of redis-8 differ",
				Detail:  "one copy is in ./a/.ng/services/redis-8 and ./c/.ng/services/redis-8, another in ./b/.ng/services/redis-8",
				Fix:     "make every copy the same, or give the one that changed a new version",
			},
		},
		{
			name: "a copy that cannot be used is refused before copies that differ",
			repos: []RepoFiles{
				checkout(".", slices.Concat(redis("a", "redis:8"), redis("b", "redis:8.2"))...),
				checkout("repos/web", file(".ng/services/redis-8/service.toml", "broken"), file(".ng/services/redis-8/ng-service", "#!/bin/sh")),
			},
			wantRefusal: &Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "ng cannot use every copy of redis-8",
				Detail:  `repos/web/.ng/services/redis-8/service.toml: unknown key "imgae"`,
				Fix:     "fix the file named, or add the ng-service a copy lacks",
			},
		},
		{
			name:   "a place not read that may hide a copy is refused",
			repos:  []RepoFiles{checkout(".", redis("a", "redis:8")...)},
			unread: []Unread{{Repo: Repo{Name: "."}, Path: "b/.ng/services/redis-8/service.toml", Why: "it is a link, which is not followed"}},
			wantRefusal: &Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "ng could not read every copy of redis-8",
				Detail:  "it could not read ./b/.ng/services/redis-8/service.toml (it is a link, which is not followed)",
				Fix:     "make each place named readable, and a file of at most the size named, not a link",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused, _ := PickServiceCopy(reads(tt.repos...), tt.unread, "redis-8")

			if !reflect.DeepEqual(refused, tt.wantRefusal) || got.Where != tt.wantWhere {
				t.Errorf("PickServiceCopy() = %q, %#v\nwant %q, %#v", got.Where, refused, tt.wantWhere, tt.wantRefusal)
			}
		})
	}
}

func TestPickServiceCopy_APlaceNotReadThatMayHideACopy(t *testing.T) {
	tests := []struct {
		name    string
		unread  string
		refused bool
	}{
		{name: "a copy's service.toml", unread: "b/.ng/services/redis-8/service.toml", refused: true},
		{name: "a copy's ng-service", unread: "b/.ng/services/redis-8/ng-service", refused: true},
		{name: "the copy's folder", unread: "b/.ng/services/redis-8", refused: true},
		{name: "the services folder above it", unread: "b/.ng/services", refused: true},
		{name: "the .ng above it", unread: "b/.ng", refused: true},
		{name: "a file a copy holds that is not compared", unread: "b/.ng/services/redis-8/README.md"},
		{name: "another service's folder", unread: "b/.ng/services/postgres-18"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, refused, _ := PickServiceCopy(reads(checkout(".", redis("a", "redis:8")...)), []Unread{{Repo: Repo{Name: "."}, Path: tt.unread, Why: "permission denied"}}, "redis-8")

			if (refused != nil) != tt.refused {
				t.Errorf("PickServiceCopy() refused = %v, want refused %t", refused, tt.refused)
			}
		})
	}
}

func TestCheckCheckouts(t *testing.T) {
	prefix := func(repo, path, prefix string) TrackerFile {
		return TrackerFile{Tracker: "github-projects", Repo: Repo{Name: repo}, Path: path, Level: TrackerInRoot, Prefix: prefix, Settings: []byte(prefix)}
	}
	servicesOK := Check{Name: "Services", State: CheckOK}
	trackersOK := Check{Name: "Trackers", State: CheckOK}
	tests := []struct {
		name  string
		found CheckoutSnapshot
		want  []Check
	}{
		{name: "nothing found passes both checks", want: []Check{servicesOK, trackersOK}},
		{
			name:  "copies that run as one pass",
			found: snapshot(CheckoutsFound{Checkouts: clones(checkout(".", slices.Concat(redis("a", "redis:8"), redis("b", "redis:8"))...))}),
			want:  []Check{{Name: "redis-8", Group: "Services", State: CheckOK}, trackersOK},
		},
		{
			name:  "copies a start refuses fail, with the start's refusal",
			found: snapshot(CheckoutsFound{Checkouts: clones(checkout(".", slices.Concat(redis("a", "redis:8"), redis("b", "redis:8.2"))...))}),
			want: []Check{{Name: "redis-8", Group: "Services", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonAlreadyExists,
				Summary: "the copies of redis-8 differ",
				Detail:  "one copy is in ./a/.ng/services/redis-8, another in ./b/.ng/services/redis-8",
				Fix:     "make every copy the same, or give the one that changed a new version",
			}}, trackersOK},
		},
		{
			name: "a copy a link hides fails, and the link is named",
			found: snapshot(CheckoutsFound{
				Checkouts: clones(checkout(".", redis("a", "redis:8")...)),
				Unread:    []Unread{{Repo: Repo{Name: "."}, Path: "b/.ng/services/redis-8/service.toml", Why: "it is a link, which is not followed"}},
			}),
			want: []Check{
				{Name: "redis-8", Group: "Services", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonUnusable,
					Summary: "ng could not read every copy of redis-8",
					Detail:  "it could not read ./b/.ng/services/redis-8/service.toml (it is a link, which is not followed)",
					Fix:     "make each place named readable, and a file of at most the size named, not a link",
				}},
				trackersOK,
				{Name: "./b/.ng/services/redis-8/service.toml", Group: "Not read", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonCheckFailed,
					Summary: "ng could not read ./b/.ng/services/redis-8/service.toml, so it checked nothing in it",
					Detail:  "it is a link, which is not followed",
				}},
			},
		},
		{
			name:  "a service's name is shown without the characters that drive a terminal",
			found: snapshot(CheckoutsFound{Checkouts: clones(checkout(".", file(".ng/services/x\x1b[2J-1/service.toml", "1"), file(".ng/services/x\x1b[2J-1/ng-service", "s")))}),
			want:  []Check{{Name: "x[2J-1", Group: "Services", State: CheckOK}, trackersOK},
		},
		{
			name:  "a prefix one repo defines passes",
			found: tracked(prefix("repos/cli", ".ng/trackers/github-projects/cli.toml", "cli")),
			want:  []Check{servicesOK, {Name: "cli", Group: "Trackers", State: CheckOK}},
		},
		{
			name: "a prefix two repos define fails",
			found: tracked(
				prefix("repos/web", ".ng/trackers/github-projects/web.toml", "api"),
				prefix("repos/cli", ".ng/trackers/github-projects/api.toml", "api"),
			),
			want: []Check{servicesOK, {Name: "api", Group: "Trackers", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonAlreadyExists,
				Summary: `two tracker files define the prefix "api"`,
				Detail:  "repos/cli/.ng/trackers/github-projects/api.toml and repos/web/.ng/trackers/github-projects/web.toml",
			}}},
		},
		{
			name:  "tracker files that cannot be read fail",
			found: CheckoutSnapshot{Checkouts: []CheckoutChecked{{CheckoutFiles: CheckoutFiles{RepoFiles: checkout("repos/cli")}, TrackerProblem: "repos/cli/.ng/trackers/github-projects/api.toml: has no prefix"}}},
			want: []Check{servicesOK, {Name: "repos/cli/", Group: "Tracker files", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "the tracker files in repos/cli/ cannot be read",
				Detail:  "repos/cli/.ng/trackers/github-projects/api.toml: has no prefix",
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckCheckouts(tt.found)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("CheckCheckouts() =\n%#v\nwant\n%#v", got, tt.want)
			}
		})
	}
}

func TestPickServiceCopy_FindsNoCopyOfANameNothingHides(t *testing.T) {
	tests := []struct {
		name     string
		unread   []Unread
		wantFind bool
	}{
		{name: "nothing hides one", wantFind: false},
		{name: "a .ng not read hides no copy of a name nothing defines", unread: []Unread{{Repo: Repo{Name: "."}, Path: "c/.ng", Why: "it is a link"}}, wantFind: false},
		{name: "a link hides its only copy", unread: []Unread{{Repo: Repo{Name: "."}, Path: "b/.ng/services/postgres-18/service.toml", Why: "it is a link"}}, wantFind: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, refused, found := PickServiceCopy(reads(checkout(".", redis("a", "redis:8")...)), tt.unread, "postgres-18")

			if found != tt.wantFind || (refused != nil) != tt.wantFind {
				t.Errorf("PickServiceCopy() = %v, %t, want found %t", refused, found, tt.wantFind)
			}
		})
	}
}
