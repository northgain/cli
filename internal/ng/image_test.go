package ng

import (
	"maps"
	"regexp"
	"testing"
)

func TestImage_TagIsStableForTheSameFiles(t *testing.T) {
	files := map[string]ImageFile{"Dockerfile": {Text: "FROM scratch\n"}, "boot.sh": {Text: "exit 0\n"}}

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
		change func(files map[string]ImageFile)
	}{
		{name: "a file's content", change: func(files map[string]ImageFile) { files["boot.sh"] = ImageFile{Text: "exit 0\nx"} }},
		{name: "a file's name", change: func(files map[string]ImageFile) {
			files["boot.sh.renamed"] = files["boot.sh"]
			delete(files, "boot.sh")
		}},
		{name: "a byte moved from a name to its content", change: func(files map[string]ImageFile) {
			files["boot.s"] = ImageFile{Text: "h" + files["boot.sh"].Text}
			delete(files, "boot.sh")
		}},
		{name: "a file made executable", change: func(files map[string]ImageFile) {
			files["boot.sh"] = ImageFile{Text: files["boot.sh"].Text, Executable: true}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			image := Image{Repository: "ng-base", Files: map[string]ImageFile{"Dockerfile": {Text: "FROM scratch\n"}, "boot.sh": {Text: "exit 0\n"}}}
			changed := Image{Repository: image.Repository, Files: maps.Clone(image.Files)}

			tt.change(changed.Files)

			if changed.Tag() == image.Tag() {
				t.Errorf("tag stayed %s", image.Tag())
			}
		})
	}
}

func TestImage_TagChangesWithAnArgument(t *testing.T) {
	files := map[string]ImageFile{"Dockerfile": {Text: "ARG BASE\nFROM ${BASE}\n"}}
	tests := []struct {
		name string
		args map[string]string
	}{
		{name: "an argument added", args: map[string]string{"BASE": "one"}},
		{name: "an argument changed", args: map[string]string{"BASE": "two"}},
		{name: "a byte moved from a name to its value", args: map[string]string{"BAS": "Eone"}},
	}
	seen := map[string]string{Image{Repository: "r", Files: files}.Tag(): "no argument"}
	for _, tt := range tests {
		tag := Image{Repository: "r", Files: files, Args: tt.args}.Tag()
		if other, found := seen[tag]; found {
			t.Errorf("%s has the tag of %s", tt.name, other)
		}
		seen[tag] = tt.name
	}
}

func TestKindImage_IsBuiltFromEveryFileOfTheFolderOnTheExactBaseTag(t *testing.T) {
	base := testBase("FROM scratch\n")
	files := map[string]ImageFile{
		Dockerfile:   {Text: "ARG BASE\nFROM ${BASE}\nCOPY tools/lint /usr/local/bin/\n"},
		"tools/lint": {Text: "#!/bin/sh\n", Executable: true},
		PromptName:   {Text: "Work.\n"},
	}

	image, refused := KindImage("worker", onMac("worker"), files, base)

	if refused != nil {
		t.Fatalf("KindImage refused %s", refused.Detail)
	}
	if !maps.Equal(image.Files, files) {
		t.Errorf("files = %v, want the folder's %v", image.Files, files)
	}
	if want := map[string]string{"BASE": base.Tag()}; !maps.Equal(image.Args, want) {
		t.Errorf("args = %v, want %v", image.Args, want)
	}
	if !regexp.MustCompile(`^ng-kind-worker:[0-9a-f]{16}$`).MatchString(image.Tag()) {
		t.Errorf("tag = %s, want ng-kind-worker: and 16 hex digits", image.Tag())
	}
}

func TestKindImage_ANewBaseChangesItsTag(t *testing.T) {
	const dockerfile = "ARG BASE\nFROM ${BASE}\n"
	before, _ := KindImage("worker", onMac("worker"), dockerfileOnly(dockerfile), testBase("FROM scratch\n"))

	after, _ := KindImage("worker", onMac("worker"), dockerfileOnly(dockerfile), testBase("FROM scratch\nRUN true\n"))

	if after.Tag() == before.Tag() {
		t.Errorf("tag stayed %s on a new base", after.Tag())
	}
}

