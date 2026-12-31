package docker

import (
	"archive/tar"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
	"github.com/northgain/cli/internal/ng"
)

func TestBaseImage_HoldsEachHarnessInOrder(t *testing.T) {
	image := BaseImage([]string{"RUN echo one\n", "RUN echo two\n"})

	got := image.Files[ng.Dockerfile].Text

	inOrder := regexp.MustCompile(`(?s)RUN echo one\n.*RUN echo two\n`)
	if !inOrder.MatchString(got) {
		t.Errorf("Dockerfile does not hold both harnesses in order:\n%s", got)
	}
}

func TestBaseImage_HoldsTheActivityProgramWithoutItsTests(t *testing.T) {
	files := BaseImage(nil).Files

	if files["activity/main.go"].Text == "" {
		t.Error("the image is built without activity/main.go")
	}
	for name := range files {
		if strings.HasSuffix(name, "_test.go") {
			t.Errorf("the image is built from %s, so a change to a test would build a new image", name)
		}
	}
}

func TestCLI_ImageExists(t *testing.T) {
	image := BaseImage(nil)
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
			runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: tt.stdout}, nil)}

			got, err := New(runner).ImageExists(t.Context(), image)

			if err != nil {
				t.Fatalf("ImageExists: %v", err)
			}
			if got != tt.want {
				t.Errorf("ImageExists = %v, want %v", got, tt.want)
			}
			want := []string{"docker", "image", "ls", "--filter", "reference=" + image.Tag(), "--format", "{{json .}}"}
			if !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func TestCLI_BuildImageSendsItsFilesWithItsTagAndNgsLabel(t *testing.T) {
	runner := &commandtest.Runner{}
	image := BaseImage([]string{"RUN echo harness\n"})

	if err := New(runner).BuildImage(t.Context(), image, func(string) {}); err != nil {
		t.Fatalf("BuildImage: %v", err)
	}

	want := []string{"docker", "build", "--progress=plain", "--tag", image.Tag(), "--label", "ng=1", "-"}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
	}
	sent := unarchive(t, runner.Calls[0].Options.Input)
	if !strings.Contains(sent["Dockerfile"].Text, "RUN echo harness\n") || !strings.Contains(sent["Dockerfile"].Text, "ENTRYPOINT") {
		t.Errorf("the Dockerfile sent is not ng-base with the harness:\n%s", sent["Dockerfile"].Text)
	}
	for _, name := range []string{"boot.sh", "firewall.sh", "session.sh", "tmux.conf"} {
		if sent[name].Text == "" {
			t.Errorf("the build was not sent %s", name)
		}
	}
	if (ng.Image{Repository: image.Repository, Files: sent}).Tag() != image.Tag() {
		t.Errorf("the files sent are not the files tagged %s", image.Tag())
	}
}

func TestCLI_BuildImagePassesEachArgumentInOrder(t *testing.T) {
	runner := &commandtest.Runner{}
	image := ng.Image{Repository: "ng-kind-worker", Files: map[string]ng.ImageFile{"Dockerfile": {Text: "ARG BASE\nFROM ${BASE}\n"}},
		Args: map[string]string{"BASE": "ng-base:0123456789abcdef", "A": "1"}}

	if err := New(runner).BuildImage(t.Context(), image, func(string) {}); err != nil {
		t.Fatalf("BuildImage: %v", err)
	}

	want := []string{"docker", "build", "--progress=plain", "--tag", image.Tag(), "--label", "ng=1",
		"--build-arg", "A=1", "--build-arg", "BASE=ng-base:0123456789abcdef", "-"}
	if !slices.Equal(runner.Calls[0].Command(), want) {
		t.Errorf("ran %q, want %q", runner.Calls[0].Command(), want)
	}
}

func TestCLI_BuildImageSendsAScriptThatCanRun(t *testing.T) {
	runner := &commandtest.Runner{}
	files := map[string]ng.ImageFile{"Dockerfile": {Text: "FROM scratch\n"}, "tools/lint": {Text: "#!/bin/sh\n", Executable: true}}

	if err := New(runner).BuildImage(t.Context(), ng.Image{Repository: "ng-kind-worker", Files: files}, func(string) {}); err != nil {
		t.Fatalf("BuildImage: %v", err)
	}

	if sent := unarchive(t, runner.Calls[0].Options.Input); !maps.Equal(sent, files) {
		t.Errorf("sent %v, want %v", sent, files)
	}
}

func TestCLI_BuildImagePassesOnEachLineDockerWrites(t *testing.T) {
	runner := &commandtest.Runner{Lines: []string{"#1 [internal] load build definition from Dockerfile", "#1 DONE 0.0s"}}
	var got []string

	if err := New(runner).BuildImage(t.Context(), BaseImage(nil), func(line string) { got = append(got, line) }); err != nil {
		t.Fatalf("BuildImage: %v", err)
	}

	if !slices.Equal(got, runner.Lines) {
		t.Errorf("output got %q, want %q", got, runner.Lines)
	}
}

func TestCLI_BuildImageFailsWhenDockerDoes(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{}, &command.ExitError{Name: "docker", Code: 1})}

	err := New(runner).BuildImage(t.Context(), BaseImage(nil), func(string) {})

	var exit *command.ExitError
	if !errors.As(err, &exit) {
		t.Errorf("BuildImage error = %v, want docker's exit", err)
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

func (d *fakeDocker) reply(call commandtest.Call) (command.Result, error) {
	args := call.Args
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

func TestCLI_RemoveOlderImages(t *testing.T) {
	current := tagName(BaseImage(nil).Tag())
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

			err := New(&commandtest.Runner{Reply: docker.reply}).RemoveOlderImages(t.Context(), BaseImage(nil))

			if err != nil {
				t.Fatalf("RemoveOlderImages: %v", err)
			}
			if !slices.Equal(docker.removed, tt.want) {
				t.Errorf("removed %q, want %q", docker.removed, tt.want)
			}
		})
	}
}

