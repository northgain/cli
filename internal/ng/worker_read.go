package ng

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// mostRead is how many bytes what a worker said or changed takes in an answer, as JSON: far less than a harness takes from one tool.
	mostRead = 32 << 10
	// mostEntry is how many of those one entry of a log takes, and mostScreen its screen, so a page always has room for an entry.
	mostEntry  = mostRead / 2
	mostScreen = mostRead / 4
	// entryIDDigits is as long as the ID of lost work, which is copied the same way.
	entryIDDigits = lostIDDigits
	// mostBranch is how many characters of a branch's name are shown.
	mostBranch = 200
	// leastLine is how many characters are kept of why a part of a repo failed, however many repos share an answer.
	leastLine = 40
	// shownCommit is how many digits of a commit are shown.
	shownCommit = 12
)

var entryIDPattern = regexp.MustCompile(`^[0-9a-f]{` + strconv.Itoa(entryIDDigits) + `}$`)

// LogDetails is what a request to read a worker's log chooses.
type LogDetails struct {
	// Before is the ID of the entry the page before ended with, and is empty for the newest page.
	Before string `json:"before,omitempty"`
}

// Encode is the details as a request keeps them.
func (d LogDetails) Encode() string {
	return encoded(d)
}

// Check refuses a place in a log that no page gave.
func (d LogDetails) Check() *Diagnostic {
	if d.Before == "" || entryIDPattern.MatchString(d.Before) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError, Reason: ReasonUnusable, Summary: "before is not a place in a log that ng gave",
		Fix: "take it from older in the last answer of ng_logs, or leave it out for the newest page",
	}
}

// LogDetails is what the request chose of its worker's log, or why ng cannot use it.
func (r HubRequest) LogDetails() (LogDetails, *Diagnostic) {
	var details LogDetails
	if err := decodeReply([]byte(r.Details), &details); err != nil {
		return LogDetails{}, unreadableChoices()
	}
	return details, details.Check()
}

// LogPage is one page of a worker's log, newest first, for its orchestrator.
type LogPage struct {
	Entries []LogEntry `json:"entries"`
	// Screen is the last lines of what its screen shows now, only on the newest page.
	Screen []string `json:"screen,omitempty"`
	// Older is the ID to ask for the next page with, and is empty on the last one.
	Older string `json:"older,omitempty"`
	// LeftOut is how many bytes of the conversation are older than what ng reads, only on the last page.
	LeftOut int `json:"left_out,omitempty"`
}

// LogRead is what was read of a log, its entries oldest first.
type LogRead struct {
	Entries []LogEntry
	Screen  []string
	LeftOut int
}

// Page is the newest entries older than the one whose ID is before, or the newest of all when it is empty, as many as fit.
// An entry is found by its ID and not its number, so what the worker adds meanwhile moves no page.
func (r LogRead) Page(before string) (LogPage, *Diagnostic) {
	end := len(r.Entries)
	page := LogPage{Entries: []LogEntry{}}
	if before == "" {
		page.Screen = shortScreen(r.Screen)
	} else if end = indexOfEntry(r.Entries, before); end < 0 {
		return LogPage{}, &Diagnostic{
			Severity: SeverityError, Reason: ReasonNotFound, Summary: "The log no longer holds the place the last page ended at",
			Detail: "the worker began a new conversation, or wrote so much since that the place is past what ng reads",
			Fix:    "call ng_logs without before, to read from the newest",
		}
	}
	for room := mostRead - len(encoded(page)); end > 0; end-- {
		entry := r.Entries[end-1].short()
		if room -= len(encoded(entry)) + 1; room < 0 {
			break
		}
		page.Entries = append(page.Entries, entry)
	}
	if end > 0 {
		page.Older = page.Entries[len(page.Entries)-1].ID
	} else {
		page.LeftOut = r.LeftOut
	}
	return page, nil
}

