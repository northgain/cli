package docker

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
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

const (
	baseRepository = "ng-base"
	dockerfile     = "Dockerfile"
	template       = dockerfile + ".tmpl"
)

// BaseImage is ng-base, the image every agent runs on: ng's sandbox and boot, and each harness ng supports.
type BaseImage struct {
	runner runner
	files  map[string]string
	tag    string
}

// Tag names the image by a hash of every file it is built from, so a new ng builds a new one.
func (b BaseImage) Tag() string {
	return b.tag
}

// NewBaseImage returns ng-base holding installs, each harness's Dockerfile lines, in order.
// It panics on embedded files it cannot read, which only a broken build of ng can have.
func NewBaseImage(r runner, installs []string) BaseImage {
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
	files[dockerfile] = withInstalls(files[template], installs)
	delete(files, template)
	return BaseImage{runner: r, files: files, tag: tagOf(files)}
}

func withInstalls(text string, installs []string) string {
	var filled strings.Builder
	parsed, err := texttemplate.New(dockerfile).Parse(text)
	if err == nil {
		err = parsed.Execute(&filled, installs)
	}
	if err != nil {
		panic(fmt.Sprintf("docker: fill the embedded Dockerfile: %v", err))
	}
	return filled.String()
}

func tagOf(files map[string]string) string {
	var all []byte
	for _, name := range slices.Sorted(maps.Keys(files)) {
		// Each length is written, so no two sets of files hash alike by moving a byte across a boundary.
		all = fmt.Appendf(all, "%d:%s%d:%s", len(name), name, len(files[name]), files[name])
	}
	sum := sha256.Sum256(all)
	return baseRepository + ":" + hex.EncodeToString(sum[:])[:16]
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

// Exists reports whether Docker holds this ng-base.
func (b BaseImage) Exists(ctx context.Context) (bool, error) {
	return exists(ctx, b.runner, b.tag)
}

func exists(ctx context.Context, r runner, reference string) (bool, error) {
	images, err := list[imageEntry](ctx, r, "image", "ls", "--filter", "reference="+reference)
	if err != nil {
		return false, fmt.Errorf("list images: %w", err)
	}
	return slices.ContainsFunc(images, func(image imageEntry) bool { return image.reference() == reference }), nil
}

// Build builds this ng-base, passing each line Docker writes to output as it comes.
// Its files reach Docker as an archive on standard input, so nothing is written to the Mac.
func (b BaseImage) Build(ctx context.Context, output func(string)) error {
	archive, err := archiveOf(b.files)
	if err != nil {
		return fmt.Errorf("build %s: %w", b.tag, err)
	}
	args := []string{"build", "--progress=plain", "--tag", b.tag}
	for _, label := range labels() {
		args = append(args, "--label", label)
	}
	opts := command.Options{Input: archive, Output: func(line command.Line) { output(line.Text) }}
	if _, err := b.runner.RunWithOptions(ctx, opts, "docker", append(args, "-")...); err != nil {
		return fmt.Errorf("build %s: %w", b.tag, err)
	}
	return nil
}

// RemoveOlder removes each ng-base built before this one that no container was made from, and tries them all.
// A newer one is kept, because the newer ng that built it may be about to use it.
func (b BaseImage) RemoveOlder(ctx context.Context) error {
	filters := []string{"image", "ls", "--filter", "reference=" + baseRepository}
	for _, label := range labels() {
		filters = append(filters, "--filter", "label="+label)
	}
	images, err := list[imageEntry](ctx, b.runner, filters...)
	if err != nil {
		return fmt.Errorf("list %s images: %w", baseRepository, err)
	}
	built, there, err := b.built(ctx, b.tag)
	if err != nil || !there {
		return err
	}
	var failed []error
	for _, image := range images {
		// Only a pull by digest makes an untagged ng-base, which is not ng's to remove.
		if image.Tag == "<none>" || image.reference() == b.tag {
			continue
		}
		created, there, err := b.built(ctx, image.reference())
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if !there || !created.Before(built) {
			continue
		}
		if err := b.removeUnused(ctx, image.reference()); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// built says when the image named reference was built, and is false when Docker no longer holds it.
func (b BaseImage) built(ctx context.Context, reference string) (time.Time, bool, error) {
	details, err := list[imageDetail](ctx, b.runner, "image", "inspect", reference)
	if err == nil && len(details) == 1 {
		return details[0].Created, true, nil
	}
	if err == nil {
		err = fmt.Errorf("docker described it %d times", len(details))
	}
	if there, checkErr := exists(ctx, b.runner, reference); checkErr == nil && !there {
		return time.Time{}, false, nil
	}
	return time.Time{}, false, fmt.Errorf("read when %s was built: %w", reference, err)
}

// removeUnused keeps an image a container was made from, which Docker needs for as long as the container is there.
func (b BaseImage) removeUnused(ctx context.Context, reference string) error {
	users, err := list[containerEntry](ctx, b.runner, "container", "ls", "--all", "--filter", "ancestor="+reference)
	if err != nil {
		return fmt.Errorf("list the containers of %s: %w", reference, err)
	}
	if len(users) > 0 {
		return nil
	}
	result, err := b.runner.Run(ctx, "docker", "image", "rm", reference)
	// Another ng may have removed it first.
	return settled(ctx, result, err, "remove "+reference, func() (bool, error) {
		there, err := exists(ctx, b.runner, reference)
		return !there, err
	})
}

// labels are ng's image labels as name=value, in order.
func labels() []string {
	var all []string
	for name, value := range ng.ImageLabels() {
		all = append(all, name+"="+value)
	}
	slices.Sort(all)
	return all
}

func archiveOf(files map[string]string) (string, error) {
	var archive strings.Builder
	writer := tar.NewWriter(&archive)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(files[name])), Format: tar.FormatPAX}
		if err := writer.WriteHeader(header); err != nil {
			return "", fmt.Errorf("archive %s: %w", name, err)
		}
		if _, err := writer.Write([]byte(files[name])); err != nil {
			return "", fmt.Errorf("archive %s: %w", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("archive: %w", err)
	}
	return archive.String(), nil
}
