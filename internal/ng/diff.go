package ng

import (
	_ "embed"
	"fmt"
	"strings"
)

//go:embed diff.sh
var diffScript string

// DiffRead is the read that prints what the clone in dir holds that its remote's default branch does not, as ParseDiff reads it.
// Each part is cut at most bytes.
func DiffRead(dir string, most int) []string {
	return cloneRead(diffScript, dir, most)
}

// RepoDiff is what one clone holds that its remote's default branch does not.
type RepoDiff struct {
	Repo Repo
	// Default is the remote's default branch, empty when the remote had none to clone.
	Default     string
	Commits     DiffPart
	Uncommitted DiffPart
	// Untracked is each file git does not track and does not ignore.
	Untracked CloneList
}

// DiffPart is what git printed of one part of a clone, as plain text.
type DiffPart struct {
	Text string `json:"text,omitempty"`
	// Cut means the rest was left out at the most bytes.
	Cut bool `json:"cut,omitempty"`
	// Failed is what git said when it could not read the part.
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
	d.Untracked = d.Untracked.redacted(secrets)
	return d
}

// HistoryCopied reports whether a copy of a clone cut at a path still holds the whole .git folder, its history.
// Docker's archive lists a folder's entries in the order of their names, so a cut before .git or inside it left it out.
func HistoryCopied(cutAt string) bool {
	first, _, _ := strings.Cut(cutAt, "/")
	return cutAt == "" || first > ".git"
}
