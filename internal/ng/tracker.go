package ng

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// TrackersDir is the folder of ng's config on this Mac that holds one folder for each tracker.
	TrackersDir = "trackers"
	// TrackerScript is the program in a tracker's folder that ng runs to talk to the tracker.
	TrackerScript = "ng-tracker"
	// TrackerPathspec matches every tracker settings file in a repo, in its root .ng and in each app's.
	TrackerPathspec = ":(glob)**/" + repoTrackersDir + "/*/*" + trackerExt

	repoTrackersDir = NgFolder + "/" + TrackersDir
	trackerExt      = ".toml"
)

var (
	// trackerPrefix is short enough that a ticket, its prefix, a dash and an issue number, still fits an agent's name.
	trackerPrefix = regexp.MustCompile(`^[a-z][a-z0-9]{0,20}$`)
)

// ErrTrackerNotInstalled says a tracker's script is not on this Mac.
var ErrTrackerNotInstalled = errors.New("the tracker is not installed")

// InstallTracker is the choice of ng setup's menu that installs a tracker.
const InstallTracker = "Install tracker"

const installTrackerFix = "ng setup, then " + InstallTracker

// TrackerNotInstalled says the tracker's script is not on this Mac, and how to install it.
func TrackerNotInstalled(tracker string) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  "the " + tracker + " tracker is not installed on this Mac",
		Fix:      installTrackerFix,
	}
}

// TrackerOutdated warns that installing the tracker would update its files on this Mac, as the setup menu says of it, and is nil when it would not
// or ng ships no such tracker. Only a warning: the script still runs, and ng never replaces it without being asked.
func TrackerOutdated(seed *TrackerSeed) *Diagnostic {
	if seed == nil || seed.State() != SeedOutdated {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonOutdated,
		Summary:  "the " + seed.Name + " tracker on this Mac is outdated",
		Detail:   seed.Dir,
		Fix:      installTrackerFix,
	}
}

// TrackerLevel is where a tracker settings file sits. For one prefix, the file at the higher level wins.
type TrackerLevel int

// The levels a tracker settings file can sit at, lowest first.
const (
	// TrackerOnMac starts at one, so a file built with no level is at none.
	TrackerOnMac TrackerLevel = iota + 1
	TrackerInRoot
	TrackerInApp
)

// TrackerFile is one tracker settings file: .ng/trackers/<tracker>/<name>.toml in a repo, or <tracker>/<name>.toml on this Mac.
type TrackerFile struct {
	// Tracker is the folder it is in, which names the tracker whose script reads it.
	Tracker string
	// Repo is the repo it is in, and is the zero Repo on this Mac.
	Repo Repo
	// Path is where it is: from the repo's root, or on this Mac.
	Path string
	// App is the folder, ending in a slash, of the app whose .ng holds a file at TrackerInApp.
	App   string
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
	return f.Repo.FileWhere(f.Path)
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

// TrackerOf reads the tracker and the settings file's name from where a settings file sits in a trackers folder, <tracker>/<name>.toml.
// It reports false for anything else, and for a folder or a name ng cannot use.
func TrackerOf(inTrackers string) (tracker string, ok bool) {
	tracker, base, ok := strings.Cut(inTrackers, "/")
	name, isTOML := strings.CutSuffix(base, trackerExt)
	return tracker, ok && isTOML && IsTrackerName(tracker) && IsTrackerName(name)
}

// TrackerFilesIn picks the tracker settings files out of files read from repo. Their prefixes are not read yet.
func TrackerFilesIn(repo Repo, files []RepoFile) []TrackerFile {
	var found []TrackerFile
	for _, file := range files {
		app, inTrackers, ok := inNgFolder(file.Path, repoTrackersDir)
		if !ok {
			continue
		}
		tracker, ok := TrackerOf(inTrackers)
		if !ok {
			continue
		}
		level := TrackerInRoot
		if app != "" {
			level = TrackerInApp
		}
		found = append(found, TrackerFile{Tracker: tracker, Repo: repo, Path: file.Path, App: app, Level: level, Settings: file.Data})
	}
	return found
}

// TrackerIndex is which file defines each prefix, and each prefix ng refuses because two files define it.
type TrackerIndex struct {
	Winners map[string]TrackerFile
	Clashes map[string]Diagnostic
}

// IndexTrackers decides which file defines each prefix. A file in a repo beats one on this Mac, and in one repo an app's file beats the root's.
// A prefix two repos define, or two files at the winning level, is a clash, whose diagnostic names both files.
func IndexTrackers(files []TrackerFile) TrackerIndex {
	byPrefix := map[string][]TrackerFile{}
	for _, file := range files {
		byPrefix[file.Prefix] = append(byPrefix[file.Prefix], file)
	}
	index := TrackerIndex{Winners: map[string]TrackerFile{}, Clashes: map[string]Diagnostic{}}
	for prefix, defining := range byPrefix {
		if a, b, clash := firstClash(defining); clash {
			index.Clashes[prefix] = prefixClash(prefix, a, b)
			continue
		}
		index.Winners[prefix] = slices.MaxFunc(defining, func(a, b TrackerFile) int { return int(a.Level - b.Level) })
	}
	return index
}

// firstClash finds two files of one prefix that ng cannot choose between, in the order of their names, so the same two are named every run.
func firstClash(defining []TrackerFile) (a, b TrackerFile, clash bool) {
	defining = slices.Clone(defining)
	slices.SortFunc(defining, func(a, b TrackerFile) int { return strings.Compare(a.Where(), b.Where()) })
	top := slices.MaxFunc(defining, func(a, b TrackerFile) int { return int(a.Level - b.Level) }).Level
	for i, file := range defining {
		for _, other := range defining[:i] {
			inTwoRepos := file.Level != TrackerOnMac && other.Level != TrackerOnMac && !file.Repo.Is(other.Repo)
			if inTwoRepos || (file.Level == top && other.Level == top) {
				return other, file, true
			}
		}
	}
	return TrackerFile{}, TrackerFile{}, false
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

// UnknownTarget refuses a target in a ticket's shape while the tracker files of repo could not be read:
// it may be that repo's ticket, and a repo's file beats this Mac's. why says what stopped the read, and fix what mends it.
func UnknownTarget(target string, repo Repo, why, fix string) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonCheckFailed,
		Summary:  "ng cannot tell whether " + target + " is a ticket, since the tracker files of " + Printable(repo.Name) + " could not be read",
		Detail:   Printable(why),
		Fix:      fix,
	}
}

