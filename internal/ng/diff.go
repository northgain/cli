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

// DiffRead is the read that prints what the clone in dir holds that its remote's default branch does not, as ParseDiff reads it.
// Each part is cut at most bytes.
func DiffRead(dir string, most int) []string {
	return []string{"/bin/sh", "-c", diffScript, "sh", strconv.Itoa(most), dir}
}

// RepoDiff is what one clone holds that its remote's default branch does not.
type RepoDiff struct {
	Repo Repo
	// Default is the remote's default branch, empty when the remote had none to clone.
	Default     string
	Commits     DiffPart
	Uncommitted DiffPart
	Untracked   Untracked
}

// DiffPart is what git printed of one part of a clone, as plain text.
type DiffPart struct {
	Text string
	// Cut means the rest was left out at the most bytes.
	Cut bool
	// Failed is what git said when it could not read the part.
	Failed string
}

// Untracked is each file git does not track and does not ignore.
type Untracked struct {
	Names []string
	// Cut means the rest of the list was left out at the most bytes.
	Cut    bool
	Failed string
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
	part := func(name string) DiffPart {
		_, cut := files[name+".cut"]
		return DiffPart{Text: files[name], Cut: cut, Failed: strings.TrimSpace(files[name+".failed"])}
	}
	untracked := part("untracked")
	return RepoDiff{
		Repo:        clone.Repo,
		Default:     branch,
		Commits:     part("commits"),
		Uncommitted: part("uncommitted"),
		Untracked:   Untracked{Names: untrackedNames(untracked), Cut: untracked.Cut, Failed: untracked.Failed},
	}, nil
}

// untrackedNames splits git's list, leaving out the last name when the list was cut inside it.
func untrackedNames(listed DiffPart) []string {
	if listed.Text == "" {
		return nil
	}
	names := strings.Split(listed.Text, "\x00")
	if listed.Cut || names[len(names)-1] == "" {
		names = names[:len(names)-1]
	}
	return names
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

// withoutSecretStart drops the end of text when it is how a secret starts, as text cut short inside one ends.
func withoutSecretStart(text string, secrets []Secret) string {
	cut := 0
	for _, secret := range secrets {
		value := Printable(secret.Reveal())
		for n := min(len(value)-1, len(text)); n > cut; n-- {
			if strings.HasSuffix(text, value[:n]) {
				cut = n
				break
			}
		}
	}
	return text[:len(text)-cut]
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
