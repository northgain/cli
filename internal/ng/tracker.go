package ng

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TrackerScript is the program in a tracker's folder on this Mac that ng runs to talk to the tracker.
const TrackerScript = "ng-tracker"

// TrackerFiles matches, as a git pathspec, every tracker settings file in a repo: in its root .ng and in each app's.
const TrackerFiles = ":(glob)**/" + trackerDir + "/*/*" + trackerExt

const (
	trackerDir = ".ng/trackers"
	trackerExt = ".toml"
)

var (
	// trackerPrefix is short enough that a ticket, its prefix, a dash and an issue number, still fits an agent's name.
	trackerPrefix = regexp.MustCompile(`^[a-z][a-z0-9]{0,20}$`)
	// branchName is a git branch name that cannot read as an option, a revision or a path that climbs.
	branchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)
)

// TrackerLevel is where a tracker settings file sits. For one prefix, the file at the higher level wins.
type TrackerLevel int

// The levels a tracker settings file can sit at, lowest first.
const (
	TrackerOnMac TrackerLevel = iota
	TrackerInRoot
	TrackerInApp
)

// TrackerFile is one tracker settings file: .ng/trackers/<tracker>/<name>.toml in a repo, or <tracker>/<name>.toml on this Mac.
type TrackerFile struct {
	// Tracker is the folder it is in, which names the tracker whose script reads it.
	Tracker string
	Name    string
	// Repo is the repo it is in, and is the zero Repo on this Mac.
	Repo Repo
	// Path is where it is: from the repo's root, or on this Mac.
	Path  string
	Level TrackerLevel
	// Prefix is the one setting ng reads. The rest of Settings is the script's.
	Prefix   string
	Settings []byte
}

// Where names the file to the user: its path on this Mac, or its repo and its path in the repo.
func (f TrackerFile) Where() string {
	if f.Level == TrackerOnMac {
		return f.Path
	}
	return f.Repo.Name + "/" + f.Path
}

// IsTrackerName reports whether name can name a tracker's folder or a settings file in it.
func IsTrackerName(name string) bool {
	return agentName.MatchString(name)
}

// CheckPrefix refuses a prefix a ticket cannot start with.
func CheckPrefix(prefix string) error {
	if !trackerPrefix.MatchString(prefix) {
		return fmt.Errorf("prefix %q must be a lowercase letter, then at most 20 lowercase letters and digits", prefix)
	}
	return nil
}

// RepoFile is one file read from a repo.
type RepoFile struct {
	// Path is where it is, from the repo's root, with slashes.
	Path string
	Data []byte
}

// TrackerFilesIn picks the tracker settings files out of files read from repo, and leaves out any whose folder or name ng cannot use.
// Their prefixes are not read yet.
func TrackerFilesIn(repo Repo, files []RepoFile) []TrackerFile {
	var found []TrackerFile
	for _, file := range files {
		app, inTrackers, ok := strings.Cut(file.Path, trackerDir+"/")
		if !ok || (app != "" && !strings.HasSuffix(app, "/")) {
			continue
		}
		tracker, base, ok := strings.Cut(inTrackers, "/")
		name, isTOML := strings.CutSuffix(base, trackerExt)
		if !ok || !isTOML || !IsTrackerName(tracker) || !IsTrackerName(name) {
			continue
		}
		level := TrackerInRoot
		if app != "" {
			level = TrackerInApp
		}
		found = append(found, TrackerFile{
			Tracker: tracker, Name: name, Repo: repo, Path: file.Path, Level: level, Settings: file.Data,
		})
	}
	return found
}

