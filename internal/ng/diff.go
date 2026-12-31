package ng

import (
	"archive/tar"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

//go:embed diff.sh
var diffScript string

// DiffRead is the read that prints what each clone holds that its remote's default branch does not, as ParseDiffs reads it.
// Each part of each clone is cut at most bytes.
func DiffRead(clones []Clone, most int) []string {
	read := []string{"/bin/sh", "-c", diffScript, "sh", strconv.Itoa(most)}
	for _, clone := range clones {
		read = append(read, clone.Dir)
	}
	return read
}

// RepoDiff is what one clone holds that its remote's default branch does not.
type RepoDiff struct {
	Repo Repo
	// Default is the remote's default branch, empty when the remote had none to clone.
	Default     string
	Commits     DiffPart
	Uncommitted DiffPart
	// Untracked lists each file git does not track and does not ignore, each name ended by a NUL.
	Untracked DiffPart
}

// DiffPart is what git printed of one part of a clone, as plain text.
type DiffPart struct {
	Text string
	// Cut means the rest was left out at the most bytes.
	Cut bool
	// Failed is what git said when it could not read the part.
	Failed string
}

// UntrackedNames is each untracked file's path, leaving out the last when the list was cut inside it.
func (d RepoDiff) UntrackedNames() []string {
	if d.Untracked.Text == "" {
		return nil
	}
	names := strings.Split(d.Untracked.Text, "\x00")
	if d.Untracked.Cut || names[len(names)-1] == "" {
		names = names[:len(names)-1]
	}
	return names
}

// ParseDiffs reads what DiffRead printed for clones, one RepoDiff each, in their order.
func ParseDiffs(printed string, clones []Clone) ([]RepoDiff, error) {
	files, err := archiveFiles(printed)
	if err != nil {
		return nil, fmt.Errorf("read the repos' changes: %w", err)
	}
	diffs := make([]RepoDiff, 0, len(clones))
	for i, clone := range clones {
		at := func(name string) (string, bool) {
			content, found := files[strconv.Itoa(i)+"/"+name]
			return content, found
		}
		part := func(name string) DiffPart {
			text, _ := at(name)
			_, cut := at(name + ".cut")
			failed, _ := at(name + ".failed")
			return DiffPart{Text: text, Cut: cut, Failed: strings.TrimSpace(failed)}
		}
		branch, found := at("default")
		if !found {
			return nil, fmt.Errorf("read the repos' changes: nothing was printed for %s", clone.Repo.Name)
		}
		diffs = append(diffs, RepoDiff{
			Repo:        clone.Repo,
			Default:     branch,
			Commits:     part("commits"),
			Uncommitted: part("uncommitted"),
			Untracked:   part("untracked"),
		})
	}
	return diffs, nil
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
		content, err := io.ReadAll(archive)
		if err != nil {
			return nil, err //nolint:wrapcheck // the caller says what it read
		}
		files[path.Clean(header.Name)] = string(content)
	}
}

// InGit reports whether a path in a clone is in its .git folder, which holds its history.
func InGit(inClone string) bool {
	return inClone == ".git" || strings.HasPrefix(inClone, ".git/")
}
