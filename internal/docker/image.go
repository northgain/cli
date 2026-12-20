package docker

import (
	"archive/tar"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

//go:embed image
var imageFiles embed.FS

const template = ng.Dockerfile + ".tmpl"

// BaseImage is ng-base, the image every agent runs on: ng's sandbox and boot, and installs, each harness's Dockerfile lines, in order.
// It panics on embedded files it cannot read, which only a broken build of ng can have.
func BaseImage(installs []string) ng.Image {
	entries, err := imageFiles.ReadDir("image")
	if err != nil {
		panic(fmt.Sprintf("docker: list the embedded image files: %v", err))
	}
	files := map[string]string{}
	for _, entry := range entries {
		content, err := imageFiles.ReadFile("image/" + entry.Name())
		if err != nil {
			panic(fmt.Sprintf("docker: read the embedded %s: %v", entry.Name(), err))
		}
		files[entry.Name()] = string(content)
	}
	files[ng.Dockerfile] = withInstalls(files[template], installs)
	delete(files, template)
	return ng.Image{Repository: ng.BaseRepository, Files: files}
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

func exists(ctx context.Context, r runner, reference string) (bool, error) {
	images, err := list[imageEntry](ctx, r, "image", "ls", "--filter", "reference="+reference)
	if err != nil {
		return false, fmt.Errorf("list images: %w", err)
	}
	return slices.ContainsFunc(images, func(image imageEntry) bool { return image.reference() == reference }), nil
}

// BuildImage builds image, passing each line Docker writes to output as it comes.
// Its files reach Docker as an archive on standard input, so nothing is written to the Mac and the build sees no other file.
func (c CLI) BuildImage(ctx context.Context, image ng.Image, output func(string)) error {
	tag := image.Tag()
	archive, err := archiveOf(image.Files)
	if err != nil {
		return fmt.Errorf("build %s: %w", tag, err)
	}
	args := append([]string{"build", "--progress=plain", "--tag", tag}, labelArgs(ng.ImageLabels())...)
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
	args := append([]string{"image", "ls", "--filter", "reference=" + image.Repository}, labelFilters(ng.ImageLabels())...)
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
	result, err := c.runner.Run(ctx, "docker", "image", "rm", reference)
	// Another ng may have removed it first.
	return settled(ctx, result, err, "remove "+reference, func() (bool, error) {
		there, err := exists(ctx, c.runner, reference)
		return !there, err
	})
}

// labelArgs is the arguments that put every label in labels on what Docker makes.
func labelArgs(labels map[string]string) []string {
	return labelPairs("--label", "", labels)
}

// labelFilters is the arguments that match only what carries every label in labels.
func labelFilters(labels map[string]string) []string {
	return labelPairs("--filter", "label=", labels)
}

// labelPairs is flag before each label, as prefix then name=value, in the order of their names.
func labelPairs(flag, prefix string, labels map[string]string) []string {
	args := make([]string, 0, 2*len(labels))
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		args = append(args, flag, prefix+name+"="+labels[name])
	}
	return args
}

func archiveOf(files map[string]string) (string, error) {
	entries := make([]tarEntry, 0, len(files))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		entries = append(entries, tarEntry{header: &tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Format: tar.FormatPAX}, content: files[name]})
	}
	return tarOf(entries)
}

// tarEntry is one header of an archive, and a file's content.
type tarEntry struct {
	header  *tar.Header
	content string
}

// tarOf writes entries, in order, as one archive, sizing each file by its content.
func tarOf(entries []tarEntry) (string, error) {
	var archive strings.Builder
	writer := tar.NewWriter(&archive)
	for _, entry := range entries {
		header := *entry.header
		if header.Typeflag == tar.TypeReg {
			header.Size = int64(len(entry.content))
		}
		if err := writer.WriteHeader(&header); err != nil {
			return "", fmt.Errorf("archive %s: %w", entry.header.Name, err)
		}
		if _, err := io.WriteString(writer, entry.content); err != nil {
			return "", fmt.Errorf("archive %s: %w", entry.header.Name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("archive: %w", err)
	}
	return archive.String(), nil
}
