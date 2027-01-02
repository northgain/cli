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

//go:embed clone.sh
var cloneScript string

//go:embed diff.sh
var diffScript string

// DiffRead is the read that prints what the clone in dir holds that its remote's default branch does not, as ParseDiff reads it.
// Each part is cut at most bytes.
func DiffRead(dir string, most int) []string {
	return cloneRead(diffScript, dir, most)
}

// cloneRead runs script after the start that every read of a clone shares.
func cloneRead(script, dir string, most int) []string {
	return []string{"/bin/sh", "-c", cloneScript + script, "sh", strconv.Itoa(most), dir}
}

// RepoDiff is what one clone holds that its remote's default branch does not.
type RepoDiff struct {
	Repo Repo
	// Default is the remote's default branch, empty when the remote had none to clone.
	Default     string
	Commits     DiffPart
	Uncommitted DiffPart
	// Untracked is each file git does not track and does not ignore.
	Untracked DiffList
}

// DiffPart is what git printed of one part of a clone, as plain text.
type DiffPart struct {
	Text string
	// Cut means the rest was left out at the most bytes.
	Cut bool
	// Failed is what git said when it could not read the part.
	Failed string
}

// DiffList is the entries of one part of a clone that git lists, such as the names of files.
type DiffList struct {
	Names []string `json:"names,omitempty"`
	// More is how many names were left out to keep a list short.
	More int `json:"more,omitempty"`
	// Cut means the rest of the list was left out at the most bytes.
	Cut    bool   `json:"cut,omitempty"`
	Failed string `json:"failed,omitempty"`
}

// ParseDiff reads what DiffRead printed for clone.
func ParseDiff(printed string, clone Clone) (RepoDiff, error) {
	files, err := archiveFiles(printed)
	if err != nil {
		return RepoDiff{}, fmt.Errorf("read the changes in %s: %w", clone.Repo.Name, err)
	}
	branch, found := files["default"]
	if !found {
		return RepoDiff{}, fmt.Errorf("read the changes in %s: the read printed no default branch", clone.Repo.Name)
	}
	return RepoDiff{
		Repo:        clone.Repo,
		Default:     branch,
		Commits:     partOf(files, "commits"),
		Uncommitted: partOf(files, "uncommitted"),
		Untracked:   listOf(files, "untracked"),
	}, nil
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
func listOf(files map[string]string, name string) DiffList {
	part := partOf(files, name)
	list := DiffList{Cut: part.Cut, Failed: part.Failed}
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

// Redacted is the diff with each secret replaced, as Redact does, and with the start of one a cut left whole dropped too.
func (d RepoDiff) Redacted(secrets []Secret) RepoDiff {
	part := func(p DiffPart) DiffPart {
		p.Text, p.Failed = Redact(p.Text, secrets), Redact(p.Failed, secrets)
		if p.Cut {
			p.Text = withoutSecretStart(p.Text, secrets)
		}
		return p
	}
	d.Default = Redact(d.Default, secrets)
	d.Commits, d.Uncommitted = part(d.Commits), part(d.Uncommitted)
	names := make([]string, 0, len(d.Untracked.Names))
	for _, name := range d.Untracked.Names {
		names = append(names, Redact(name, secrets))
	}
	d.Untracked.Names, d.Untracked.Failed = names, Redact(d.Untracked.Failed, secrets)
	return d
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

// HistoryCopied reports whether a copy of a clone cut at a path still holds the whole .git folder, its history.
// Docker's archive lists a folder's entries in the order of their names, so a cut before .git or inside it left it out.
func HistoryCopied(cutAt string) bool {
	first, _, _ := strings.Cut(cutAt, "/")
	return cutAt == "" || first > ".git"
}
