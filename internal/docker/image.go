package docker

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

//go:embed image
var imageFiles embed.FS

const (
	baseRepository = "ng-base"
	dockerfile     = "Dockerfile"
)

// BaseImage is ng-base, the image every agent runs on: ng's sandbox and boot, and each harness ng supports.
type BaseImage struct {
	runner runner
	files  map[string]string
	// Tag names the image by a hash of every file it is built from, so a new ng builds a new one.
	Tag string
}

// NewBaseImage returns ng-base holding installs, each harness's Dockerfile lines, in order.
// It panics on embedded files it cannot read, which only a broken build of ng can have.
func NewBaseImage(r runner, installs []string) BaseImage {
	entries, err := imageFiles.ReadDir("image")
	if err != nil {
		panic(fmt.Sprintf("docker: read the embedded image files: %v", err))
	}
	files := map[string]string{}
	for _, entry := range entries {
		content, err := imageFiles.ReadFile("image/" + entry.Name())
		if err != nil {
			panic(fmt.Sprintf("docker: read the embedded image files: %v", err))
		}
		files[entry.Name()] = string(content)
	}
	files[dockerfile] = withInstalls(files[dockerfile+".tmpl"], installs)
	delete(files, dockerfile+".tmpl")
	return BaseImage{runner: r, files: files, Tag: tagOf(files)}
}

// withInstalls panics on a template that cannot be filled, which only ng's own embedded file can be.
func withInstalls(text string, installs []string) string {
	var filled strings.Builder
	parsed, err := template.New(dockerfile).Option("missingkey=error").Parse(text)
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

// Exists reports whether Docker holds this ng-base.
func (b BaseImage) Exists(ctx context.Context) (bool, error) {
	images, err := list[imageEntry](ctx, b.runner, "image", "ls", "--filter", "reference="+b.Tag)
	if err != nil {
		return false, fmt.Errorf("list images: %w", err)
	}
	return slices.ContainsFunc(images, func(image imageEntry) bool {
		return image.Repository+":"+image.Tag == b.Tag
	}), nil
}

// Build builds this ng-base, passing each line Docker writes to output as it comes.
// Its files reach Docker as an archive on standard input, so nothing is written to the Mac.
func (b BaseImage) Build(ctx context.Context, output func(string)) error {
	archive, err := archiveOf(b.files)
	if err != nil {
		return fmt.Errorf("build %s: %w", b.Tag, err)
	}
	args := []string{"build", "--progress=plain", "--tag", b.Tag}
	for name, value := range ng.ImageLabels() {
		args = append(args, "--label", name+"="+value)
	}
	opts := command.Options{Input: archive, Output: func(line command.Line) { output(line.Text) }}
	if _, err := b.runner.RunWithOptions(ctx, opts, "docker", append(args, "-")...); err != nil {
		return fmt.Errorf("build %s: %w", b.Tag, err)
	}
	return nil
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
