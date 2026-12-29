package tracker

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

const settings = "prefix = \"api\"\nowner = \"northgain\"\n"

func apiFile() ng.TrackerFile {
	return ng.TrackerFile{Tracker: "github-projects", Level: ng.TrackerOnMac, Prefix: "api", Settings: []byte(settings)}
}

func api42() ng.Ticket {
	return ng.Ticket{Prefix: "api", Number: 42}
}

func TestGet_RunsTheScriptWithTheSettingsAndReadsItsReply(t *testing.T) {
	reply := `{"title": "Fix login", "body": "", "repo": "https://github.com/northgain/cli", "branch": "42-fix-login", "closing": "Closes northgain/cli#42"}`
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: reply}, nil)}

	got, err := New(runner, "/m").Get(t.Context(), apiFile(), api42())
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"/m/trackers/github-projects/ng-tracker", "get", "api-42"}; !slices.Equal(runner.Last().Command(), want) {
		t.Errorf("ran %q, want %q", runner.Last().Command(), want)
	}
	if input := runner.Last().Options.Input; input != settings {
		t.Errorf("input = %q, want the settings file as written", input)
	}
	repo, err := ng.ParseRepo("https://github.com/northgain/cli")
	if err != nil {
		t.Fatal(err)
	}
	want := ng.TicketDetails{Title: "Fix login", Repo: repo, Branch: "42-fix-login", Closing: "Closes northgain/cli#42"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Get = %+v, want %+v", got, want)
	}
}

func TestGet_SaysWhichScriptPrintedAReplyNgCannotUse(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "not json"}, nil)}

	_, err := New(runner, "/m").Get(t.Context(), apiFile(), api42())

	if err == nil || !strings.HasPrefix(err.Error(), "github-projects get api-42: the reply is not one JSON object") {
		t.Errorf("Get = %v, want an error naming the script and the ticket", err)
	}
}

func TestStart_RunsTheScriptWithTheSettings(t *testing.T) {
	runner := &commandtest.Runner{}

	if err := New(runner, "/m").Start(t.Context(), apiFile(), api42()); err != nil {
		t.Fatal(err)
	}

	if want := []string{"/m/trackers/github-projects/ng-tracker", "start", "api-42"}; !slices.Equal(runner.Last().Command(), want) {
		t.Errorf("ran %q, want %q", runner.Last().Command(), want)
	}
	if input := runner.Last().Options.Input; input != settings {
		t.Errorf("input = %q, want the settings file as written", input)
	}
}

func TestStart_SaysWhyTheScriptFailedInItsOwnWords(t *testing.T) {
	failed := &command.ExitError{Name: "ng-tracker", Code: 1}
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "no issue 42\nmore\n"}, failed)}

	err := New(runner, "/m").Start(t.Context(), apiFile(), api42())

	if err == nil || err.Error() != "github-projects start api-42: no issue 42" {
		t.Errorf("Start = %v, want the script's first line", err)
	}
	var exit *command.ExitError
	if !errors.As(err, &exit) {
		t.Errorf("Start = %v, want the exit error kept", err)
	}
}

func TestRun_RefusesWhatCannotBecomeAPathOrAnArgument(t *testing.T) {
	tests := []struct {
		name   string
		dir    string
		file   ng.TrackerFile
		ticket ng.Ticket
		want   string
	}{
		{name: "no home directory", file: apiFile(), ticket: api42(), want: "the home directory is not known"},
		{name: "a tracker that climbs out of its folder", dir: "/m", file: ng.TrackerFile{Tracker: ".."}, ticket: api42(), want: `".." cannot name a tracker`},
		{name: "a ticket that reads as an option", dir: "/m", file: apiFile(), ticket: ng.Ticket{Prefix: "-x", Number: 1}, want: `"-x-1" is not a ticket`},
		{name: "a ticket with no number", dir: "/m", file: apiFile(), ticket: ng.Ticket{Prefix: "api"}, want: `"api-0" is not a ticket`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{}

			err := New(runner, tt.dir).Start(t.Context(), tt.file, tt.ticket)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Start = %v, want an error holding %q", err, tt.want)
			}
			if len(runner.Calls) != 0 {
				t.Errorf("ran %q, want nothing run", runner.Commands())
			}
		})
	}
}

func TestGet_SaysTheTrackerIsNotInstalledOnlyWhenItsScriptIsMissing(t *testing.T) {
	tests := []struct {
		name   string
		script string
		want   bool
	}{
		{name: "no script", want: true},
		{name: "a script whose interpreter is missing", script: "#!/no/such/interpreter\n", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configDir := t.TempDir()
			if tt.script != "" {
				folder := filepath.Join(configDir, ng.TrackersDir, apiFile().Tracker)
				if err := os.MkdirAll(folder, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(folder, ng.TrackerScript), []byte(tt.script), 0o700); err != nil {
					t.Fatal(err)
				}
			}

			_, err := New(command.Runner{}, configDir).Get(t.Context(), apiFile(), api42())

			if err == nil || errors.Is(err, ng.ErrTrackerNotInstalled) != tt.want {
				t.Errorf("Get = %v, want an error that says the tracker is not installed: %t", err, tt.want)
			}
		})
	}
}
