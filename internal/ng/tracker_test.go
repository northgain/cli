package ng

import (
	"reflect"
	"strings"
	"testing"
)

func mustRepo(t *testing.T, address string) Repo {
	t.Helper()
	repo, err := ParseRepo(address)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestTrackerFilesIn(t *testing.T) {
	repo := mustRepo(t, "https://github.com/northgain/monorepo")
	tests := []struct {
		name string
		path string
		want *TrackerFile
	}{
		{name: "a file in the root", path: ".ng/trackers/github-projects/api.toml",
			want: &TrackerFile{Tracker: "github-projects", Path: ".ng/trackers/github-projects/api.toml", Level: TrackerInRoot}},
		{name: "a file in an app", path: "apps/api/.ng/trackers/linear/web.toml",
			want: &TrackerFile{Tracker: "linear", Path: "apps/api/.ng/trackers/linear/web.toml", App: "apps/api/", Level: TrackerInApp}},
		{name: "an app below a folder named like a trackers folder", path: "tools/.ng/trackers/x/.ng/trackers/linear/web.toml",
			want: &TrackerFile{Tracker: "linear", Path: "tools/.ng/trackers/x/.ng/trackers/linear/web.toml", App: "tools/.ng/trackers/x/", Level: TrackerInApp}},
		{name: "a folder whose name only ends .ng", path: "apps/api.ng/trackers/linear/web.toml"},
		{name: "a file below a tracker's folder", path: ".ng/trackers/linear/sub/web.toml"},
		{name: "a file that is not TOML", path: ".ng/trackers/linear/web.json"},
		{name: "a tracker folder that cannot be a name", path: ".ng/trackers/Linear/web.toml"},
		{name: "a file name that cannot be a name", path: ".ng/trackers/linear/-web.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TrackerFilesIn(repo, []RepoFile{{Path: tt.path, Data: []byte("prefix = \"api\"\n")}})

			var want []TrackerFile
			if tt.want != nil {
				file := *tt.want
				file.Repo, file.Settings = repo, []byte("prefix = \"api\"\n")
				want = []TrackerFile{file}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("TrackerFilesIn(%q) = %+v, want %+v", tt.path, got, want)
			}
		})
	}
}

func TestCheckPrefix(t *testing.T) {
	tests := []struct {
		prefix string
		ok     bool
	}{
		{prefix: "api", ok: true},
		{prefix: "web2", ok: true},
		{prefix: "a" + strings.Repeat("b", 20), ok: true},
		{prefix: "a" + strings.Repeat("b", 21)},
		{prefix: ""},
		{prefix: "2web"},
		{prefix: "my-app"},
		{prefix: "API"},
	}
	for _, tt := range tests {
		t.Run(tt.prefix, func(t *testing.T) {
			if err := CheckPrefix(tt.prefix); (err == nil) != tt.ok {
				t.Errorf("CheckPrefix(%q) = %v, want ok %t", tt.prefix, err, tt.ok)
			}
		})
	}
}

