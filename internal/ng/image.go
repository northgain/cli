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
)

// Image is an image ng builds: the files Docker builds it from, its Dockerfile among them.
type Image struct {
	Repository string
	Files      map[string]string
}

// Tag names the image by a hash of its files, so the same files never build twice and a changed byte builds a new one.
func (i Image) Tag() string {
	var all []byte
	for _, name := range slices.Sorted(maps.Keys(i.Files)) {
		// Each length is written, so no two sets of files hash alike by moving a byte across a boundary.
		all = fmt.Appendf(all, "%d:%s%d:%s", len(name), name, len(i.Files[name]), i.Files[name])
	}
	sum := sha256.Sum256(all)
	return i.Repository + ":" + hex.EncodeToString(sum[:])[:16]
}

// KindImage is kind's own image, built from its Dockerfile on base.
// The Dockerfile starts FROM ng-base, which becomes base's exact tag, so a new base builds a new kind image.
// It is refused, naming the line, when it starts any other way.
func KindImage(kind, dockerfile string, base Image) (Image, *Diagnostic) {
	// A kind may end in a dash, and a Docker repository may not.
	if strings.HasSuffix(kind, "-") {
		return Image{}, &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "ng cannot use " + kind + "/" + Dockerfile,
			Detail:   "a kind with its own " + Dockerfile + " names an image, which cannot end in a dash",
		}
	}
	start, number := 0, 0
	for line := range strings.Lines(dockerfile) {
		number++
		text := strings.TrimSpace(line)
		// A parser directive such as # syntax= must stay ahead of FROM.
		if text == "" || strings.HasPrefix(text, "#") {
			start += len(line)
			continue
		}
		if fields := strings.Fields(text); len(fields) != 2 || !strings.EqualFold(fields[0], "FROM") || fields[1] != BaseRepository {
			return Image{}, badDockerfile(kind, fmt.Sprintf("line %d is %q", number, Printable(text)))
		}
		built := dockerfile[:start] + "FROM " + base.Tag() + "\n" + dockerfile[start+len(line):]
		return Image{Repository: kindRepository + kind, Files: map[string]string{Dockerfile: built}}, nil
	}
	return Image{}, badDockerfile(kind, "it holds no instruction")
}

func badDockerfile(kind, why string) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot use " + kind + "/" + Dockerfile,
		Detail:   why + ", and a kind's " + Dockerfile + " must start with exactly FROM " + BaseRepository + ", with no tag, stage name or flag",
	}
}