func TestKindImage_AcceptsEachWayToBuildOnBase(t *testing.T) {
	tests := []struct {
		name       string
		dockerfile string
	}{
		{name: "braces", dockerfile: "ARG BASE\nFROM ${BASE}\n"},
		{name: "no braces", dockerfile: "ARG BASE\nFROM $BASE\n"},
		{name: "a default for a build outside ng", dockerfile: "ARG BASE=golang:1.25\nFROM ${BASE}\n"},
		{name: "comments, a directive and blank lines first", dockerfile: "# syntax=docker/dockerfile:1\n\n  arg   BASE \n# tools\nfrom ${BASE}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, refused := KindImage("worker", onMac("worker"), dockerfileOnly(tt.dockerfile), testBase("FROM scratch\n")); refused != nil {
				t.Errorf("KindImage refused %s", refused.Detail)
			}
		})
	}
}

func TestKindImage_RefusesADockerfileThatDoesNotBuildOnBase(t *testing.T) {
	tests := []struct {
		name       string
		dockerfile string
		want       string
	}{
		{name: "another image", dockerfile: "# tools\nFROM debian:trixie\n", want: `line 2 is "FROM debian:trixie"`},
		{name: "ng-base by name", dockerfile: "FROM ng-base\n", want: `line 1 is "FROM ng-base"`},
		{name: "another argument first", dockerfile: "ARG VERSION=1\nARG BASE\nFROM ${BASE}\n", want: `line 1 is "ARG VERSION=1"`},
		{name: "an instruction between", dockerfile: "ARG BASE\nRUN true\nFROM ${BASE}\n", want: `line 2 is "RUN true"`},
		{name: "a named stage", dockerfile: "ARG BASE\nFROM ${BASE} AS tools\n", want: `line 2 is "FROM ${BASE} AS tools"`},
		{name: "a flag", dockerfile: "ARG BASE\nFROM --platform=linux/arm64 ${BASE}\n", want: `line 2 is "FROM --platform=linux/arm64 ${BASE}"`},
		{name: "another argument named", dockerfile: "ARG BASE\nFROM ${IMAGE}\n", want: `line 2 is "FROM ${IMAGE}"`},
		{name: "a control character", dockerfile: "FROM debian\x1b[2J\n", want: `line 1 is "FROM debian[2J"`},
		{name: "no FROM", dockerfile: "ARG BASE\n", want: "it ends before FROM ${BASE}"},
		{name: "an empty file", dockerfile: "", want: "it ends before FROM ${BASE}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, refused := KindImage("worker", onMac("worker"), dockerfileOnly(tt.dockerfile), testBase("FROM scratch\n"))

			want := Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonUnusable,
				Summary:  "ng cannot use /home/dev/.config/ng/agents/worker/Dockerfile",
				Detail:   tt.want + ", and a Dockerfile ng loads must start with ARG BASE, then FROM ${BASE}",
				Fix:      "edit /home/dev/.config/ng/agents/worker/Dockerfile",
			}
			if refused == nil || *refused != want {
				t.Errorf("KindImage refused %+v, want %+v", refused, want)
			}
		})
	}
}

func TestKindImage_RefusesAFolderWhoseDockerfileIsSpelledAnotherWay(t *testing.T) {
	files := map[string]ImageFile{"dockerfile": {Text: "ARG BASE\nFROM ${BASE}\n"}}

	_, refused := KindImage("worker", onMac("worker"), files, testBase("FROM scratch\n"))

	if refused == nil || refused.Detail != "its folder holds no file named exactly Dockerfile" {
		t.Errorf("KindImage refused %+v, want the spelling named", refused)
	}
}

func TestKindImage_RefusesAKindEndingInADash(t *testing.T) {
	_, refused := KindImage("worker-", onMac("worker-"), dockerfileOnly("ARG BASE\nFROM ${BASE}\n"), testBase("FROM scratch\n"))

	if refused == nil || refused.Summary != "ng cannot use /home/dev/.config/ng/agents/worker-/Dockerfile" || refused.Fix != "rename the kind worker-" {
		t.Errorf("KindImage refused %+v, want its Dockerfile refused, and the kind to be renamed", refused)
	}
}

func testBase(dockerfile string) Image {
	return Image{Repository: BaseRepository, Files: dockerfileOnly(dockerfile)}
}

func dockerfileOnly(text string) map[string]ImageFile {
	return map[string]ImageFile{Dockerfile: {Text: text}}
}

func onMac(kind string) KindFile {
	return KindFile{Level: KindOnMac, Path: "/home/dev/.config/ng/agents/" + kind + "/" + Dockerfile}
}