func TestIndexTrackers(t *testing.T) {
	cli := mustRepo(t, "https://github.com/northgain/cli")
	mono := mustRepo(t, "git@github.com:northgain/monorepo.git")
	monoAgain := mustRepo(t, "https://github.com/NorthGain/monorepo")
	mac := TrackerFile{Tracker: "linear", Path: "/Users/me/.config/ng/trackers/linear/api.toml", Level: TrackerOnMac, Prefix: "api"}
	otherMac := TrackerFile{Tracker: "jira", Path: "/Users/me/.config/ng/trackers/jira/api.toml", Level: TrackerOnMac, Prefix: "api"}
	root := TrackerFile{Tracker: "github-projects", Repo: mono, Path: ".ng/trackers/github-projects/api.toml", Level: TrackerInRoot, Prefix: "api"}
	app := TrackerFile{Tracker: "github-projects", Repo: monoAgain, Path: "apps/api/.ng/trackers/github-projects/api.toml", Level: TrackerInApp, Prefix: "api"}
	otherApp := TrackerFile{Tracker: "github-projects", Repo: mono, Path: "apps/web/.ng/trackers/github-projects/api.toml", Level: TrackerInApp, Prefix: "api"}
	otherRepo := TrackerFile{Tracker: "github-projects", Repo: cli, Path: ".ng/trackers/github-projects/api.toml", Level: TrackerInRoot, Prefix: "api"}
	web := TrackerFile{Tracker: "github-projects", Repo: cli, Path: ".ng/trackers/github-projects/web.toml", Level: TrackerInRoot, Prefix: "web"}

	tests := []struct {
		name  string
		files []TrackerFile
		// want is the file that defines api, and is the zero file when none does.
		want  TrackerFile
		clash string
	}{
		{name: "no file defines the prefix", files: []TrackerFile{web}},
		{name: "only the Mac defines it", files: []TrackerFile{mac, web}, want: mac},
		{name: "a repo's root beats the Mac", files: []TrackerFile{mac, root}, want: root},
		{name: "an app beats its repo's root, by any address of the repo", files: []TrackerFile{root, app, mac}, want: app},
		{name: "two files on the Mac clash", files: []TrackerFile{mac, otherMac},
			clash: "/Users/me/.config/ng/trackers/jira/api.toml and /Users/me/.config/ng/trackers/linear/api.toml"},
		{name: "two repos clash", files: []TrackerFile{root, otherRepo},
			clash: "github.com/northgain/cli/.ng/trackers/github-projects/api.toml and github.com/northgain/monorepo/.ng/trackers/github-projects/api.toml"},
		{name: "two repos clash though one has an app's file", files: []TrackerFile{app, otherRepo},
			clash: "github.com/NorthGain/monorepo/apps/api/.ng/trackers/github-projects/api.toml and github.com/northgain/cli/.ng/trackers/github-projects/api.toml"},
		{name: "two apps in one repo clash", files: []TrackerFile{app, otherApp, root},
			clash: "github.com/NorthGain/monorepo/apps/api/.ng/trackers/github-projects/api.toml and github.com/northgain/monorepo/apps/web/.ng/trackers/github-projects/api.toml"},
		{name: "two files on the Mac do not clash when a repo defines it", files: []TrackerFile{mac, otherMac, root}, want: root},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			index := IndexTrackers(tt.files)

			if got := index.Winners["api"]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Winners[api] = %+v, want %+v", got, tt.want)
			}
			got, clashed := index.Clashes["api"]
			want := Diagnostic{
				Severity: SeverityError, Reason: ReasonAlreadyExists,
				Summary: `two tracker files define the prefix "api"`, Detail: tt.clash,
			}
			if clashed != (tt.clash != "") || (clashed && got != want) {
				t.Errorf("Clashes[api] = %+v, %t, want %+v when %q", got, clashed, want, tt.clash)
			}
		})
	}
}

func TestIndexTrackers_IndexesEveryPrefix(t *testing.T) {
	cli := mustRepo(t, "https://github.com/northgain/cli")
	web := TrackerFile{Tracker: "linear", Repo: cli, Path: ".ng/trackers/linear/web.toml", Level: TrackerInRoot, Prefix: "web"}
	api := TrackerFile{Tracker: "linear", Repo: cli, Path: ".ng/trackers/linear/api.toml", Level: TrackerInRoot, Prefix: "api"}
	apiAgain := TrackerFile{Tracker: "jira", Repo: cli, Path: ".ng/trackers/jira/api.toml", Level: TrackerInRoot, Prefix: "api"}

	index := IndexTrackers([]TrackerFile{web, api, apiAgain})

	if len(index.Winners) != 1 || !reflect.DeepEqual(index.Winners["web"], web) {
		t.Errorf("Winners = %+v, want only web", index.Winners)
	}
	if _, clashed := index.Clashes["api"]; len(index.Clashes) != 1 || !clashed {
		t.Errorf("Clashes = %+v, want only api", index.Clashes)
	}
}

