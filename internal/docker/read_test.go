package docker

import (
	"archive/tar"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestRead_RunsTheReadAsTheAgentFromItsFolder(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "0\n"}, nil)}

	got, err := New(runner).Read(t.Context(), ng.ReadSpec{Container: "ng-api", Dir: "/home/agent/api", Command: []string{"/bin/sh", "-c", "x"}})

	if err != nil || got != "0\n" {
		t.Fatalf("Read = %q, %v, want what it printed", got, err)
	}
	want := []string{"docker", "container", "exec", "--user", "agent", "--workdir", "/home/agent/api", "ng-api", "/bin/sh", "-c", "x"}
	if call := runner.Last().Command(); !slices.Equal(call, want) {
		t.Errorf("ran %q, want %q", call, want)
	}
}

func TestRead_SaysWhenTheContainerLacksAProgram(t *testing.T) {
	tests := []struct {
		name        string
		code        int
		wantLacking bool
	}{
		{name: "sh found no program", code: 127, wantLacking: true},
		{name: "the read failed", code: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "sh: 1: exec: /usr/bin/sqlite3: not found\n"}, &command.ExitError{Name: "docker", Code: tt.code})}

			_, err := New(runner).Read(t.Context(), ng.ReadSpec{Container: "ng-api", Dir: "/home/agent/api", Command: []string{"x"}})

			if err == nil || errors.Is(err, ng.ErrLacksProgram) != tt.wantLacking {
				t.Errorf("Read error = %v, want lacking a program %t", err, tt.wantLacking)
			}
		})
	}
}

func TestRead_RefusesOutputThatFilledWhatNgKeeps(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: strings.Repeat("x", command.MaxCapture)}, nil)}

	if _, err := New(runner).Read(t.Context(), ng.ReadSpec{Container: "ng-api", Dir: "/home/agent/api", Command: []string{"x"}}); err == nil {
		t.Error("Read took output ng may have cut")
	}
}

func TestCreateReader_SealsItFromEveryNetworkAndRunsTheReadAsItsEntrypoint(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.InOrder(
		commandtest.Response{Result: command.Result{Stdout: `"sha256:abc"` + "\n"}},
		commandtest.Response{},
	)}
	spec := ng.ReaderSpec{
		Agent: "ng-api", Name: "ng-api_read-0a1b2c3d", Labels: map[string]string{"ng.reader-of": "api"},
		Read: ng.ReadSpec{Dir: "/home/agent/api", Command: []string{"/bin/sh", "-c", "x", "sh"}},
	}

	if err := New(runner).CreateReader(t.Context(), spec); err != nil {
		t.Fatalf("CreateReader: %v", err)
	}

	want := [][]string{
		{"docker", "container", "inspect", "--format", "{{json .Image}}", "ng-api"},
		{
			"docker", "container", "create", "--name", "ng-api_read-0a1b2c3d", "--init", "--network", "none", "--user", "agent", "--workdir", "/home/agent/api",
			"--cap-drop", "ALL", "--pull", "never", "--security-opt", "no-new-privileges", "--memory", "1g", "--pids-limit", "256",
			"--label", "ng.reader-of=api", "--entrypoint", "/bin/sh", "sha256:abc", "-c", "x", "sh",
		},
	}
	if got := runner.Commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("ran\n%q\nwant\n%q", got, want)
	}
}

func TestCreateReader_RefusesAnImageThatIsNotAnID(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `"--privileged"` + "\n"}, nil)}
	spec := ng.ReaderSpec{Agent: "ng-api", Name: "r", Read: ng.ReadSpec{Dir: "/home/agent/api", Command: []string{"x"}}}

	if err := New(runner).CreateReader(t.Context(), spec); err == nil || len(runner.Calls) != 1 {
		t.Errorf("CreateReader = %v after %d runs, want a refusal before it creates anything", err, len(runner.Calls))
	}
}

func TestRunReader_StartsItAttachedAndReturnsWhatItPrinted(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "0\n"}, nil)}

	got, err := New(runner).RunReader(t.Context(), "r")

	if err != nil || got != "0\n" {
		t.Fatalf("RunReader = %q, %v", got, err)
	}
	if call := runner.Last().Command(); !slices.Equal(call, []string{"docker", "container", "start", "--attach", "r"}) {
		t.Errorf("ran %q", call)
	}
}

func TestRemoveReader_IsDoneWhenItIsAlreadyGone(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.InOrder(
		commandtest.Response{Err: &command.ExitError{Name: "docker", Code: 1}},
		commandtest.Response{},
	)}

	if err := New(runner).RemoveReader(t.Context(), "r"); err != nil {
		t.Errorf("RemoveReader = %v, want done", err)
	}
	if call := runner.Calls[0].Command(); !slices.Equal(call, []string{"docker", "container", "rm", "--force", "r"}) {
		t.Errorf("ran %q", call)
	}
}

