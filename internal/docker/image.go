package docker

import (
	"archive/tar"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

//go:embed image hubimage
var imageFiles embed.FS

const (
	imageDir = "image"
	// hubDockerfile sits outside imageDir, so a change to it builds no new ng-base.
	hubDockerfile = "hubimage/" + ng.Dockerfile
	// hubVersionArg passes the version of the ng that made the hub into its build, which stamps it into the hub's binary.
	hubVersionArg = "NG_VERSION"
	template      = ng.Dockerfile + ".tmpl"
)

// BaseImage is ng-base, the image every agent runs on: ng's sandbox and boot, and installs, each harness's Dockerfile lines, in order.
// It panics on embedded files it cannot read, which only a broken build of ng can have.
func BaseImage(installs []string) ng.Image {
	sub, err := fs.Sub(imageFiles, imageDir)
	if err != nil {
		panic(fmt.Sprintf("docker: read the embedded image files: %v", err))
	}
	files := mustFilesOf(sub)
	files[ng.Dockerfile] = ng.ImageFile{Text: withInstalls(files[template].Text, installs)}
	delete(files, template)
	return ng.Image{Repository: ng.BaseRepository, Files: files}
}

// HubImage is the hub's image, compiled from source, ng's own, and stamped with version, the ng that made it: it has no repository until ng.HubFor gives it one.
// It panics on files it cannot read, which only a broken build of ng can have.
func HubImage(source fs.FS, version string) ng.Image {
	files := mustFilesOf(source)
	dockerfile, err := imageFiles.ReadFile(hubDockerfile)
	if err != nil {
		panic(fmt.Sprintf("docker: read the hub's Dockerfile: %v", err))
	}
	files[ng.Dockerfile] = ng.ImageFile{Text: string(dockerfile)}
	return ng.Image{Files: files, Args: map[string]string{hubVersionArg: version}}
}

// Tests and their data are no part of an image, so a change to one builds no new image.
func mustFilesOf(fsys fs.FS) map[string]ng.ImageFile {
	files := map[string]ng.ImageFile{}
	err := fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && entry.Name() == "testdata":
			return fs.SkipDir
		case entry.IsDir() || strings.HasSuffix(name, "_test.go"):
			return nil
		}
		content, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err //nolint:wrapcheck // it names the file, and the panic below says what was being read
		}
		files[name] = ng.ImageFile{Text: string(content)}
		return nil
	})
	if err != nil {
		panic(fmt.Sprintf("docker: read an image's files: %v", err))
	}
	return files
}

func withInstalls(text string, installs []string) string {
	var filled strings.Builder
	parsed, err := texttemplate.New(ng.Dockerfile).Parse(text)
	if err == nil {
		err = parsed.Execute(&filled, installs)
	}
	if err != nil {
		panic(fmt.Sprintf("docker: fill the embedded Dockerfile: %v", err))
	}
	return filled.String()
}

type imageEntry struct {
	Repository string
	Tag        string
	Digest     string
}

type imageDetail struct {
	Created time.Time
}

func (e imageEntry) reference() string {
	return e.Repository + ":" + e.Tag
}

type containerEntry struct {
	ID    string
	Names string
}

// ImageExists reports whether Docker holds image, by its tag.
func (c CLI) ImageExists(ctx context.Context, image ng.Image) (bool, error) {
	return exists(ctx, c.runner, image.Tag())
}

// exists reports whether Docker holds the image reference names, by its tag or its digest, written with or without docker.io.
func exists(ctx context.Context, r runner, reference string) (bool, error) {
	repository, tag, digest := splitImage(reference)
	args := []string{"image", "ls", "--filter", "reference=" + repository + ":" + tag}
	if digest != "" {
		args = []string{"image", "ls", "--digests", "--filter", "reference=" + repository}
	}
	images, err := list[imageEntry](ctx, r, args...)
	if err != nil {
		return false, fmt.Errorf("list images: %w", err)
	}
	return slices.ContainsFunc(images, func(image imageEntry) bool {
		return image.Repository == repository && ((digest != "" && image.Digest == digest) || (digest == "" && image.Tag == tag))
	}), nil
}