func TestCLI_RemoveOlderImagesListsOnlyNgsOwnImagesOfItsRepository(t *testing.T) {
	tests := []struct {
		name  string
		image ng.Image
		want  string
	}{
		{name: "ng-base", image: BaseImage(nil), want: "reference=ng-base"},
		{name: "a kind's own image", image: ng.Image{Repository: "ng-kind-worker"}, want: "reference=ng-kind-worker"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &commandtest.Runner{}

			if err := New(runner).RemoveOlderImages(t.Context(), tt.image); err != nil {
				t.Fatalf("RemoveOlderImages: %v", err)
			}

			want := []string{"docker", "image", "ls", "--filter", tt.want, "--filter", "label=ng=1", "--format", "{{json .}}"}
			if !slices.Equal(runner.Calls[0].Command(), want) {
				t.Errorf("listed %q, want %q", runner.Calls[0].Command(), want)
			}
		})
	}
}

func TestCLI_RemoveOlderImagesTriesEachAndSaysWhyOneStayed(t *testing.T) {
	current := tagName(BaseImage(nil).Tag())
	docker := fakeDocker{
		images:  [][2]string{{current, "2026-12-18T17:00:00.5Z"}, {"00000000000000aa", "2026-12-16T17:00:00.5Z"}, {"00000000000000bb", "2026-12-17T17:00:00.5Z"}},
		refused: []string{"00000000000000aa"},
	}

	err := New(&commandtest.Runner{Reply: docker.reply}).RemoveOlderImages(t.Context(), BaseImage(nil))

	if err == nil || !strings.Contains(err.Error(), "remove ng-base:00000000000000aa: Error response from daemon: conflict") {
		t.Errorf("RemoveOlderImages error = %v, want why ng-base:00000000000000aa stayed", err)
	}
	if want := []string{"00000000000000bb"}; !slices.Equal(docker.removed, want) {
		t.Errorf("removed %q, want %q", docker.removed, want)
	}
}

func TestCLI_RemoveOlderImagesPassesOverOneAnotherNgRemovedFirst(t *testing.T) {
	current := tagName(BaseImage(nil).Tag())
	docker := fakeDocker{images: [][2]string{{current, "2026-12-18T17:00:00.5Z"}, {"00000000000000aa", "2026-12-17T17:00:00.5Z"}}}
	runner := &commandtest.Runner{Reply: func(call commandtest.Call) (command.Result, error) {
		args := call.Args
		if args[0] == "image" && args[1] == "rm" {
			docker.removed = append(docker.removed, "00000000000000aa")
			return command.Result{Stderr: "Error response from daemon: No such image: ng-base:00000000000000aa\n"}, &command.ExitError{Name: "docker", Code: 1}
		}
		return docker.reply(call)
	}}

	if err := New(runner).RemoveOlderImages(t.Context(), BaseImage(nil)); err != nil {
		t.Errorf("RemoveOlderImages: %v", err)
	}
}

func TestCLI_RemoveOlderImagesFailsWhenDockerCannotSay(t *testing.T) {
	current := tagName(BaseImage(nil).Tag())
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

			err := New(&commandtest.Runner{Reply: docker.reply}).RemoveOlderImages(t.Context(), BaseImage(nil))

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("RemoveOlderImages error = %v, want %q", err, tt.want)
			}
		})
	}
}

func tagName(tag string) string {
	_, name, _ := strings.Cut(tag, ":")
	return name
}

func unarchive(t *testing.T, archive string) map[string]ng.ImageFile {
	t.Helper()
	files := map[string]ng.ImageFile{}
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
		files[header.Name] = ng.ImageFile{Text: string(content), Executable: header.Mode == 0o755}
	}
}

func TestHubImage_StampsTheVersionOfTheNgThatMadeIt(t *testing.T) {
	source := fstest.MapFS{"go.mod": &fstest.MapFile{Data: []byte("module example\n")}}

	release, other := HubImage(source, "v1.2.3"), HubImage(source, "v1.2.4")

	if release.Args[hubVersionArg] != "v1.2.3" || !strings.Contains(release.Files[ng.Dockerfile].Text, "-X main.stamped=${"+hubVersionArg+"}") {
		t.Errorf("HubImage() args = %v, Dockerfile %q; want the version passed in and stamped", release.Args, release.Files[ng.Dockerfile].Text)
	}
	if release.Hash() == other.Hash() {
		t.Errorf("two versions give one hash %s, want the version part of it", release.Hash())
	}
}

func TestHubImage_ServesAtThePortAndStoreNgReaches(t *testing.T) {
	dockerfile := HubImage(fstest.MapFS{}, "v1.2.3").Files[ng.Dockerfile].Text

	want := `ENTRYPOINT ["/ng", "hub", "serve", "--listen", ":` + strconv.Itoa(ng.HubPort) + `", "--store", "` + ng.HubStoreFile + `"]`
	if !strings.Contains(dockerfile, want) {
		t.Errorf("the hub's Dockerfile does not end %s, so the firewall or ng hub join would miss the hub:\n%s", want, dockerfile)
	}
}
