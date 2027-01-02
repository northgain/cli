package ng

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	// mostLostName is how many characters of one file, stash or commit are kept.
	mostLostName = 200
	// mostLost is how many bytes what is lost takes in an answer. The hub's audit keeps an answer twice over, within MostHubText.
	mostLost = 16 << 10
	// shortIDDigits is long enough that no agent guesses an ID, and short enough to copy.
	shortIDDigits = 16
)

var shortIDPattern = regexp.MustCompile(`^[0-9a-f]{` + strconv.Itoa(shortIDDigits) + `}$`)

//go:embed lost.sh
var lostScript string

// LostRead is the read that prints what the clone in dir holds that nothing else does, as ParseLost reads it.
// Each part is cut at most bytes.
func LostRead(dir string, most int) []string {
	return cloneRead(lostScript, dir, most)
}

// Lost is what removing an agent throws away for good, in each of its repos that holds any or that ng could not check.
type Lost struct {
	// ID changes with what would be lost, so a discard names exactly what its caller was told of.
	ID    string     `json:"id"`
	Repos []RepoLost `json:"repos,omitempty"`
}

// RepoLost is what one clone holds that nothing else does.
type RepoLost struct {
	Repo string `json:"repo"`
	// Files is each file not committed, after the two letters git status marks it with.
	Files   CloneList `json:"files"`
	Stashes CloneList `json:"stashes"`
	// Commits is each commit that is on no remote.
	Commits CloneList `json:"commits"`
	// Unread says that ng could not check the repo, and is empty when it could.
	Unread string `json:"unread,omitempty"`
	// Why is what went wrong when it could not, which may name what is on the user's Mac, so no agent is told.
	Why string `json:"-"`
	// sum changes with every entry, also those a cut left out, and with the size and time of each file.
	sum string
}

// ParseLost reads what LostRead printed for clone.
func ParseLost(printed string, clone Clone) (RepoLost, error) {
	files, err := archiveFiles(printed)
	if err != nil {
		return RepoLost{}, fmt.Errorf("read what %s holds: %w", clone.Repo.Name, err)
	}
	for _, part := range []string{"files", "stashes", "commits", "sum"} {
		if _, found := files[part]; !found {
			return RepoLost{}, fmt.Errorf("read what %s holds: the read printed no %s", clone.Repo.Name, part)
		}
	}
	return RepoLost{
		Repo: clone.Repo.Name, Files: listOf(files, "files"), Stashes: listOf(files, "stashes"), Commits: listOf(files, "commits"), sum: files["sum"],
	}, nil
}

// Redacted is what is lost with each secret replaced, as Redact does, and each entry on one line with its spaces kept, since git marks a file with them.
func (r RepoLost) Redacted(secrets []Secret) RepoLost {
	oneLine := strings.NewReplacer("\n", " ", "\t", " ")
	for _, list := range r.lists() {
		*list = list.redacted(secrets)
		for i, name := range list.Names {
			list.Names[i] = cutTo(oneLine.Replace(name), mostLostName)
		}
		list.Failed = CutLine(list.Failed, mostLostName)
	}
	return r
}

// WithoutFiles is what is lost when why is the reason its files are not known.
func (r RepoLost) WithoutFiles(why string) RepoLost {
	r.Files = CloneList{Failed: why}
	return r
}

// WhyUnread is why ng could not check the repo in full, for the user alone.
func (r RepoLost) WhyUnread() string {
	if r.Why == "" {
		return r.Unread
	}
	return r.Unread + ": " + CutLine(r.Why, mostLostName)
}

func (r *RepoLost) lists() []*CloneList {
	return []*CloneList{&r.Commits, &r.Stashes, &r.Files}
}

// LostOf is what removing agent throws away, given what each of its clones holds.
func LostOf(agent Agent, clones []RepoLost) Lost {
	var lost Lost
	parts := []string{agent.HubToken.String()}
	for _, repo := range clones {
		if repo.Unread == "" && repo.Files.Empty() && repo.Stashes.Empty() && repo.Commits.Empty() {
			continue
		}
		lost.Repos = append(lost.Repos, repo)
		// Why a part could not be read is left out, since the same failure can be worded anew each time.
		parts = append(parts, strconv.Quote(repo.Repo), strconv.FormatBool(repo.Unread != ""), strconv.Quote(repo.sum))
		for _, list := range repo.lists() {
			parts = append(parts, fmt.Sprintf("%t %t %q", list.Cut, list.Failed != "", list.Names))
		}
	}
	if len(lost.Repos) == 0 {
		return Lost{}
	}
	lost.ID = hashOf(shortIDDigits, parts...)
	return lost
}