// indexOfEntry finds the oldest entry of that ID, so a worker that saves one ID twice never has its reader go round in a circle.
func indexOfEntry(entries []LogEntry, id string) int {
	for i, entry := range entries {
		if entry.ID == id {
			return i
		}
	}
	return -1
}

func shortScreen(lines []string) []string {
	for most := mostScreen; ; most /= 2 {
		var short []string
		for _, line := range lines {
			line, _ = cutBytes(line, most)
			short = append(short, line)
		}
		if most == 0 || len(encoded(short)) <= mostScreen {
			return short
		}
	}
}

// short is the entry with each of its texts cut until it takes at most mostEntry.
func (e LogEntry) short() LogEntry {
	for most := mostEntry; ; most /= 2 {
		if short := e.cutTo(most); most == 0 || len(encoded(short)) <= mostEntry {
			return short
		}
	}
}

func (e LogEntry) cutTo(most int) LogEntry {
	cut := func(text string) string {
		kept, left := cutBytes(text, most)
		e.Cut = e.Cut || left
		return kept
	}
	if e.Words != nil {
		words := *e.Words
		words.Text = cut(words.Text)
		e.Words = &words
	}
	if e.Tool != nil {
		tool := *e.Tool
		tool.Name, tool.Output = cut(tool.Name), nil
		for _, line := range e.Tool.Output {
			tool.Output = append(tool.Output, cut(line))
		}
		e.Tool = &tool
	}
	return e
}

// cutBytes is the start of text in at most most bytes, never splitting a character, and whether any was left out.
func cutBytes(text string, most int) (string, bool) {
	if len(text) <= most {
		return text, false
	}
	for most > 0 && !utf8.RuneStart(text[most]) {
		most--
	}
	return text[:most], true
}

// WorkerChanges is what each repo of a worker holds that its default branch does not, for its orchestrator.
type WorkerChanges struct {
	Repos []RepoChanges `json:"repos"`
}

// RepoChanges is a RepoDiff under its repo's name.
type RepoChanges struct {
	Repo string `json:"repo"`
	// Default is empty when the remote had no default branch to clone.
	Default     string    `json:"default,omitempty"`
	Commits     DiffPart  `json:"commits"`
	Uncommitted DiffPart  `json:"uncommitted"`
	Untracked   CloneList `json:"untracked"`
}

// ChangesOf is diffs, in their order, as an answer holds them.
func ChangesOf(diffs []RepoDiff) *WorkerChanges {
	changes := WorkerChanges{Repos: make([]RepoChanges, 0, len(diffs))}
	for _, d := range diffs {
		changes.Repos = append(changes.Repos, RepoChanges{Repo: d.Repo.Name, Default: d.Default, Commits: d.Commits, Uncommitted: d.Uncommitted, Untracked: d.Untracked})
	}
	return &changes
}

// short is the changes with every part cut alike until they take at most mostRead, so a small part stays whole beside a large one.
func (c WorkerChanges) short() WorkerChanges {
	for most := mostRead; ; most = most * 3 / 4 {
		if c = c.cutTo(most); most == 0 || len(encoded(c)) <= mostRead {
			return c
		}
	}
}

func (c WorkerChanges) cutTo(most int) WorkerChanges {
	// Never cut to nothing, which would read as a part that did not fail.
	line := func(text string) string { return CutLine(text, min(mostAnswerLine, max(most, leastLine))) }
	part := func(p DiffPart) DiffPart {
		text, cut := cutBytes(p.Text, most)
		p.Text, p.Cut, p.Failed = text, p.Cut || cut, line(p.Failed)
		return p
	}
	repos := make([]RepoChanges, 0, len(c.Repos))
	for _, r := range c.Repos {
		r.Default = line(r.Default)
		r.Commits, r.Uncommitted = part(r.Commits), part(r.Uncommitted)
		names, room := []string{}, most
		for _, name := range r.Untracked.Names {
			name = cutTo(name, mostLostName)
			if room -= len(name); room < 0 {
				break
			}
			names = append(names, name)
		}
		r.Untracked.More += len(r.Untracked.Names) - len(names)
		r.Untracked.Names, r.Untracked.Failed = names, line(r.Untracked.Failed)
		repos = append(repos, r)
	}
	return WorkerChanges{Repos: repos}
}

