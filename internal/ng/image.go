package ng

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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

// Image is an image ng builds: the files Docker builds it from, its Dockerfile among them, and the build's arguments.
type Image struct {
	Repository string
	Files      map[string]string
	// Args are passed to the build as --build-arg, such as BASE, the image it builds on.
	Args map[string]string
}

// Tag names the image by a hash of its files and arguments, so the same build never runs twice and a changed byte builds a new one.
func (i Image) Tag() string {
	var all []byte
	// Each length is written, so no two builds hash alike by moving a byte across a boundary.
	for _, name := range slices.Sorted(maps.Keys(i.Files)) {
		all = fmt.Appendf(all, "%d:%s%d:%s", len(name), name, len(i.Files[name]), i.Files[name])
	}
	for _, name := range slices.Sorted(maps.Keys(i.Args)) {
		all = fmt.Appendf(all, "arg%d:%s%d:%s", len(name), name, len(i.Args[name]), i.Args[name])
	}
	sum := sha256.Sum256(all)
	return i.Repository + ":" + hex.EncodeToString(sum[:])[:16]
}

// KindImage is kind's own image, built from its Dockerfile on base.
// The Dockerfile starts ARG BASE then FROM ${BASE}, and base's exact tag is passed as BASE, so a new base builds a new kind image.
// It is refused, naming the line, when it starts any other way.
func KindImage(kind, dockerfile string, base Image) (Image, *Diagnostic) {
	// A kind may end in a dash, and a Docker repository may not.
	if strings.HasSuffix(kind, "-") {
		return Image{}, unusableDockerfile(kind, "a kind with its own "+Dockerfile+" names an image, which cannot end in a dash")
	}
	if why := buildsOnBase(dockerfile); why != "" {
		return Image{}, unusableDockerfile(kind, why+", and a "+Dockerfile+" ng loads must start with ARG BASE, then FROM ${BASE}")
	}
	return Image{
		Repository: kindRepository + kind,
		Files:      map[string]string{Dockerfile: dockerfile},
		Args:       map[string]string{baseArg: base.Tag()},
	}, nil
}

func unusableDockerfile(kind, detail string) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot use " + kind + "/" + Dockerfile,
		Detail:   detail,
	}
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
