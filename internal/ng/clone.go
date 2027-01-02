package ng

import (
	"archive/tar"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
)

//go:embed clone.sh
var cloneScript string

// cloneRead runs script after the start that every read of a clone shares.
func cloneRead(script, dir string, most int) []string {
	return []string{"/bin/sh", "-c", cloneScript + script, "sh", strconv.Itoa(most), dir}
}

// CloneList is the entries of one part of a clone that git lists, such as the names of files.
type CloneList struct {
	Names []string `json:"names,omitempty"`
	// More is how many names were left out to keep a list short.
	More int `json:"more,omitempty"`
	// Cut means the rest of the list was left out at the most bytes.
	Cut    bool   `json:"cut,omitempty"`
	Failed string `json:"failed,omitempty"`
}

// redacted is the list with each secret replaced, as Redact does.
func (l CloneList) redacted(secrets []Secret) CloneList {
	names := make([]string, 0, len(l.Names))
	for _, name := range l.Names {
		names = append(names, Redact(name, secrets))
	}
	l.Names, l.Failed = names, Redact(l.Failed, secrets)
	return l
}

// Empty reports whether git listed nothing, and ng knows it.
func (l CloneList) Empty() bool {
	return len(l.Names) == 0 && l.More == 0 && !l.Cut && l.Failed == ""
}

func partOf(files map[string]string, name string) DiffPart {
	_, cut := files[name+".cut"]
	failed, hasFailed := files[name+".failed"]
	if failed = strings.TrimSpace(failed); hasFailed && failed == "" {
		// A part that failed without a word must never read as one that is empty.
		failed = "git failed and did not say why"
	}
	return DiffPart{Text: files[name], Cut: cut, Failed: failed}
}

// listOf splits a part whose entries each end with a NUL, leaving out the last when the list was cut inside it.
func listOf(files map[string]string, name string) CloneList {
	part := partOf(files, name)
	list := CloneList{Cut: part.Cut, Failed: part.Failed}
	if part.Text == "" {
		return list
	}
	names := strings.Split(part.Text, "\x00")
	if part.Cut || names[len(names)-1] == "" {
		names = names[:len(names)-1]
	}
	list.Names = names
	return list
}

// archiveFiles is the content of each file in the archive, by its clean path.
func archiveFiles(printed string) (map[string]string, error) {
	files := map[string]string{}
	archive := tar.NewReader(strings.NewReader(printed))
	for {
		header, err := archive.Next()
		switch {
		case errors.Is(err, io.EOF):
			return files, nil
		case err != nil:
			return nil, err //nolint:wrapcheck // the caller says what it read
		case header.Typeflag != tar.TypeReg:
			continue
		}
		// A sparse entry can claim far more than the archive holds, and whoever wrote this one is not trusted.
		content, err := io.ReadAll(io.LimitReader(archive, int64(len(printed))+1))
		switch {
		case err != nil:
			return nil, err //nolint:wrapcheck // the caller says what it read
		case len(content) > len(printed):
			return nil, fmt.Errorf("its entry %q is larger than the archive", CutLine(header.Name, 100))
		}
		files[path.Clean(header.Name)] = string(content)
	}
}

// CloneHead is what a clone has checked out: a branch, or a commit on none.
type CloneHead struct {
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// HeadFile is the file in the folder of a clone that says what it has checked out.
const HeadFile = ".git/HEAD"

const shownCommit = 12

// branchPattern is what git allows in the name of a branch: no space, no control character and none of the marks it gives a meaning.
var branchPattern = regexp.MustCompile(`^[^\x00-\x20\x7f~^:?*\[\\]+$`)

var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ParseHead reads the archive of a clone's HeadFile. The agent can write the file, so what git would not have written is an error.
func ParseHead(printed string) (CloneHead, error) {
	files, err := archiveFiles(printed)
	if err != nil {
		return CloneHead{}, fmt.Errorf("read what is checked out: %w", err)
	}
	head := strings.TrimSpace(files["HEAD"])
	branch, onBranch := strings.CutPrefix(head, "ref: refs/heads/")
	switch {
	// Git writes this name where another file says what is checked out.
	case onBranch && branch != ".invalid" && branchPattern.MatchString(branch):
		return CloneHead{Branch: branch}, nil
	case commitPattern.MatchString(head):
		return CloneHead{Commit: head[:shownCommit]}, nil
	}
	return CloneHead{}, errors.New("read what is checked out: the file names no branch and no commit")
}