// FindTracker returns the file that defines prefix, and false when none does.
// A file in a repo beats one on this Mac, and in one repo an app's file beats the root's.
// A prefix two repos define, or two files at the winning level, is refused with a diagnostic naming both files.
func FindTracker(files []TrackerFile, prefix string) (TrackerFile, bool, []Diagnostic) {
	var defining []TrackerFile
	for _, file := range files {
		if file.Prefix == prefix {
			defining = append(defining, file)
		}
	}
	if len(defining) == 0 {
		return TrackerFile{}, false, nil
	}
	slices.SortFunc(defining, func(a, b TrackerFile) int { return strings.Compare(a.Where(), b.Where()) })

	top := slices.MaxFunc(defining, func(a, b TrackerFile) int { return int(a.Level - b.Level) }).Level
	for i, file := range defining {
		for _, other := range defining[:i] {
			inTwoRepos := file.Level != TrackerOnMac && other.Level != TrackerOnMac && !file.Repo.Is(other.Repo)
			if inTwoRepos || (file.Level == top && other.Level == top) {
				return TrackerFile{}, true, []Diagnostic{prefixClash(prefix, other, file)}
			}
		}
	}
	winner := slices.IndexFunc(defining, func(file TrackerFile) bool { return file.Level == top })
	return defining[winner], true, nil
}

// prefixClash says two files define one prefix. ng cannot know which the user means, so there is no fix.
func prefixClash(prefix string, a, b TrackerFile) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  fmt.Sprintf("two tracker files define the prefix %q", prefix),
		Detail:   a.Where() + " and " + b.Where(),
	}
}

// Ticket is one ticket of a tracker: its prefix, then its number, as in api-42.
type Ticket struct {
	Prefix string
	Number int
}

func (t Ticket) String() string {
	return t.Prefix + "-" + strconv.Itoa(t.Number)
}

// ParseTicket reads a ticket written as <prefix>-<number>, and reports false for anything else.
func ParseTicket(text string) (Ticket, bool) {
	prefix, digits, ok := strings.Cut(text, "-")
	if !ok || !trackerPrefix.MatchString(prefix) || !issueNumber.MatchString(digits) {
		return Ticket{}, false
	}
	number, err := strconv.Atoi(digits)
	if err != nil {
		return Ticket{}, false
	}
	return Ticket{Prefix: prefix, Number: number}, true
}

// TicketDetails is what a tracker's script says of a ticket.
type TicketDetails struct {
	Title string
	Body  string
	// Repo is the repo the ticket's code is in.
	Repo Repo
	// Branch is the branch the ticket's work goes on.
	Branch string
	// Closing is the text that closes the ticket when it is in a merged pull request's body, and is empty for a tracker that needs none.
	Closing string
}

type ticketReply struct {
	Title   *string `json:"title"`
	Body    *string `json:"body"`
	Repo    *string `json:"repo"`
	Branch  *string `json:"branch"`
	Closing *string `json:"closing"`
}

// ParseTicketReply reads what a tracker's script prints for get: one JSON object holding title, body, repo, branch and closing, and nothing else.
// The repo and the branch are checked, since each becomes an argument.
func ParseTicketReply(reply []byte) (TicketDetails, error) {
	decoder := json.NewDecoder(bytes.NewReader(reply))
	decoder.DisallowUnknownFields()
	var got ticketReply
	if err := decoder.Decode(&got); err != nil {
		return TicketDetails{}, fmt.Errorf("not the JSON object ng reads: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return TicketDetails{}, errors.New("more than one JSON object")
	}
	fields := []struct {
		key   string
		value *string
	}{{"title", got.Title}, {"body", got.Body}, {"repo", got.Repo}, {"branch", got.Branch}, {"closing", got.Closing}}
	for _, field := range fields {
		if field.value == nil {
			return TicketDetails{}, fmt.Errorf("no %s", field.key)
		}
	}
	if strings.TrimSpace(*got.Title) == "" {
		return TicketDetails{}, errors.New("an empty title")
	}
	repo, err := ParseRepo(*got.Repo)
	if err != nil {
		return TicketDetails{}, fmt.Errorf("repo %w", err)
	}
	if err := checkBranch(*got.Branch); err != nil {
		return TicketDetails{}, err
	}
	return TicketDetails{Title: *got.Title, Body: *got.Body, Repo: repo, Branch: *got.Branch, Closing: *got.Closing}, nil
}

// checkBranch refuses a branch name git would refuse, or that could climb out of a folder or read as something else.
func checkBranch(branch string) error {
	refused := !branchName.MatchString(branch) ||
		strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.Contains(branch, "/.") ||
		strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") || strings.HasSuffix(branch, ".lock")
	if refused {
		return fmt.Errorf("branch %q is not a branch name ng takes", branch)
	}
	return nil
}
