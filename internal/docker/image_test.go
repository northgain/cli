package docker

import (
	"archive/tar"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

func TestBaseImage_TagIsStableForTheSameFiles(t *testing.T) {
	installs := []string{"RUN echo one\n", "RUN echo two\n"}

	first := NewBaseImage(nil, installs).Tag
	second := NewBaseImage(nil, installs).Tag

	if first != second {
		t.Errorf("tags differ for the same files: %s and %s", first, second)
	}
	if !regexp.MustCompile(`^ng-base:[0-9a-f]{16}$`).MatchString(first) {
		t.Errorf("tag = %s, want ng-base: and 16 hex digits", first)
	}
}

func TestBaseImage_TagChangesWhenOneByteChanges(t *testing.T) {
	tests := []struct {
		name   string
		change func(files map[string]string)
	}{
		{name: "a harness's install lines", change: func(files map[string]string) { files[dockerfile] += "x" }},
		{name: "the boot script", change: func(files map[string]string) { files["boot.sh"] += "x" }},
		{name: "the firewall script", change: func(files map[string]string) { files["firewall.sh"] += "x" }},
		{name: "a file's name", change: func(files map[string]string) {
			files["boot.sh.renamed"] = files["boot.sh"]
			delete(files, "boot.sh")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			image := NewBaseImage(nil, []string{"RUN echo one\n"})
			changed := make(map[string]string, len(image.files))
			for name, content := range image.files {
				changed[name] = content
			}

			tt.change(changed)

			if tagOf(changed) == image.Tag {
				t.Errorf("tag stayed %s", image.Tag)
			}
		})
	}
}

func TestBaseImage_HoldsEachHarnessInOrder(t *testing.T) {
	image := NewBaseImage(nil, []string{"RUN echo one\n", "RUN echo two\n"})

	got := image.files[dockerfile]

	inOrder := regexp.MustCompile(`(?s)RUN echo one\n.*RUN echo two\n`)
	if !inOrder.MatchString(got) {
		t.Errorf("Dockerfile does not hold both harnesses in order:\n%s", got)
	}
}

func TestBaseImage_Exists(t *testing.T) {
	image := NewBaseImage(nil, nil)
	repository, tag, _ := strings.Cut(image.Tag, ":")
	entry := func(repository, tag string) string {
		return `{"Containers":"0","CreatedAt":"2026-12-18 09:12:44 -0800 PST","Digest":"\u003cnone\u003e","ID":"5f1c2a9e0b7d","Repository":"` +
			repository + `","Size":"412MB","Tag":"` + tag + `"}` + "\n"
	}
	tests := []struct {
		name   string
		stdout string
		want   bool
	}{
		{name: "the image listed is there", stdout: entry(repository, tag), want: true},
		{name: "an empty list is not there", stdout: "", want: false},
		{name: "another ng-base is not this one", stdout: entry(repository, "0123456789abcdef"), want: false},
		{name: "this tag on another repository is not this one", stdout: entry("ng-base-old", tag), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &fakeRunner{result: command.Result{Stdout: tt.stdout}}

			got, err := NewBaseImage(runner, nil).Exists(t.Context())

			if err != nil {
				t.Fatalf("Exists: %v", err)
			}
			if got != tt.want {
				t.Errorf("Exists = %v, want %v", got, tt.want)
			}
			want := []string{"docker", "image", "ls", "--filter", "reference=" + image.Tag, "--format", "{{json .}}"}
			if !slices.Equal(runner.ran, want) {
				t.Errorf("ran %q, want %q", runner.ran, want)
			}
		})
	}
}

func TestBaseImage_ExistsFailsOnALineItCannotRead(t *testing.T) {
	runner := &fakeRunner{result: command.Result{Stdout: "Repository Tag\n"}}

	_, err := NewBaseImage(runner, nil).Exists(t.Context())

	if err == nil {
		t.Fatal("Exists succeeded on a line that is not JSON")
	}
}

func TestBaseImage_ExistsSaysWhyDockerFailed(t *testing.T) {
	runner := &fakeRunner{
		result: command.Result{Stderr: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?\n"},
		err:    &command.ExitError{Name: "docker", Code: 1},
	}

	_, err := NewBaseImage(runner, nil).Exists(t.Context())

	if err == nil || !strings.Contains(err.Error(), "Cannot connect to the Docker daemon") {
		t.Errorf("Exists error = %v, want docker's own words", err)
	}
	var exit *command.ExitError
	if !errors.As(err, &exit) {
		t.Errorf("Exists error %v does not hold the *command.ExitError", err)
	}
}

func TestBaseImage_BuildSendsItsFilesWithItsTagAndNgsLabel(t *testing.T) {
	runner := &fakeRunner{}
	image := NewBaseImage(runner, []string{"RUN echo harness\n"})

	if err := image.Build(t.Context(), func(string) {}); err != nil {
		t.Fatalf("Build: %v", err)
	}

	want := []string{"docker", "build", "--progress=plain", "--tag", image.Tag, "--label", "ng=1", "-"}
	if !slices.Equal(runner.ran, want) {
		t.Errorf("ran %q, want %q", runner.ran, want)
	}
	sent := unarchive(t, runner.input)
	if !strings.Contains(sent["Dockerfile"], "RUN echo harness\n") || !strings.Contains(sent["Dockerfile"], "ENTRYPOINT") {
		t.Errorf("the Dockerfile sent is not ng-base with the harness:\n%s", sent["Dockerfile"])
	}
	for _, name := range []string{"boot.sh", "firewall.sh", "session.sh", "tmux.conf"} {
		if sent[name] == "" {
			t.Errorf("the build was not sent %s", name)
		}
	}
	if tagOf(sent) != image.Tag {
		t.Errorf("the files sent are not the files tagged %s", image.Tag)
	}
}

func TestBaseImage_BuildPassesOnEachLineDockerWrites(t *testing.T) {
	runner := &fakeRunner{lines: []string{"#1 [internal] load build definition from Dockerfile", "#1 DONE 0.0s"}}
	var got []string

	if err := NewBaseImage(runner, nil).Build(t.Context(), func(line string) { got = append(got, line) }); err != nil {
		t.Fatalf("Build: %v", err)
	}

	if !slices.Equal(got, runner.lines) {
		t.Errorf("output got %q, want %q", got, runner.lines)
	}
}

func TestBaseImage_BuildFailsWhenDockerDoes(t *testing.T) {
	runner := &fakeRunner{err: &command.ExitError{Name: "docker", Code: 1}}

	err := NewBaseImage(runner, nil).Build(t.Context(), func(string) {})

	var exit *command.ExitError
	if !errors.As(err, &exit) {
		t.Errorf("Build error = %v, want docker's exit", err)
	}
}

func unarchive(t *testing.T, archive string) map[string]string {
	t.Helper()
	files := map[string]string{}
	reader := tar.NewReader(strings.NewReader(archive))
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatalf("read the archive sent: %v", err)
		}
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("read %s from the archive sent: %v", header.Name, err)
		}
		files[header.Name] = string(content)
	}
}