func TestReaders_ReadsEachNameAndWhenItWasMade(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `{"Names":"r","CreatedAt":"2026-12-31 10:00:00 +0000 UTC"}` + "\n"}, nil)}

	got, err := New(runner).Readers(t.Context(), map[string]string{"ng.reader-of": "api"})

	if err != nil {
		t.Fatalf("Readers: %v", err)
	}
	want := []ng.Reader{{Name: "r", Created: time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)}}
	if len(got) != 1 || got[0].Name != want[0].Name || !got[0].Created.Equal(want[0].Created) {
		t.Errorf("Readers = %+v, want %+v", got, want)
	}
	if args := runner.Last().Args; !slices.Contains(args, "label=ng.reader-of=api") {
		t.Errorf("ran %q, want it filtered by the label", args)
	}
}

func TestGivenSecrets_AreTheValuesOfTheNamedVariablesAlone(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: `["PATH=/usr/bin","GH_TOKEN=ghp_x","ACME_TOKEN=tok-y","EMPTY_TOKEN="]` + "\n"}, nil)}

	got, err := New(runner).GivenSecrets(t.Context(), "ng-api", []string{"GH_TOKEN", "ACME_TOKEN", "EMPTY_TOKEN"})

	if err != nil {
		t.Fatalf("GivenSecrets: %v", err)
	}
	values := make([]string, 0, len(got))
	for _, secret := range got {
		values = append(values, secret.Reveal())
	}
	if !slices.Equal(values, []string{"ghp_x", "tok-y"}) {
		t.Errorf("GivenSecrets = %q, want ghp_x and tok-y", values)
	}
}

func TestCopyIn_CopiesWhatItKeepsUnderTheFoldersAboveItAndStopsAtTheMost(t *testing.T) {
	file := func(name, content string) tarEntry {
		return tarEntry{header: owned(tar.TypeReg, name, 0o644), content: content}
	}
	archive, err := tarOf([]tarEntry{
		{header: owned(tar.TypeDir, "opencode/", 0o700)},
		file("opencode/.ng", "mark\n"),
		file("opencode/log.txt", "left out by keep\n"),
		file("opencode/opencode.db", "12345"),
		file("opencode/opencode.db-wal", "678"),
		file("opencode/opencode.db-shm", "past the most"),
	})
	if err != nil {
		t.Fatal(err)
	}
	runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
		if call.Options.Stdout != nil {
			return command.Result{Stdout: archive}, nil
		}
		return command.Result{}, nil
	}}
	spec := ng.CopySpec{From: "ng-api", To: "r", Folder: ".local/share/opencode", Keep: []string{"opencode.db"}, Most: 8}

	got, err := New(runner).CopyIn(t.Context(), spec)

	if err != nil {
		t.Fatalf("CopyIn: %v", err)
	}
	if got.CutAt != "opencode.db-shm" {
		t.Errorf("CutAt = %q, want opencode.db-shm", got.CutAt)
	}
	var into commandtest.Call
	for _, call := range runner.Calls {
		if call.Options.Stdin != nil {
			into = call
		}
	}
	if want := []string{"docker", "container", "cp", "--archive", "-", "r:/"}; !slices.Equal(into.Command(), want) {
		t.Errorf("copied in with %q, want %q", into.Command(), want)
	}
	names := archiveNames(t, into.Streamed)
	want := []string{"home/agent/.local/", "home/agent/.local/share/", "home/agent/.local/share/opencode/",
		"home/agent/.local/share/opencode/opencode.db", "home/agent/.local/share/opencode/opencode.db-wal"}
	if !slices.Equal(names, want) {
		t.Errorf("copied %q, want %q", names, want)
	}
}

func TestKeepWithin_RefusesAnEntryOutsideTheFolder(t *testing.T) {
	archive, err := tarOf([]tarEntry{{header: owned(tar.TypeReg, "opencode/../../.bashrc", 0o644), content: "x"}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := keepWithin(strings.NewReader(archive), io.Discard, ".local/share/opencode", nil, 1<<20); err == nil {
		t.Error("keepWithin passed on an entry outside the folder")
	}
}

func archiveNames(t *testing.T, archive string) []string {
	t.Helper()
	var names []string
	reader := tar.NewReader(strings.NewReader(archive))
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return names
		}
		if err != nil {
			t.Fatalf("read the archive: %v", err)
		}
		names = append(names, header.Name)
	}
}