// splitImage is an image's repository as docker image ls prints it, its tag, latest when it names none, and its digest.
func splitImage(image string) (repository, tag, digest string) {
	image, digest, _ = strings.Cut(image, "@")
	repository, tag = image, ""
	if at := strings.LastIndex(image, ":"); at > strings.LastIndex(image, "/") {
		repository, tag = image[:at], image[at+1:]
	}
	if tag == "" && digest == "" {
		tag = "latest"
	}
	repository = strings.TrimPrefix(repository, "docker.io/")
	repository = strings.TrimPrefix(repository, "library/")
	return repository, tag, digest
}

// BuildImage builds image, passing each line Docker writes to output as it comes.
// Its files reach Docker as an archive on standard input, so nothing is written to the Mac and the build sees no other file.
func (c CLI) BuildImage(ctx context.Context, image ng.Image, output func(string)) error {
	tag := image.Tag()
	archive, err := archiveOf(image.Files)
	if err != nil {
		return fmt.Errorf("build %s: %w", tag, err)
	}
	args := slices.Concat([]string{"build", "--progress=plain", "--tag", tag}, labelArgs(ng.ImageLabels()))
	for _, name := range slices.Sorted(maps.Keys(image.Args)) {
		args = append(args, "--build-arg", name+"="+image.Args[name])
	}
	opts := command.Options{Input: archive, Output: func(line command.Line) { output(line.Text) }}
	if _, err := c.runner.RunWithOptions(ctx, opts, "docker", append(args, "-")...); err != nil {
		return fmt.Errorf("build %s: %w", tag, err)
	}
	return nil
}

// RemoveOlderImages removes each image of image's repository built before it that no container was made from, and tries them all.
// A newer one is kept, because the newer ng or Dockerfile that built it may be about to be used.
func (c CLI) RemoveOlderImages(ctx context.Context, image ng.Image) error {
	tag := image.Tag()
	args := slices.Concat([]string{"image", "ls", "--filter", "reference=" + image.Repository}, labelFilters(ng.ImageLabels()))
	images, err := list[imageEntry](ctx, c.runner, args...)
	if err != nil {
		return fmt.Errorf("list %s images: %w", image.Repository, err)
	}
	built, there, err := c.built(ctx, tag)
	if err != nil || !there {
		return err
	}
	var failed []error
	for _, older := range images {
		// Only a pull by digest makes an untagged image here, which is not ng's to remove.
		if older.Tag == "<none>" || older.reference() == tag {
			continue
		}
		created, there, err := c.built(ctx, older.reference())
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if !there || !created.Before(built) {
			continue
		}
		if err := c.removeUnused(ctx, older.reference()); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// built says when the image named reference was built, and is false when Docker no longer holds it.
func (c CLI) built(ctx context.Context, reference string) (time.Time, bool, error) {
	details, err := list[imageDetail](ctx, c.runner, "image", "inspect", reference)
	if err == nil && len(details) == 1 {
		return details[0].Created, true, nil
	}
	if err == nil {
		err = fmt.Errorf("docker described it %d times", len(details))
	}
	if there, checkErr := exists(ctx, c.runner, reference); checkErr == nil && !there {
		return time.Time{}, false, nil
	}
	return time.Time{}, false, fmt.Errorf("read when %s was built: %w", reference, err)
}

// removeUnused keeps an image a container was made from, which Docker needs for as long as the container is there.
func (c CLI) removeUnused(ctx context.Context, reference string) error {
	users, err := list[containerEntry](ctx, c.runner, "container", "ls", "--all", "--filter", "ancestor="+reference)
	if err != nil {
		return fmt.Errorf("list the containers of %s: %w", reference, err)
	}
	if len(users) > 0 {
		return nil
	}
	return c.removeImage(ctx, reference)
}

// RemoveImage removes image, and is done when it is already gone.
func (c CLI) RemoveImage(ctx context.Context, image ng.Image) error {
	return c.removeImage(ctx, image.Tag())
}

func (c CLI) removeImage(ctx context.Context, reference string) error {
	result, err := c.runner.Run(ctx, "docker", "image", "rm", reference)
	// Another ng may have removed it first.
	return settled(ctx, result, err, "remove "+reference, func() (bool, error) {
		there, err := exists(ctx, c.runner, reference)
		return !there, err
	})
}

func archiveOf(files map[string]ng.ImageFile) (string, error) {
	entries := make([]tarEntry, 0, len(files))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		mode := int64(0o644)
		if files[name].Executable {
			mode = 0o755
		}
		entries = append(entries, tarEntry{header: &tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: mode, Format: tar.FormatPAX}, content: files[name].Text})
	}
	return tarOf(entries)
}
