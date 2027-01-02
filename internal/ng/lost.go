package ng

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
)

const (
	// mostLostName is how many characters of one file, stash or commit are kept.
	mostLostName = 200
	// mostLost is how many bytes what is lost takes in an answer. The hub's audit keeps an answer twice over, within MostHubText.
	mostLost = 16 << 10
	// lostIDDigits is long enough that no agent guesses an ID, and short enough to copy.
	lostIDDigits = 16
)

var lostIDPattern = regexp.MustCompile(`^[0-9a-f]{` + strconv.Itoa(lostIDDigits) + `}$`)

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
	Files   DiffList `json:"files"`
	Stashes DiffList `json:"stashes"`
	// Commits is each commit that is on no remote.
	Commits DiffList `json:"commits"`
	// Unread says that ng could not check the repo, and is empty when it could.
	Unread string `json:"unread,omitempty"`
	// Why is what went wrong when it could not, which may name what is on the user's Mac, so no agent is told.
	Why string `json:"-"`
	// stats is the size and time of each file, which tell a file written again since from the same one.
	stats string
}

// ParseLost reads what LostRead printed for clone.
func ParseLost(printed string, clone Clone) (RepoLost, error) {
	files, err := archiveFiles(printed)
	if err != nil {
		return RepoLost{}, fmt.Errorf("read what %s holds: %w", clone.Repo.Name, err)
	}
	for _, part := range []string{"files", "stats", "stashes", "commits"} {
		if _, found := files[part]; !found {
			return RepoLost{}, fmt.Errorf("read what %s holds: the read printed no %s", clone.Repo.Name, part)
		}
	}
	return RepoLost{
		Repo: clone.Repo.Name, Files: listOf(files, "files"), Stashes: listOf(files, "stashes"), Commits: listOf(files, "commits"), stats: files["stats"],
	}, nil
}

// Redacted is what is lost with each secret replaced, as Redact does, and each entry on one line.
func (r RepoLost) Redacted(secrets []Secret) RepoLost {
	for _, list := range r.lists() {
		names := make([]string, 0, len(list.Names))
		for _, name := range list.Names {
			names = append(names, CutLine(Redact(name, secrets), mostLostName))
		}
		list.Names, list.Failed = names, CutLine(Redact(list.Failed, secrets), mostLostName)
	}
	return r
}

// WithoutFiles is what is lost when why is the reason its files are not known.
func (r RepoLost) WithoutFiles(why string) RepoLost {
	r.Files, r.stats = DiffList{Failed: why}, ""
	return r
}

func (r *RepoLost) lists() []*DiffList {
	return []*DiffList{&r.Commits, &r.Stashes, &r.Files}
}

// Empty reports whether git listed nothing, and ng knows it.
func (l DiffList) Empty() bool {
	return len(l.Names) == 0 && l.More == 0 && !l.Cut && l.Failed == ""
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
		parts = append(parts, strconv.Quote(repo.Repo), strconv.FormatBool(repo.Unread != ""), strconv.Quote(repo.stats))
		for _, list := range repo.lists() {
			parts = append(parts, fmt.Sprintf("%t %t %q", list.Cut, list.Failed != "", list.Names))
		}
	}
	if len(lost.Repos) == 0 {
		return Lost{}
	}
	lost.ID = hashOf(lostIDDigits, parts...)
	return lost
}

// unchecked reports whether ng could not check all that would be lost.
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
	for most := 100; ; most /= 2 {
		if short := l.withMost(most); most == 0 || len(encoded(short)) <= mostLost {
			return short
		}
	}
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

// lines lists what is lost for the user, each list cut to as many names as fit in room.
func (l Lost) lines(room int) []string {
	for most := 10; ; most-- {
		lines := l.withMost(most).allLines()
		switch {
		case len(lines) <= room:
			return lines
		case most == 0:
			return append(lines[:max(room-1, 0)], "    … and more")
		}
	}
}

func (l Lost) allLines() []string {
	var lines []string
	for _, repo := range l.Repos {
		if repo.Unread != "" {
			unread := repo.Unread
			if repo.Why != "" {
				unread += ": " + CutLine(repo.Why, mostLostName)
			}
			lines = append(lines, "  · any work in "+repo.Repo+" it has not pushed", "    "+unread)
			continue
		}
		lines = append(lines, "  · in "+repo.Repo+":")
		lines = append(lines, repo.Commits.lines("commit not pushed", "commits not pushed")...)
		lines = append(lines, repo.Stashes.lines("stash", "stashes")...)
		lines = append(lines, repo.Files.lines("file not committed", "files not committed")...)
	}
	return lines
}

func (l DiffList) lines(one, many string) []string {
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

// RemoveDetails is what a request to remove a worker chooses.
type RemoveDetails struct {
	// Discard is the ID of the lost work its caller was told of and discards, and is empty to be told.
	Discard string `json:"discard,omitempty"`
}

// Encode is the details as a request keeps them.
func (d RemoveDetails) Encode() string {
	return encoded(d)
}

// DiscardRefused refuses a discard no Lost has as its ID, and is nil for an empty one.
func DiscardRefused(discard string) *Diagnostic {
	if discard == "" || lostIDPattern.MatchString(discard) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError, Reason: ReasonUnusable, Summary: "discard is not an ID that ng gave",
		Fix: "call ng_request_remove without it first, and take the ID from its answer",
	}
}

// RemoveAsked is an orchestrator's request to remove its worker, and what ng found for it.
type RemoveAsked struct {
	Request  HubRequest
	Standing RequestStanding
	// Hub is the container of this ng's hub.
	Hub string
	// Lost is nil until it was read, which a plan asks for.
	Lost *Lost
}

// RemovePlan is what an orchestrator's removal does.
type RemovePlan struct {
	Actions []EndAction
	// ReadLost means nothing else refuses the removal, so what would be lost is to be read and the run planned again.
	ReadLost bool
	Refused  *Diagnostic
}

// PlanRequestedRemove removes only the orchestrator's own worker, and only when nothing is lost by it, or exactly what the request says to discard.
// It keeps the record that the user stopped the worker, so a start under its name still waits for them to agree.
func PlanRequestedRemove(asked RemoveAsked, found Agent, container AgentContainer) RemovePlan {
	if refused := asked.Standing.Refused(asked.Request, found, container.State != ContainerMissing); refused != nil {
		return RemovePlan{Refused: refused}
	}
	var details RemoveDetails
	if err := decodeReply([]byte(asked.Request.Details), &details); err != nil {
		return RemovePlan{Refused: unreadableChoices()}
	}
	switch {
	case container.State == ContainerMissing:
		return RemovePlan{}
	case container.State == ContainerRunning && asked.Standing.ranSince(container.Started):
		return RemovePlan{Refused: changedSince(found, "was started again since you asked, so ng left it running")}
	case asked.Lost == nil:
		return RemovePlan{ReadLost: true}
	case len(asked.Lost.Repos) > 0 && details.Discard != asked.Lost.ID:
		return RemovePlan{Refused: asked.Lost.refused(found, details.Discard != "")}
	}
	actions, refused := PlanRemove(found, container.State, asked.Hub, nil)
	return RemovePlan{Actions: actions, Refused: refused}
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
	case l.unchecked():
		refused.Reason = ReasonCheckFailed
		refused.Summary = "ng could not check all that removing " + worker.Named() + " would throw away, so it changed nothing"
	}
	return &refused
}