func TestWhere_DropsWhatWouldDriveTheTerminal(t *testing.T) {
	file := TrackerFile{Repo: mustRepo(t, "https://github.com/northgain/cli"), Path: "apps/\x1b]0;x\x07a/.ng/trackers/linear/api.toml", Level: TrackerInApp}

	if got, want := file.Where(), "github.com/northgain/cli/apps/]0;xa/.ng/trackers/linear/api.toml"; got != want {
		t.Errorf("Where() = %q, want %q", got, want)
	}
}

func TestParseTicket(t *testing.T) {
	tests := []struct {
		text string
		want Ticket
		ok   bool
	}{
		{text: "api-42", want: Ticket{Prefix: "api", Number: 42}, ok: true},
		{text: "web2-1", want: Ticket{Prefix: "web2", Number: 1}, ok: true},
		{text: "api-042"},
		{text: "api-0"},
		{text: "api-1234567890"},
		{text: "api"},
		{text: "42"},
		{text: "my-app-42"},
		{text: "API-42"},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			got, ok := ParseTicket(tt.text)
			if got != tt.want || ok != tt.ok {
				t.Errorf("ParseTicket(%q) = %+v, %t, want %+v, %t", tt.text, got, ok, tt.want, tt.ok)
			}
			if ok && got.String() != tt.text {
				t.Errorf("String() = %q, want %q", got.String(), tt.text)
			}
		})
	}
}

func TestParseTicketReply(t *testing.T) {
	reply := `{"title": "Fix login", "body": "It fails.", "repo": "https://github.com/northgain/cli", "closing": "Closes northgain/cli#42"}`

	got, err := ParseTicketReply([]byte(reply))
	if err != nil {
		t.Fatal(err)
	}

	want := TicketDetails{
		Title: "Fix login", Body: "It fails.", Repo: mustRepo(t, "https://github.com/northgain/cli"), Closing: "Closes northgain/cli#42",
	}
	if got != want {
		t.Errorf("ParseTicketReply = %+v, want %+v", got, want)
	}
}

func TestParseTicketReply_DropsWhatWouldDriveTheTerminal(t *testing.T) {
	reply := `{"title": "Fix\u001b]0;x\u0007 login", "body": "Line one.\n\tLine two.\u001b[2J", "repo": "https://github.com/northgain/cli", "closing": "Closes #42\u001b[1A"}`

	got, err := ParseTicketReply([]byte(reply))
	if err != nil {
		t.Fatal(err)
	}

	if got.Title != "Fix]0;x login" || got.Body != "Line one.\n\tLine two.[2J" || got.Closing != "Closes #42[1A" {
		t.Errorf("ParseTicketReply = %q, %q, %q, want the control characters gone and line ends and tabs kept", got.Title, got.Body, got.Closing)
	}
}

func TestParseTicketReply_TakesAnEmptyBodyAndClosing(t *testing.T) {
	reply := `{"title": "Fix login", "body": "", "repo": "git@github.com:northgain/cli.git", "closing": ""}`

	got, err := ParseTicketReply([]byte(reply))
	if err != nil {
		t.Fatal(err)
	}

	if got.Body != "" || got.Closing != "" {
		t.Errorf("ParseTicketReply = %+v", got)
	}
}

// A tracker written before agents started on the default branch still prints the branch, which ng no longer uses.
func TestParseTicketReply_IgnoresABranch(t *testing.T) {
	for _, branch := range []string{`"42-fix-login"`, `"-f"`, `""`, "null"} {
		reply := `{"title": "Fix login", "body": "", "repo": "https://github.com/northgain/cli", "branch": ` + branch + `, "closing": ""}`

		got, err := ParseTicketReply([]byte(reply))

		if want := (TicketDetails{Title: "Fix login", Repo: mustRepo(t, "https://github.com/northgain/cli")}); err != nil || got != want {
			t.Errorf("ParseTicketReply(%s) = %+v, %v, want %+v", reply, got, err, want)
		}
	}
}

