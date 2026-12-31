package ng

import (
	"reflect"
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SkipsFolder(tt.folder); got != tt.want {
				t.Errorf("SkipsFolder(%q) = %t, want %t", tt.folder, got, tt.want)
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

// alike names the folders of each group of a service's copies, as the user sees them.
func alike(copies []serviceCopy) map[string][][]string {
	got := map[string][][]string{}
	for _, c := range copies {
		for _, group := range c.alike {
			var where []string
			for _, folder := range group {
				where = append(where, folder.Where)
			}
			got[c.name] = append(got[c.name], where)
		}
	}
	return got
}

func TestServiceCopies(t *testing.T) {
	const (
		apiToml = "apps/api/.ng/services/postgres-18/service.toml"
		apiSh   = "apps/api/.ng/services/postgres-18/ng-service"
		webToml = "apps/web/.ng/services/postgres-18/service.toml"
		webSh   = "apps/web/.ng/services/postgres-18/ng-service"
		api     = "./apps/api/.ng/services/postgres-18"
		web     = "./apps/web/.ng/services/postgres-18"
	)
	tests := []struct {
		name  string
		repos []RepoFiles
		want  map[string][][]string
	}{
		{name: "no services finds none", repos: []RepoFiles{checkout(".", file(".ng/trackers/github-projects/api.toml", "prefix = 'api'"))}, want: map[string][][]string{}},
		{name: "one copy is one group", repos: []RepoFiles{checkout(".", file(apiToml, "a"))}, want: map[string][][]string{"postgres-18": {{api}}}},
		{
			name:  "identical copies are one group",
			repos: []RepoFiles{checkout(".", file(apiToml, "a"), file(apiSh, "s"), file(webSh, "s"), file(webToml, "a"))},
			want:  map[string][][]string{"postgres-18": {{api, web}}},
		},
		{
			name:  "a script that differs makes two groups",
			repos: []RepoFiles{checkout(".", file(apiToml, "a"), file(apiSh, "s"), file(webToml, "a"), file(webSh, "changed"))},
			want:  map[string][][]string{"postgres-18": {{api}, {web}}},
		},
		{
			name:  "a script only one copy holds makes two groups",
			repos: []RepoFiles{checkout(".", file(apiToml, "a"), file(apiSh, "s"), file(webToml, "a"))},
			want:  map[string][][]string{"postgres-18": {{api}, {web}}},
		},
		{
			name:  "a file other than service.toml and ng-service is not compared",
			repos: []RepoFiles{checkout(".", file(apiToml, "a"), file("apps/api/.ng/services/postgres-18/README.md", "mine"), file(webToml, "a"))},
			want:  map[string][][]string{"postgres-18": {{api, web}}},
		},
		{
			name: "three copies make a group of the two alike and one of the odd one",
			repos: []RepoFiles{checkout(".",
				file(apiToml, "a"), file("apps/odd/.ng/services/postgres-18/service.toml", "b"), file(webToml, "a"))},
			want: map[string][][]string{"postgres-18": {{api, web}, {"./apps/odd/.ng/services/postgres-18"}}},
		},
		{
			name: "copies in two checkouts are compared",
			repos: []RepoFiles{
				checkout("repos/cli", file(".ng/services/redis-8/service.toml", "a")),
				checkout("repos/web", file(".ng/services/redis-8/service.toml", "b")),
			},
			want: map[string][][]string{"redis-8": {{"repos/cli/.ng/services/redis-8"}, {"repos/web/.ng/services/redis-8"}}},
		},
		{
			name: "folders whose names differ only by a control character stay apart",
			repos: []RepoFiles{checkout(".",
				file("a/.ng/services/redis-8/service.toml", "1"), file("a\x1b/.ng/services/redis-8/service.toml", "2"))},
			want: map[string][][]string{"redis-8": {{"./a/.ng/services/redis-8"}, {"./a/.ng/services/redis-8"}}},
		},
		{
			name:  "a folder with no service.toml is no service",
			repos: []RepoFiles{checkout(".", file(apiToml, "a"), file("apps/web/.ng/services/postgres-18/ng-service", "s"))},
			want:  map[string][][]string{"postgres-18": {{api}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := alike(serviceCopies(read(tt.repos...)))

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("serviceCopies() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestServiceCopy_Diagnostic(t *testing.T) {
	copies := serviceCopies(read(checkout(".",
		file("a/.ng/services/redis-8/service.toml", "1"),
		file("b/.ng/services/redis-8/service.toml", "2"),
		file("c/.ng/services/redis-8/service.toml", "1"),
	)))

	got := copies[0].diagnostic()

	want := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  "the copies of redis-8 differ",
		Detail:   "one copy is in ./a/.ng/services/redis-8 and ./c/.ng/services/redis-8, another in ./b/.ng/services/redis-8",
		Fix:      "make every copy the same, or give the one that changed a new version",
	}
	if got != want || !copies[0].differs() {
		t.Errorf("diagnostic() = %#v, differs() = %t\nwant %#v, true", got, copies[0].differs(), want)
	}
}

func TestCheckCheckouts(t *testing.T) {
	prefix := func(repo, path, prefix string) TrackerFile {
		return TrackerFile{Tracker: "github-projects", Repo: Repo{Name: repo}, Path: path, Level: TrackerInRoot, Prefix: prefix, Settings: []byte(prefix)}
	}
	differing := []RepoFiles{checkout(".", file("a/.ng/services/redis-8/service.toml", "1"), file("b/.ng/services/redis-8/service.toml", "2"))}
	servicesOK := Check{Name: "Services", State: CheckOK}
	trackersOK := Check{Name: "Trackers", State: CheckOK}
	tests := []struct {
		name  string
		found CheckoutSnapshot
		want  []Check
	}{
		{name: "nothing found passes both checks", want: []Check{servicesOK, trackersOK}},
		{
			name:  "differing copies fail",
			found: snapshot(CheckoutsFound{Checkouts: clones(differing...)}),
			want:  []Check{{Name: "redis-8", Group: "Services", State: CheckBroken, Diagnostic: serviceCopies(read(differing...))[0].diagnostic()}, trackersOK},
		},
		{
			name: "copies alike with a file not read are a warning",
			found: snapshot(CheckoutsFound{
				Checkouts: clones(checkout(".", file("a/.ng/services/redis-8/service.toml", "1"), file("b/.ng/services/redis-8/service.toml", "1"))),
				Unread:    []Unread{{Repo: Repo{Name: "."}, Path: "b/.ng/services/redis-8/ng-service", Why: "it is a link, which is not followed"}},
			}),
			want: []Check{
				{Name: "redis-8", Group: "Services", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonCheckFailed,
					Summary: "ng could not compare every file of redis-8",
					Detail:  "it could not read ./b/.ng/services/redis-8/ng-service",
				}},
				trackersOK,
				{Name: "./b/.ng/services/redis-8/ng-service", Group: "Not read", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonCheckFailed,
					Summary: "ng could not read ./b/.ng/services/redis-8/ng-service, so it checked nothing in it",
					Detail:  "it is a link, which is not followed",
				}},
			},
		},
		{
			name: "a copy whose service.toml was not read is a warning",
			found: snapshot(CheckoutsFound{
				Checkouts: clones(checkout("repos/cli", file(".ng/services/redis-8/service.toml", "1"))),
				Unread:    []Unread{{Repo: Repo{Name: "repos/web"}, Path: ".ng/services/redis-8/service.toml", Why: "permission denied"}},
			}),
			want: []Check{
				{Name: "redis-8", Group: "Services", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonCheckFailed,
					Summary: "ng could not compare every file of redis-8",
					Detail:  "it could not read repos/web/.ng/services/redis-8/service.toml",
				}},
				trackersOK,
				{Name: "repos/web/.ng/services/redis-8/service.toml", Group: "Not read", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonCheckFailed,
					Summary: "ng could not read repos/web/.ng/services/redis-8/service.toml, so it checked nothing in it",
					Detail:  "permission denied",
				}},
			},
		},
		{
			name: "a service's name is shown without the characters that drive a terminal",
			found: snapshot(CheckoutsFound{Checkouts: clones(checkout(".",
				file(".ng/services/x\x1b[2J-1/service.toml", "1")))}),
			want: []Check{{Name: "x[2J-1", Group: "Services", State: CheckOK}, trackersOK},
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

func TestCheckCheckouts_AFolderNotReadThatMayHoldACopyIsAWarning(t *testing.T) {
	tests := []struct {
		name   string
		unread string
		want   CheckState
	}{
		{name: "a file of a copy", unread: "b/.ng/services/redis-8/ng-service", want: CheckBroken},
		{name: "the copy's folder", unread: "b/.ng/services/redis-8", want: CheckBroken},
		{name: "the services folder above it", unread: "b/.ng/services", want: CheckBroken},
		{name: "the .ng above it", unread: "b/.ng", want: CheckBroken},
		{name: "another service's folder", unread: "b/.ng/services/postgres-18", want: CheckOK},
		{name: "a folder beside the apps", unread: "docs", want: CheckOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckCheckouts(snapshot(CheckoutsFound{
				Checkouts: clones(checkout(".", file("a/.ng/services/redis-8/service.toml", "1"))),
				Unread:    []Unread{{Repo: Repo{Name: "."}, Path: tt.unread, Why: "permission denied"}},
			}))

			if got[0].Name != "redis-8" || got[0].State != tt.want {
				t.Errorf("CheckCheckouts() first line = %+v, want redis-8 %s", got[0], tt.want)
			}
		})
	}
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

// snapshot is what ng check found in the files, before reading any tracker file or origin.
func snapshot(found CheckoutsFound) CheckoutSnapshot {
	s := CheckoutSnapshot{Unread: found.Unread}
	for _, files := range found.Checkouts {
		s.Checkouts = append(s.Checkouts, CheckoutChecked{CheckoutFiles: files, Services: readServices(files.RepoFiles)})
	}
	return s
}

// tracked is a checkout with no origin for each tracker file's repo, holding that file.
func tracked(files ...TrackerFile) CheckoutSnapshot {
	var s CheckoutSnapshot
	for _, file := range files {
		s.Checkouts = append(s.Checkouts, CheckoutChecked{CheckoutFiles: CheckoutFiles{RepoFiles: checkout(file.Repo.Name)}, Trackers: []TrackerFile{file}})
	}
	return s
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

// clones is each of repos as a clone.
func clones(repos ...RepoFiles) []CheckoutFiles {
	var all []CheckoutFiles
	for _, r := range repos {
		all = append(all, CheckoutFiles{RepoFiles: r, Clone: true})
	}
	return all
}

// readServices reads each copy of a service in files as if its service.toml named its image in its text, and a missing ng-service were empty.
func readServices(files RepoFiles) []ServiceRead {
	var reads []ServiceRead
	for _, folder := range ServiceFoldersIn(files.Files) {
		copied := ServiceCopy{Where: files.Repo.FileWhere(folder.Path), Service: Service{Name: folder.Name, Image: string(folder.Settings.Data)}}
		if folder.Script != nil {
			copied.Script = folder.Script.Data
		}
		reads = append(reads, ServiceRead{Name: folder.Name, Copy: copied})
	}
	return reads
}

// read is each of repos as a clone whose services are read.
func read(repos ...RepoFiles) []CheckoutChecked {
	var checked []CheckoutChecked
	for _, r := range repos {
		checked = append(checked, CheckoutChecked{CheckoutFiles: CheckoutFiles{RepoFiles: r, Clone: true}, Services: readServices(r)})
	}
	return checked
}

func TestServiceFoldersIn(t *testing.T) {
	toml := file("apps/api/.ng/services/redis-8/service.toml", "a")
	script := file("apps/api/.ng/services/redis-8/ng-service", "s")
	got := ServiceFoldersIn([]RepoFile{
		file("apps/web/.ng/services/redis-8/service.toml", "a"),
		script,
		file("apps/api/.ng/services/redis-8/README.md", "mine"),
		toml,
		file("apps/odd/.ng/services/redis-8/ng-service", "no service.toml beside it"),
	})

	want := []ServiceFolder{
		{Path: "apps/api/.ng/services/redis-8", Name: "redis-8", Settings: toml, Script: &script},
		{Path: "apps/web/.ng/services/redis-8", Name: "redis-8", Settings: file("apps/web/.ng/services/redis-8/service.toml", "a")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ServiceFoldersIn() =\n%#v\nwant\n%#v", got, want)
	}
}

func TestCheckCheckouts_ACopyThatCannotBeReadFailsItsService(t *testing.T) {
	good := ServiceRead{Name: "redis-8", Copy: ServiceCopy{Where: "./a/.ng/services/redis-8", Service: Service{Name: "redis-8", Image: "redis:8"}}}
	bad := ServiceRead{Name: "redis-8", Copy: ServiceCopy{Where: "./b/.ng/services/redis-8"}, Problem: "./b/.ng/services/redis-8/service.toml: unknown key \"imgae\""}

	got := CheckCheckouts(CheckoutSnapshot{Checkouts: []CheckoutChecked{{Services: []ServiceRead{bad, good}}}})

	want := Check{Name: "redis-8", Group: "Services", State: CheckBroken, Diagnostic: Diagnostic{
		Severity: SeverityError, Reason: ReasonUnusable,
		Summary: "ng cannot read every copy of redis-8",
		Detail:  "./b/.ng/services/redis-8/service.toml: unknown key \"imgae\"",
	}}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("CheckCheckouts() first line =\n%#v\nwant\n%#v", got[0], want)
	}
}
