package ng

import (
	"slices"
	"unicode/utf8"
)

const (
	// mostRead is how many bytes what a worker said or changed takes in an answer, as JSON: far less than a harness takes from one tool.
	mostRead = 32 << 10
	// mostEntry is how many of those one entry of a log takes, and mostScreen its screen, so a page always has room for an entry.
	mostEntry  = mostRead / 2
	mostScreen = mostRead / 4

	// leastLine is how many characters are kept of why a part of a repo failed, however many repos share an answer.
	leastLine = 40
)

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
	if d.Before == "" || shortIDPattern.MatchString(d.Before) {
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
	// ScreenCut means the ends of the screen's long lines were left out.
	ScreenCut bool `json:"screen_cut,omitempty"`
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
		page.Screen, page.ScreenCut = shortScreen(r.Screen)
		// The oldest of that ID, so a worker that saves one ID twice never has its reader go round in a circle.
	} else if end = slices.IndexFunc(r.Entries, func(e LogEntry) bool { return e.ID == before }); end < 0 {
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

func shortScreen(lines []string) (short []string, cut bool) {
	short = fitted(mostScreen, mostScreen, func(most int) []string {
		var short []string
		for _, line := range lines {
			line, _ = CutBytes(line, most)
			short = append(short, line)
		}
		return short
	})
	return short, !slices.Equal(short, lines)
}

func (e LogEntry) short() LogEntry {
	return fitted(mostEntry, mostEntry, e.cutTo)
}

func (e LogEntry) cutTo(most int) LogEntry {
	cut := func(text string) string {
		kept, left := CutBytes(text, most)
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

// fitted is what cut makes of a value with the most of it, from start down, that takes at most limit bytes as JSON. Cut to nothing, it may still take more.
func fitted[T any](start, limit int, cut func(most int) T) T {
	for most := start; ; most /= 2 {
		if short := cut(most); most == 0 || len(encoded(short)) <= limit {
			return short
		}
	}
}

// CutBytes is the start of text in at most most bytes, never splitting a character, and whether any was left out.
func CutBytes(text string, most int) (string, bool) {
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
	return fitted(mostRead, mostRead, c.cutTo)
}

func (c WorkerChanges) cutTo(most int) WorkerChanges {
	// Never cut to nothing, which would read as a part that did not fail.
	line := func(text string) string { return CutLine(text, min(mostAnswerLine, max(most, leastLine))) }
	part := func(p DiffPart) DiffPart {
		text, cut := CutBytes(p.Text, most)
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