// TeamShown is every worker of an orchestrator, and how many more may start.
type TeamShown struct {
	Workers []WorkerShown `json:"workers"`
	// Left is how many more workers it has, past what an answer holds.
	Left int `json:"left,omitempty"`
	// MayStart is nil when ng could not tell.
	MayStart *int `json:"may_start,omitempty"`
}

// WorkerShown is how one worker is doing, for its orchestrator.
type WorkerShown struct {
	Worker string     `json:"worker"`
	State  AgentState `json:"state"`
	// BlockedOn and Message are empty unless it is blocked.
	BlockedOn BlockedOn `json:"blocked_on,omitempty"`
	Message   string    `json:"message,omitempty"`
	// Ticket and Title are empty for a worker on a name.
	Ticket string       `json:"ticket,omitempty"`
	Title  string       `json:"title,omitempty"`
	Repos  []WorkerRepo `json:"repos,omitempty"`
	// Unread says what ng could not read of it, and is empty when it could.
	Unread string `json:"unread,omitempty"`
}

// WorkerRepo is a repo a worker clones, and what it has checked out there.
type WorkerRepo struct {
	Repo string `json:"repo"`
	CloneHead
	Unread string `json:"unread,omitempty"`
}

// AgentGone is a worker the hub still knows whose container is gone.
const AgentGone AgentState = "gone"

// Shown is how the worker is doing. Nothing it chose the words of is in it: RedactedWith adds that once its secrets are known.
func (w TeamWorker) Shown() WorkerShown {
	if w.Listed == nil {
		return WorkerShown{Worker: w.Target, State: AgentGone}
	}
	shown := WorkerShown{Worker: w.Target, State: w.Listed.State, BlockedOn: w.Listed.BlockedOn, Title: w.Listed.TicketTitle}
	if ticket, on := w.Listed.Ticket(); on {
		shown.Ticket = ticket.String()
	}
	if w.Listed.Unread != nil {
		shown.Unread = w.Listed.Unread.Summary
	}
	return shown
}

// RedactedWith adds the question or error the worker is blocked on and what its repos have checked out, each of secrets replaced.
func (s WorkerShown) RedactedWith(message string, repos []WorkerRepo, secrets []Secret) WorkerShown {
	s.Message = Redact(message, secrets)
	for _, repo := range repos {
		repo.Branch = CutLine(Redact(repo.Branch, secrets), mostBranch)
		s.Repos = append(s.Repos, repo)
	}
	return s
}

// short is the team with every message cut alike until it takes at most mostRead, then the last workers left out until the rest does.
func (t TeamShown) short() TeamShown {
	workers := t.Workers
	for most := mostMessage; len(encoded(t)) > mostRead && most > 0; most /= 2 {
		t.Workers = make([]WorkerShown, 0, len(workers))
		for _, worker := range workers {
			worker.Message = cutTo(worker.Message, most)
			t.Workers = append(t.Workers, worker)
		}
	}
	for len(encoded(t)) > mostRead && len(t.Workers) > 0 {
		t.Workers, t.Left = t.Workers[:len(t.Workers)-1], t.Left+1
	}
	return t
}

// CloneHead is what a clone has checked out: a branch, or a commit on none.
type CloneHead struct {
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// HeadFile is the file in the folder of a clone that says what it has checked out.
const HeadFile = ".git/HEAD"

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
	case onBranch && branch != "" && branch != ".invalid":
		return CloneHead{Branch: branch}, nil
	case commitPattern.MatchString(head):
		return CloneHead{Commit: head[:shownCommit]}, nil
	}
	return CloneHead{}, errors.New("read what is checked out: the file names no branch and no commit")
}
