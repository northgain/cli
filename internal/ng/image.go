package ng

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

const (
	// BaseRepository names ng-base, the image every agent runs on, or that its kind's own image is built on.
	BaseRepository = "ng-base"
	// Dockerfile is the name of the Dockerfile among an image's files, and of a kind's own.
	Dockerfile = "Dockerfile"
	// kindRepository starts the name of a kind's own image.
	kindRepository = "ng-kind-"
	// baseArg is the build argument that names the image a Dockerfile ng loads builds on.
	baseArg = "BASE"
)

// ImageFile is one file an image is built from.
type ImageFile struct {
	Text string
	// Executable means the build finds the file with its execute bit set.
	Executable bool
}

// NotAFile refuses a link, or anything else that is not a file, where ng reads a kind's files or an app.toml.
func NotAFile(path string) error {
	return fmt.Errorf("%s is a link or another thing that is not a file, which ng does not follow: put a copy of the file there", path)
}

// Image is an image ng builds: the files Docker builds it from, its Dockerfile among them, and the build's arguments.
type Image struct {
	Repository string
	// Files is each file by its path, with slashes.
	Files map[string]ImageFile
	// Args are passed to the build as --build-arg, such as BASE, the image it builds on.
	Args map[string]string
}

// Tag names the image by a hash of its files and arguments, so the same build never runs twice and a changed byte builds a new one.
func (i Image) Tag() string {
	return i.Repository + ":" + i.Hash()
}

// Hash is a hash of the image's files and arguments, and not of its repository.
func (i Image) Hash() string {
	sum := sha256.New()
	// Each length is written, so no two builds hash alike by moving a byte across a boundary.
	for _, name := range slices.Sorted(maps.Keys(i.Files)) {
		file := i.Files[name]
		sum.Write(fmt.Appendf(nil, "%d:%s%d:", len(name), name, len(file.Text)))
		io.WriteString(sum, file.Text) //nolint:errcheck // a hash never fails to write
		if file.Executable {
			sum.Write([]byte("exec"))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(i.Args)) {
		sum.Write(fmt.Appendf(nil, "arg%d:%s%d:%s", len(name), name, len(i.Args[name]), i.Args[name]))
	}
	return hex.EncodeToString(sum.Sum(nil))[:16]
}

// KindImage is kind's own image, built on base from files, the folder dockerfile was found in.
// The Dockerfile starts ARG BASE then FROM ${BASE}, and base's exact tag is passed as BASE, so a new base builds a new kind image.
// It is refused, naming the line, when it starts any other way.
func KindImage(kind string, dockerfile KindFile, files map[string]ImageFile, base Image) (Image, *Diagnostic) {
	// A kind may end in a dash, and a Docker repository may not.
	if strings.HasSuffix(kind, "-") {
		refused := dockerfile.Unusable(errors.New("a kind with its own " + Dockerfile + " names an image, which cannot end in a dash"))
		refused.Fix = "rename the kind " + kind
		return Image{}, refused
	}
	// The folder's own copy is the one built, and may be newer than the one found when the mirror was fetched between the two reads.
	built, there := files[Dockerfile]
	if !there {
		return Image{}, dockerfile.Unusable(errors.New("its folder holds no file named exactly " + Dockerfile))
	}
	if why := buildsOnBase(built.Text); why != "" {
		return Image{}, dockerfile.Unusable(errors.New(why + ", and a " + Dockerfile + " ng loads must start with ARG BASE, then FROM ${BASE}"))
	}
	return Image{
		Repository: kindRepository + kind,
		Files:      files,
		Args:       map[string]string{baseArg: base.Tag()},
	}, nil
}

// buildsOnBase says why dockerfile does not start ARG BASE then FROM ${BASE}, and is empty when it does.
func buildsOnBase(dockerfile string) string {
	var first []instruction
	number := 0
	for line := range strings.Lines(dockerfile) {
		number++
		text := strings.TrimSpace(line)
		if text != "" && !strings.HasPrefix(text, "#") {
			first = append(first, instruction{number: number, text: text})
		}
		if len(first) == 2 {
			break
		}
	}
	switch {
	case len(first) > 0 && !isBaseArg(first[0].text):
		return first[0].refused()
	case len(first) < 2:
		return "it ends before FROM ${BASE}"
	case !isBaseFrom(first[1].text):
		return first[1].refused()
	}
	return ""
}

type instruction struct {
	number int
	text   string
}

func (i instruction) refused() string {
	return fmt.Sprintf("line %d is %q", i.number, Printable(i.text))
}

// isBaseArg may carry a default, for a build outside ng.
func isBaseArg(text string) bool {
	fields := strings.Fields(text)
	return len(fields) == 2 && strings.EqualFold(fields[0], "ARG") && (fields[1] == baseArg || strings.HasPrefix(fields[1], baseArg+"="))
}

// isBaseFrom refuses a stage name or flag, so the image ng passes is the one built on.
func isBaseFrom(text string) bool {
	fields := strings.Fields(text)
	return len(fields) == 2 && strings.EqualFold(fields[0], "FROM") && (fields[1] == "${"+baseArg+"}" || fields[1] == "$"+baseArg)
}