func (l Lost) unchecked() bool {
	for _, repo := range l.Repos {
		if repo.Unread != "" {
			return true
		}
		for _, list := range repo.lists() {
			if list.Cut || list.Failed != "" {
				return true
			}
		}
	}
	return false
}

// short is what is lost with each list cut to as many names as fit in mostLost, and how many were left out.
func (l Lost) short() Lost {
	return fitted(100, mostLost, l.withMost)
}

func (l Lost) withMost(names int) Lost {
	repos := make([]RepoLost, 0, len(l.Repos))
	for _, repo := range l.Repos {
		for _, list := range repo.lists() {
			if left := len(list.Names) - names; left > 0 {
				list.Names, list.More = list.Names[:names], list.More+left
			}
		}
		repos = append(repos, repo)
	}
	l.Repos = repos
	return l
}

// warning is what the user is told that removing an agent loses, with its lost work in at most room lines. clones means it clones a repo.
func (l Lost) warning(clones bool, room int) []string {
	lines := []string{"Removing it deletes its container. You will lose:", "  · its conversation"}
	if !clones {
		lines = append(lines, "  · any file it made")
	} else {
		lines = append(lines, l.lines(room)...)
		lines = append(lines, "  · files git ignores, and files outside its repos (not checked)", "  · stashes and commits in a submodule (not checked)", "  · commits only on a tag or in the reflog (not checked)")
		if len(l.Repos) == 0 {
			lines = append(lines, "ng found no other file, stash or commit that is not pushed.")
		}
	}
	return append(lines, "This cannot be undone.")
}

// lines lists what is lost for the user. However little room there is, it names as many repos as it can before it leaves one out.
func (l Lost) lines(room int) []string {
	for most := 10; ; most-- {
		lines := l.withMost(most).allLines()
		switch {
		case len(lines) <= room:
			return lines
		case most == 0:
			return l.repoLines(room)
		}
	}
}

func (l Lost) repoLines(room int) []string {
	var lines []string
	for i, repo := range l.Repos {
		if left := len(l.Repos) - i; i >= room-1 && left > 1 {
			return append(lines, "  · any work in "+strconv.Itoa(left)+" more repos it has not pushed")
		}
		lines = append(lines, "  · any work in "+repo.Repo+" it has not pushed")
	}
	return lines
}

func (l Lost) allLines() []string {
	var lines []string
	for _, repo := range l.Repos {
		if repo.Unread != "" {
			lines = append(lines, "  · any work in "+repo.Repo+" it has not pushed", "    "+repo.WhyUnread())
			continue
		}
		lines = append(lines, "  · in "+repo.Repo+":")
		lines = append(lines, repo.Commits.lines("commit not pushed", "commits not pushed")...)
		lines = append(lines, repo.Stashes.lines("stash", "stashes")...)
		lines = append(lines, repo.Files.lines("file not committed", "files not committed")...)
	}
	return lines
}

func (l CloneList) lines(one, many string) []string {
	if l.Empty() {
		return nil
	}
	var lines []string
	switch count := len(l.Names) + l.More; {
	case l.Cut:
		lines = append(lines, "    more than "+strconv.Itoa(count)+" "+many)
	case count == 1:
		lines = append(lines, "    1 "+one)
	case count > 1:
		lines = append(lines, "    "+strconv.Itoa(count)+" "+many)
	}
	for _, name := range l.Names {
		lines = append(lines, "      "+name)
	}
	if l.More > 0 && len(l.Names) > 0 {
		lines = append(lines, "      … and "+strconv.Itoa(l.More)+" more")
	}
	if l.Failed != "" {
		lines = append(lines, "    "+many+" ng could not read: "+l.Failed)
	}
	return lines
}

// refused says why a removal waits for its caller to discard what is lost. told means the caller named something else to discard.
func (l Lost) refused(worker Agent, told bool) *Diagnostic {
	refused := Diagnostic{
		Severity: SeverityError, Reason: ReasonLosesWork,
		Summary: "Removing " + worker.Named() + " would throw away work, so ng changed nothing",
		Detail:  "lost lists it for each repo",
		Fix:     "have the worker commit and push what is worth keeping, or discard it all: call ng_request_remove again with discard " + l.ID,
	}
	switch {
	case told:
		refused.Summary = "What removing " + worker.Named() + " would throw away is not what you were told, so ng changed nothing"
		refused.Fix += ". If it keeps changing, stop the worker first"
	case l.unchecked():
		refused.Reason = ReasonCheckFailed
		refused.Summary = "ng could not check all that removing " + worker.Named() + " would throw away, so it changed nothing"
	}
	return &refused
}