func TestParseTicketReply_RefusesWhatItCannotUse(t *testing.T) {
	valid := map[string]string{
		"title": `"Fix login"`, "body": `""`, "repo": `"https://github.com/northgain/cli"`, "closing": `""`,
	}
	with := func(key, value string) string {
		var fields []string
		for _, k := range []string{"title", "body", "repo", "closing"} {
			v := valid[k]
			if k == key {
				v = value
			}
			if v != "" {
				fields = append(fields, `"`+k+`": `+v)
			}
		}
		return "{" + strings.Join(fields, ", ") + "}"
	}
	tests := []struct {
		name  string
		reply string
		want  string
	}{
		{name: "not JSON", reply: "Fix login", want: "is not one JSON object"},
		{name: "a key ng does not read", reply: strings.TrimSuffix(with("", ""), "}") + `, "url": "x"}`, want: `unknown field "url"`},
		{name: "two objects", reply: with("", "") + with("", ""), want: "holds more than one JSON object"},
		{name: "no closing", reply: with("closing", ""), want: "has no closing"},
		{name: "a title that is null", reply: with("title", "null"), want: "has no title"},
		{name: "a blank title", reply: with("title", `" "`), want: "has an empty title"},
		{name: "a repo that reads as an option", reply: with("repo", `"--upload-pack=x"`), want: "has a repo that must be the address of a git repo"},
		{name: "a repo with a token", reply: with("repo", `"https://ghp_x@github.com/northgain/cli"`), want: "password or token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseTicketReply([]byte(tt.reply))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("ParseTicketReply(%s) = %v, want an error holding %q", tt.reply, err, tt.want)
			}
		})
	}
}

func TestSafeTitle_DropsControlsAndLimitsLength(t *testing.T) {
	long := strings.Repeat("a", mostTitle+1)
	tests := []struct {
		name  string
		title string
		want  string
	}{
		{name: "a plain title", title: "read a service's files", want: "read a service's files"},
		{name: "escapes and a bidi override are dropped", title: "read\x1b]0;x\x07 a\u202e service's files", want: "read]0;x a service's files"},
		{name: "lines and tabs become one space", title: " read\na\t\tservice's \r\n files ", want: "read a service's files"},
		{name: "a title of the most runes is kept whole", title: long[1:], want: long[1:]},
		{name: "a longer title is cut and marked", title: long, want: long[:mostTitle-1] + "…"},
		{name: "a cut between words leaves no space before the mark", title: strings.Repeat("a", mostTitle-2) + " bc", want: strings.Repeat("a", mostTitle-2) + "…"},
		{name: "a cut counts runes, not bytes", title: strings.Repeat("é", mostTitle+1), want: strings.Repeat("é", mostTitle-1) + "…"},
		{name: "nothing but controls", title: "\x1b\x07\n", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := safeTitle(tt.title); got != tt.want {
				t.Errorf("safeTitle(%q) = %q, want %q", tt.title, got, tt.want)
			}
		})
	}
}

func TestTrackerOutdated_WarnsOnlyOfASeedInstallingWouldUpdate(t *testing.T) {
	seed := func(state ShippedState) *TrackerSeed {
		return &TrackerSeed{Name: "github-projects", Dir: "/c/trackers/github-projects", Files: []ShippedFile{{State: state}}}
	}
	tests := []struct {
		name string
		seed *TrackerSeed
		want *Diagnostic
	}{
		{name: "a tracker ng does not ship"},
		{name: "a seed as ng ships it", seed: seed(ShippedCurrent)},
		{name: "a seed the user edited", seed: seed(ShippedEdited)},
		{
			name: "a seed an older ng installed",
			seed: seed(ShippedOutdated),
			want: &Diagnostic{
				Severity: SeverityWarning,
				Reason:   ReasonOutdated,
				Summary:  "the github-projects tracker on this Mac is outdated",
				Detail:   "/c/trackers/github-projects",
				Fix:      "ng setup, then Install tracker",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TrackerOutdated(tt.seed)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("TrackerOutdated() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