// TicketOn is a ticket, and the settings file of the tracker it is on.
type TicketOn struct {
	Ticket  Ticket
	Tracker TrackerFile
}

// TicketOf reads target as a ticket of a prefix a tracker file defines, and is nil for a name.
// A prefix two files define is refused, since ng cannot know which tracker the ticket is on.
func (i TrackerIndex) TicketOf(target string) (*TicketOn, *Diagnostic) {
	ticket, ok := ParseTicket(target)
	if !ok {
		return nil, nil
	}
	if clash, clashes := i.Clashes[ticket.Prefix]; clashes {
		return nil, &clash
	}
	file, defined := i.Winners[ticket.Prefix]
	if !defined {
		return nil, nil
	}
	return &TicketOn{Ticket: ticket, Tracker: file}, nil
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

// mostTitle is the most characters of a ticket's title an agent keeps, well over what fits a pull request's title.
const mostTitle = 100

// safeTitle is a ticket's title as an agent keeps and the screen draws it: printable, on one line, and cut to mostTitle characters.
func safeTitle(title string) string {
	return CutLine(title, mostTitle)
}

// CutLine is text printable and on one line, its runs of spaces made one, and cut to most characters with an ellipsis.
func CutLine(text string, most int) string {
	return cutTo(strings.Join(strings.Fields(Printable(text)), " "), most)
}

func cutTo(text string, most int) string {
	runes := []rune(text)
	if len(runes) <= most {
		return text
	}
	return strings.TrimRight(string(runes[:most-1]), " ") + "…"
}

// TicketDetails is what a tracker's script says of a ticket.
type TicketDetails struct {
	Title string
	Body  string
	// Repo is the repo the ticket's code is in.
	Repo Repo
	// Closing is the text that closes the ticket when it is in a merged pull request's body, and is empty for a tracker that needs none.
	Closing string
}

// ticketReply takes a branch only so a script written before agents started on the default branch is not refused for printing one.
type ticketReply struct {
	Title   *string         `json:"title"`
	Body    *string         `json:"body"`
	Repo    *string         `json:"repo"`
	Branch  json.RawMessage `json:"branch"`
	Closing *string         `json:"closing"`
}

// ParseTicketReply reads what a tracker's script prints for get: one JSON object holding title, body, repo and closing, and nothing else but a branch, which it ignores.
// The repo is checked, since it becomes an argument. An error completes "the reply".
func ParseTicketReply(reply []byte) (TicketDetails, error) {
	var got ticketReply
	if err := decodeReply(reply, &got); err != nil {
		return TicketDetails{}, err
	}
	fields := []struct {
		key   string
		value *string
	}{{"title", got.Title}, {"body", got.Body}, {"repo", got.Repo}, {"closing", got.Closing}}
	for _, field := range fields {
		if field.value == nil {
			return TicketDetails{}, fmt.Errorf("has no %s", field.key)
		}
	}
	if strings.TrimSpace(*got.Title) == "" {
		return TicketDetails{}, errors.New("has an empty title")
	}
	repo, err := ParseRepo(*got.Repo)
	if err != nil {
		return TicketDetails{}, fmt.Errorf("has a repo that %w", err)
	}
	// The text comes from whoever wrote the ticket, and must not drive the terminal it is shown on.
	return TicketDetails{
		Title: Printable(*got.Title), Body: Printable(*got.Body), Repo: repo, Closing: Printable(*got.Closing),
	}, nil
}
