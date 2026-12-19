package ng

import (
	"maps"
	"regexp"
	"testing"
)

func TestImage_TagIsStableForTheSameFiles(t *testing.T) {
	files := map[string]string{"Dockerfile": "FROM scratch\n", "boot.sh": "exit 0\n"}

	first := Image{Repository: "ng-base", Files: files}.Tag()
	second := Image{Repository: "ng-base", Files: maps.Clone(files)}.Tag()

	if first != second {
		t.Errorf("tags differ for the same files: %s and %s", first, second)
	}
	if !regexp.MustCompile(`^ng-base:[0-9a-f]{16}$`).MatchString(first) {
		t.Errorf("tag = %s, want ng-base: and 16 hex digits", first)
	}
}

func TestImage_TagChangesWhenOneByteChanges(t *testing.T) {
	tests := []struct {
		name   string
		change func(files map[string]string)
	}{
		{name: "a file's content", change: func(files map[string]string) { files["boot.sh"] += "x" }},
		{name: "a file's name", change: func(files map[string]string) {
			files["boot.sh.renamed"] = files["boot.sh"]
			delete(files, "boot.sh")
		}},
		{name: "a byte moved from a name to its content", change: func(files map[string]string) {
			files["boot.s"] = "h" + files["boot.sh"]
			delete(files, "boot.sh")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			image := Image{Repository: "ng-base", Files: map[string]string{"Dockerfile": "FROM scratch\n", "boot.sh": "exit 0\n"}}
			changed := Image{Repository: image.Repository, Files: maps.Clone(image.Files)}

			tt.change(changed.Files)

			if changed.Tag() == image.Tag() {
				t.Errorf("tag stayed %s", image.Tag())
			}
		})
	}
}

func TestKindImage_ANewBaseChangesItsTag(t *testing.T) {
	const dockerfile = "FROM ng-base\nRUN apt-get install -y pandoc\n"
	before, _ := KindImage("worker", dockerfile, testBase("FROM scratch\n"))

	after, refused := KindImage("worker", dockerfile, testBase("FROM scratch\nRUN true\n"))

	if refused != nil {
		t.Fatalf("KindImage refused %s", refused.Detail)
	}
	if after.Tag() == before.Tag() {
		t.Errorf("tag stayed %s on a new base", after.Tag())
	}
	if !regexp.MustCompile(`^ng-kind-worker:[0-9a-f]{16}$`).MatchString(after.Tag()) {
		t.Errorf("tag = %s, want ng-kind-worker: and 16 hex digits", after.Tag())
	}
}

func TestKindImage_BuildsOnTheExactBaseTag(t *testing.T) {
	base := testBase("FROM scratch\n")
	dockerfile := "# syntax=docker/dockerfile:1\n\n  from   ng-base  \nRUN apt-get install -y pandoc\n# FROM ng-base\n"

	image, refused := KindImage("worker", dockerfile, base)

	if refused != nil {
		t.Fatalf("KindImage refused %s", refused.Detail)
	}
	want := "# syntax=docker/dockerfile:1\n\nFROM " + base.Tag() + "\nRUN apt-get install -y pandoc\n# FROM ng-base\n"
	if got := image.Files[Dockerfile]; got != want || len(image.Files) != 1 {
		t.Errorf("files = %q, want only a Dockerfile:\n%s", image.Files, want)
	}
}

func TestKindImage_RefusesADockerfileThatDoesNotStartFromNgBase(t *testing.T) {
	tests := []struct {
		name       string
		dockerfile string
		want       string
	}{
		{name: "another image", dockerfile: "# tools\nFROM debian:trixie\n", want: `line 2 is "FROM debian:trixie"`},
		{name: "a tag of ng-base", dockerfile: "FROM ng-base:0123456789abcdef\n", want: `line 1 is "FROM ng-base:0123456789abcdef"`},
		{name: "a named stage", dockerfile: "FROM ng-base AS tools\n", want: `line 1 is "FROM ng-base AS tools"`},
		{name: "an argument first", dockerfile: "ARG VERSION=1\nFROM ng-base\n", want: `line 1 is "ARG VERSION=1"`},
		{name: "a control character", dockerfile: "FROM debian\x1b[2J\n", want: `line 1 is "FROM debian[2J"`},
		{name: "only comments", dockerfile: "# nothing yet\n", want: "it holds no instruction"},
		{name: "an empty file", dockerfile: "", want: "it holds no instruction"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, refused := KindImage("worker", tt.dockerfile, Image{Repository: BaseRepository})

			want := Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "ng cannot use worker/Dockerfile",
				Detail:   tt.want + ", and a kind's Dockerfile must start with exactly FROM ng-base, with no tag, stage name or flag",
			}
			if refused == nil || *refused != want {
				t.Errorf("KindImage refused %+v, want %+v", refused, want)
			}
		})
	}
}

func testBase(dockerfile string) Image {
	return Image{Repository: BaseRepository, Files: map[string]string{Dockerfile: dockerfile}}
}

func TestKindImage_RefusesAKindEndingInADash(t *testing.T) {
	_, refused := KindImage("worker-", "FROM ng-base\n", testBase("FROM scratch\n"))

	if refused == nil || refused.Summary != "ng cannot use worker-/Dockerfile" {
		t.Errorf("KindImage refused %+v, want worker-/Dockerfile refused", refused)
	}
}
