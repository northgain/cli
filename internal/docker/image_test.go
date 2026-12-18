package docker

import (
	"archive/tar"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
)

func TestBaseImage_TagIsStableForTheSameFiles(t *testing.T) {
	installs := []string{"RUN echo one\n", "RUN echo two\n"}

	first := NewBaseImage(nil, installs).Tag()
	second := NewBaseImage(nil, installs).Tag()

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
		{name: "a file's content", change: func(files map[string]string) { files["boot.sh"] += "x" }},
		{name: "a file's name", change: func(files map[string]string) {
			files["boot.sh.renamed"] = files["boot.sh"]
			delete(files, "boot.sh")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			image := NewBaseImage(nil, []string{"RUN echo one\n"})
			changed := maps.Clone(image.files)

			tt.change(changed)

			if tagOf(changed) == image.Tag() {
				t.Errorf("tag stayed %s", image.Tag())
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
	repository, tag, _ := strings.Cut(image.Tag(), ":")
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
			want := []string{"docker", "image", "ls", "--filter", "reference=" + image.Tag(), "--format", "{{json .}}"}
			if !slices.Equal(runner.calls[0], want) {
				t.Errorf("ran %q, want %q", runner.calls[0], want)
			}
		})
	}
}

func TestBaseImage_BuildSendsItsFilesWithItsTagAndNgsLabel(t *testing.T) {
	runner := &fakeRunner{}
	image := NewBaseImage(runner, []string{"RUN echo harness\n"})

	if err := image.Build(t.Context(), func(string) {}); err != nil {
		t.Fatalf("Build: %v", err)
	}

	want := []string{"docker", "build", "--progress=plain", "--tag", image.Tag(), "--label", "ng=1", "-"}
	if !slices.Equal(runner.calls[0], want) {
		t.Errorf("ran %q, want %q", runner.calls[0], want)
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
	if tagOf(sent) != image.Tag() {
		t.Errorf("the files sent are not the files tagged %s", image.Tag())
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

// fakeDocker holds images, each a tag and when it was built, and a container made from each tag in used.
// removed collects each image docker image rm is asked for, and refused names those it fails to remove.
type fakeDocker struct {
	images  [][2]string
	used    []string
	refused []string
	removed []string
	failing string
}

func (d *fakeDocker) reply(args []string) (command.Result, error) {
	switch {
	case args[0] == d.failing:
		return command.Result{Stderr: "Cannot connect to the Docker daemon\n"}, &command.ExitError{Name: "docker", Code: 1}
	case args[0] == "image" && args[1] == "ls":
		var stdout strings.Builder
		for _, image := range d.images {
			if args[3] != "reference=ng-base" && args[3] != "reference=ng-base:"+image[0] {
				continue
			}
			if slices.Contains(d.removed, image[0]) {
				continue
			}
			stdout.WriteString(`{"ID":"8e0863aa6467","Repository":"ng-base","Tag":"` + image[0] + `"}` + "\n")
		}
		return command.Result{Stdout: stdout.String()}, nil
	case args[0] == "image" && args[1] == "inspect":
		for _, image := range d.images {
			if "ng-base:"+image[0] == args[2] && !slices.Contains(d.removed, image[0]) {
				return command.Result{Stdout: `{"Id":"sha256:d6aab5a19f98","Created":"` + image[1] + `"}` + "\n"}, nil
			}
		}
		return command.Result{Stderr: "Error response from daemon: No such image: " + args[2] + "\n"}, &command.ExitError{Name: "docker", Code: 1}
	case args[0] == "container":
		if slices.Contains(d.used, strings.TrimPrefix(args[4], "ancestor=ng-base:")) {
			return command.Result{Stdout: `{"ID":"4c1e9f0a2b3d"}` + "\n"}, nil
		}
	case args[0] == "image" && args[1] == "rm":
		tag := strings.TrimPrefix(args[2], "ng-base:")
		if slices.Contains(d.refused, tag) {
			return command.Result{Stderr: "Error response from daemon: conflict: unable to remove repository reference\n"}, &command.ExitError{Name: "docker", Code: 1}
		}
		d.removed = append(d.removed, tag)
	}
	return command.Result{}, nil
}

func TestBaseImage_RemoveOlder(t *testing.T) {
	current := tagName(NewBaseImage(nil, nil).Tag())
	const (
		before = "2026-12-17T17:00:00.5Z"
		built  = "2026-12-18T17:00:00.5Z"
		after  = "2026-12-19T17:00:00.5Z"
	)
	tests := []struct {
		name   string
		docker fakeDocker
		want   []string
	}{
		{
			name:   "an older ng-base no container uses is removed",
			docker: fakeDocker{images: [][2]string{{current, built}, {"00000000000000aa", before}}},
			want:   []string{"00000000000000aa"},
		},
		{
			name:   "an older ng-base a container was made from is kept",
			docker: fakeDocker{images: [][2]string{{current, built}, {"00000000000000aa", before}}, used: []string{"00000000000000aa"}},
		},
		{
			name:   "a newer ng-base is kept, as the newer ng may be about to use it",
			docker: fakeDocker{images: [][2]string{{current, built}, {"00000000000000bb", after}}},
		},
		{
			name:   "an ng-base built a moment before this one, in the same second, is removed",
			docker: fakeDocker{images: [][2]string{{current, built}, {"00000000000000aa", "2026-12-18T17:00:00.1Z"}}},
			want:   []string{"00000000000000aa"},
		},
		{
			name:   "an untagged ng-base is kept",
			docker: fakeDocker{images: [][2]string{{current, built}, {"<none>", before}}},
		},
		{
			name:   "nothing is removed when this ng-base is not built",
			docker: fakeDocker{images: [][2]string{{"00000000000000aa", before}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker

			err := NewBaseImage(&fakeRunner{reply: docker.reply}, nil).RemoveOlder(t.Context())

			if err != nil {
				t.Fatalf("RemoveOlder: %v", err)
			}
			if !slices.Equal(docker.removed, tt.want) {
				t.Errorf("removed %q, want %q", docker.removed, tt.want)
			}
		})
	}
}

func TestBaseImage_RemoveOlderListsOnlyNgsOwnImages(t *testing.T) {
	runner := &fakeRunner{}

	if err := NewBaseImage(runner, nil).RemoveOlder(t.Context()); err != nil {
		t.Fatalf("RemoveOlder: %v", err)
	}

	want := []string{"docker", "image", "ls", "--filter", "reference=ng-base", "--filter", "label=ng=1", "--format", "{{json .}}"}
	if !slices.Equal(runner.calls[0], want) {
		t.Errorf("listed %q, want %q", runner.calls[0], want)
	}
}

func TestBaseImage_RemoveOlderTriesEachAndSaysWhyOneStayed(t *testing.T) {
	current := tagName(NewBaseImage(nil, nil).Tag())
	docker := fakeDocker{
		images:  [][2]string{{current, "2026-12-18T17:00:00.5Z"}, {"00000000000000aa", "2026-12-16T17:00:00.5Z"}, {"00000000000000bb", "2026-12-17T17:00:00.5Z"}},
		refused: []string{"00000000000000aa"},
	}

	err := NewBaseImage(&fakeRunner{reply: docker.reply}, nil).RemoveOlder(t.Context())

	if err == nil || !strings.Contains(err.Error(), "remove ng-base:00000000000000aa: Error response from daemon: conflict") {
		t.Errorf("RemoveOlder error = %v, want why ng-base:00000000000000aa stayed", err)
	}
	if want := []string{"00000000000000bb"}; !slices.Equal(docker.removed, want) {
		t.Errorf("removed %q, want %q", docker.removed, want)
	}
}

func TestBaseImage_RemoveOlderPassesOverOneAnotherNgRemovedFirst(t *testing.T) {
	current := tagName(NewBaseImage(nil, nil).Tag())
	docker := fakeDocker{images: [][2]string{{current, "2026-12-18T17:00:00.5Z"}, {"00000000000000aa", "2026-12-17T17:00:00.5Z"}}}
	runner := &fakeRunner{reply: func(args []string) (command.Result, error) {
		if args[0] == "image" && args[1] == "rm" {
			docker.removed = append(docker.removed, "00000000000000aa")
			return command.Result{Stderr: "Error response from daemon: No such image: ng-base:00000000000000aa\n"}, &command.ExitError{Name: "docker", Code: 1}
		}
		return docker.reply(args)
	}}

	if err := NewBaseImage(runner, nil).RemoveOlder(t.Context()); err != nil {
		t.Errorf("RemoveOlder: %v", err)
	}
}

func TestBaseImage_RemoveOlderFailsWhenDockerCannotSay(t *testing.T) {
	current := tagName(NewBaseImage(nil, nil).Tag())
	tests := []struct {
		name   string
		docker fakeDocker
		want   string
	}{
		{
			name:   "the images cannot be listed",
			docker: fakeDocker{failing: "image"},
			want:   "list ng-base images: Cannot connect to the Docker daemon",
		},
		{
			name:   "an image's containers cannot be listed",
			docker: fakeDocker{images: [][2]string{{current, "2026-12-18T17:00:00.5Z"}, {"00000000000000aa", "2026-12-17T17:00:00.5Z"}}, failing: "container"},
			want:   "list the containers of ng-base:00000000000000aa: Cannot connect to the Docker daemon",
		},
		{
			name:   "when an image was built cannot be read",
			docker: fakeDocker{images: [][2]string{{current, "2026-12-18T17:00:00.5Z"}, {"00000000000000aa", "yesterday"}}},
			want:   "read when ng-base:00000000000000aa was built",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docker := tt.docker

			err := NewBaseImage(&fakeRunner{reply: docker.reply}, nil).RemoveOlder(t.Context())

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("RemoveOlder error = %v, want %q", err, tt.want)
			}
		})
	}
}

func tagName(tag string) string {
	_, name, _ := strings.Cut(tag, ":")
	return name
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
