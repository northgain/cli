package ng

import (
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// UserAnswersWithin is how long a request waits for the user's yes, from when it was last asked for, before it is closed with nothing done.
const UserAnswersWithin = 24 * time.Hour

// OldestAnswerable is when a request was last asked for, at the earliest, for the user to still answer it at that time.
func OldestAnswerable(at time.Time) time.Time { return at.Add(-UserAnswersWithin) }

// Answerable reports whether the user may still answer the request at that time.
func (a Approval) Answerable(at time.Time) bool { return !a.MadeAt.Before(OldestAnswerable(at)) }

// ApprovalState is whether a request was shown to the user for their yes, and has it. It is empty for one the user was not asked about.
type ApprovalState string

// The states of a request the user is asked about. One they say no to is answered.
const (
	ApprovalWaiting ApprovalState = "waiting"
	ApprovalGiven   ApprovalState = "given"
)

// Approval is a request that waits for the user's yes, and what ng found it would do.
// Its JSON is what the hidden ng hub watch and ng hub request waiting print for the ng on the Mac.
type Approval struct {
	HubRequest
	// Shown is the ApprovalDetails as JSON.
	Shown string `json:"shown"`
}

// ApprovalDetails is what ng found a request would do, for the user to read before they say yes.
type ApprovalDetails struct {
	// New means a start makes the worker, which then runs on Harness and Model and clones Repos, and starts in Main when that is not empty.
	New     bool     `json:"new,omitempty"`
	Harness string   `json:"harness,omitempty"`
	Model   string   `json:"model,omitempty"`
	Repos   []string `json:"repos,omitempty"`
	Main    string   `json:"main,omitempty"`
	// Afresh means a start begins a conversation, since there is none to go on with.
	Afresh bool `json:"afresh,omitempty"`
	// Token is the worker's own, so a yes never holds for another made under its name. It is zero for a new worker.
	Token TokenHash `json:"token,omitzero"`
	// LastRun is when the worker's container last started, as the user was asked.
	LastRun time.Time `json:"last_run,omitzero"`
	// Title is the title of the worker's ticket, and is empty for a worker on a name.
	Title string `json:"title,omitempty"`
	// Running means the worker ran as the user was asked.
	Running bool `json:"running,omitempty"`
	// Lost is the work a removal throws away, and is nil when there is none.
	Lost *Lost `json:"lost,omitempty"`
}

// Encode is the details as the hub keeps them.
func (d ApprovalDetails) Encode() string {
	if d.Lost != nil {
		lost := d.Lost.short()
		d.Lost = &lost
	}
	return encoded(d)
}

func parseApprovalDetails(shown string) (ApprovalDetails, error) {
	var details ApprovalDetails
	if err := decodeReply([]byte(shown), &details); err != nil {
		return ApprovalDetails{}, fmt.Errorf("what the request would do %w", err)
	}
	return details, nil
}

// CheckApprovalDetails refuses text that is not what Encode writes.
func CheckApprovalDetails(shown string) error {
	_, err := parseApprovalDetails(shown)
	return err
}

// Check refuses an approval ng cannot show, since what comes out of the hub's container is checked again on the Mac.
func (a Approval) Check() error {
	if err := a.HubRequest.Check(); err != nil {
		return err
	}
	return CheckApprovalDetails(a.Shown)
}

// DecideAnswer is the JSON that the hidden ng hub request decide prints. A request that does not wait any more is an answer, not a failure.
type DecideAnswer struct {
	Decided bool `json:"decided"`
}

// shortRequestKey is how many digits of a request's key name it to the user.
const shortRequestKey = 8

// ID names the request to the user.
func (r HubRequest) ID() string { return r.Key[:min(len(r.Key), shortRequestKey)] }

// IsID reports whether id, as the user gave it, names the request: its ID, or its whole key.
func (r HubRequest) IsID(id string) bool { return id == r.ID() || id == r.Key }

// Asked is what the request asks for, as a phrase: start worker api-42.
func (r HubRequest) Asked() string {
	return string(r.Action) + " " + Agent{Kind: WorkerKind, Target: r.Worker}.Named()
}

// ApprovalView is an approval as the user reads it: its parts read, printable and on one line each.
type ApprovalView struct {
	ApprovalDetails
	// Instruction is a start's first instruction, whole, in the orchestrator's words.
	Instruction string
}

// View reads what the user is shown.
func (a Approval) View() ApprovalView {
	details, err := parseApprovalDetails(a.Shown)
	if err != nil {
		// Check refuses one that cannot be read, where it came from the hub.
		return ApprovalView{}
	}
	for _, text := range []*string{&details.Harness, &details.Model, &details.Main, &details.Title} {
		*text = CutLine(showHidden(*text), mostRepoName)
	}
	for i, repo := range details.Repos {
		details.Repos[i] = CutLine(repo, mostRepoName)
	}
	if details.Lost != nil {
		for i, repo := range details.Lost.Repos {
			repo.Repo, repo.Unread = CutLine(repo.Repo, mostRepoName), CutLine(repo.Unread, mostAnswerLine)
			details.Lost.Repos[i] = repo.Redacted(nil)
		}
	}
	view := ApprovalView{ApprovalDetails: details}
	if start, refused := a.StartRequest(); refused == nil {
		view.Instruction = strings.TrimSpace(showHidden(start.Instruction))
	}
	return view
}

// showHidden spells out each character that a terminal obeys or draws as nothing, so an instruction never holds more than the user reads.
func showHidden(text string) string {
	var shown strings.Builder
	var before rune
	for _, r := range text {
		if r != '\n' && r != '\t' && isHidden(r) && !inEmoji(r, before) {
			fmt.Fprintf(&shown, "[%U]", r)
			before = 0
			continue
		}
		shown.WriteRune(r)
		before = r
	}
	return shown.String()
}

func isHidden(r rune) bool {
	return actsOnTerminal(r) || unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
}

// inEmoji reports whether r colours the emoji before it or joins it to the next, which shows.
func inEmoji(r, before rune) bool {
	const colours, joins = '\ufe0f', '\u200d'
	emoji := unicode.In(before, unicode.So, unicode.Sk)
	return r == colours && emoji || r == joins && (emoji || before == colours)
}

// Warning is what the user reads before they say yes, asked at now. It names at most room lines of lost work, and at most words characters of a first instruction.
func (a Approval) Warning(now time.Time, room, words int) Warning {
	view := a.View()
	lines := []string{"Orchestrator " + a.Orchestrator + " asked for it " + ago(now.Sub(a.AskedAt)) + "."}
	switch a.Action {
	case RequestStart:
		lines = append(lines, a.startLines(view, words)...)
	case RequestStop:
		lines = append(lines, "The worker keeps its conversation and its work.")
	case RequestRestart:
		lines = append(lines, restartLine(view))
	case RequestRemove:
		if view.Running {
			lines = append(lines, "The worker is still running.")
		}
		var lost Lost
		if view.Lost != nil {
			lost = *view.Lost
		}
		lines = append(lines, lost.warning(len(view.Repos) > 0, room)...)
	}
	return Warning{Lines: lines, Question: "Let it " + a.Asked() + "?"}
}

func restartLine(view ApprovalView) string {
	line := "The worker is stopped already, and "
	if view.Running {
		line = "The worker is stopped in what it does, then "
	}
	if view.Afresh {
		return line + "starts on its work from the beginning, since it has no conversation yet."
	}
	return line + "goes on with its conversation."
}

func (a Approval) startLines(view ApprovalView, words int) []string {
	var lines []string
	if a.UserAgreed {
		lines = append(lines, "It says you agreed to let the worker run again after you stopped it.")
	}
	if view.Title != "" {
		lines = append(lines, "The ticket: "+view.Title)
	}
	switch {
	case !view.New && view.Afresh:
		lines = append(lines, "The worker was made before and has no conversation yet, so it starts on its work from the beginning.")
	case !view.New:
		lines = append(lines, "The worker is stopped, and goes on with the conversation it had.")
	default:
		on := "It is a new worker on " + view.Harness
		if view.Model != "" {
			on += " with the model " + view.Model
		}
		lines = append(lines, on+".")
		switch {
		case len(view.Repos) == 0:
			lines = append(lines, "It clones no repo.")
		case view.Main != "" && len(view.Repos) > 1:
			lines = append(lines, "It clones "+InWords(view.Repos)+", and starts in "+view.Main+".")
		default:
			lines = append(lines, "It clones "+InWords(view.Repos)+".")
		}
	}
	if view.Instruction == "" {
		return lines
	}
	lines = append(lines, "Its first instruction, in the orchestrator's words:", "  "+CutLine(view.Instruction, words))
	if count := len([]rune(view.Instruction)); count > words {
		lines = append(lines, "That is the start of "+strconv.Itoa(count)+" characters. ng ls --json gives them all.")
	}
	return lines
}

// Shown is what the user reads of a start asked for by request, as found says the worker stands.
// A worker this very request made is still a new one, so a start carried on after ng run ended is the one they said yes to.
func (p StartPlan) Shown(request HubRequest, found StartSnapshot) ApprovalDetails {
	shown := shownOf(p.Agent, found.Container.Up())
	shown.New = found.Container == ContainerMissing || found.Existing.Request == request.Key
	shown.Afresh = slices.Contains(p.Actions, StartHarness)
	if shown.New {
		// Its token is made by the run that makes it.
		shown.Token = TokenHash{}
	}
	return shown
}

// ShownEnd is what the user reads of a stop or a removal of worker, which throws lost away.
func ShownEnd(worker Agent, running bool, lost Lost) ApprovalDetails {
	shown := shownOf(worker, running)
	if len(lost.Repos) > 0 {
		shown.Lost = &lost
	}
	return shown
}

func shownOf(worker Agent, running bool) ApprovalDetails {
	shown := ApprovalDetails{Token: worker.HubToken, Harness: worker.Harness, Model: worker.Model, Title: worker.TicketTitle, Running: running}
	for _, repo := range worker.Repos {
		shown.Repos = append(shown.Repos, repo.Name)
	}
	if main, has := worker.MainRepo(); has {
		shown.Main = main.Name
	}
	return shown
}

// ChangedSinceYes refuses a request the user said yes to when it would now do something else than what they read.
func (s RequestStanding) ChangedSinceYes(now ApprovalDetails) *Diagnostic {
	if s.Shown == "" {
		return nil
	}
	read, err := parseApprovalDetails(s.Shown)
	// A worker someone started since holds more than the user read of.
	if err == nil && read.LastRun.Equal(s.LastRun) && read.same(now) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError, Reason: ReasonUnusable,
		Summary: "What it would do changed since the user said yes, so ng did nothing",
		Fix:     "ask again, and the user is asked anew",
	}
}

// same leaves out whether the worker runs and whether it starts afresh, which the start of this very request changes, and its title, which the tracker can.
func (d ApprovalDetails) same(other ApprovalDetails) bool {
	lostID := func(l *Lost) string {
		if l == nil {
			return ""
		}
		return l.ID
	}
	return d.New == other.New && d.Token == other.Token && d.Harness == other.Harness && d.Model == other.Model && d.Main == other.Main &&
		slices.Equal(d.Repos, other.Repos) && lostID(d.Lost) == lostID(other.Lost)
}

// ago is how long before now something was, in whole minutes or hours.
func ago(since time.Duration) string {
	switch {
	case since < time.Minute:
		return "just now"
	case since < 2*time.Hour:
		return inMinutes(since) + " ago"
	}
	return strconv.Itoa(int(since.Hours())) + " hours ago"
}

// ApprovalsOf is each request of the orchestrator listed that waits for the user, oldest first. It compares tokens, so one made again under the name has none of them.
func ApprovalsOf(orchestrator Agent, waiting []Approval) []Approval {
	return slices.DeleteFunc(slices.Clone(waiting), func(a Approval) bool {
		return a.Orchestrator != orchestrator.Target || !orchestrator.HasHubToken() || a.OrchestratorToken != orchestrator.HubToken
	})
}

// PickApproval is the request the user means by id, or the only one that waits when id is empty.
// It is nil with why not, and nil with nothing when none waits and none was named.
func PickApproval(id string, waiting []Approval) (*Approval, *Diagnostic) {
	refused := Diagnostic{Severity: SeverityError, Reason: ReasonNotFound, Fix: "ng ls"}
	if id != "" {
		waiting = slices.DeleteFunc(slices.Clone(waiting), func(a Approval) bool { return !a.IsID(id) })
		if len(waiting) == 0 {
			if IsRequestKey(id) {
				id = HubRequest{Key: id}.ID()
			}
			refused.Summary = "No request with the ID " + CutLine(id, shortRequestKey*2) + " waits for you"
			return nil, &refused
		}
	}
	switch len(waiting) {
	case 0:
		return nil, nil
	case 1:
		return &waiting[0], nil
	}
	refused.Reason = ReasonUnusable
	refused.Summary = strconv.Itoa(len(waiting)) + " requests wait for you, so ng answered none of them"
	refused.Fix = "name one by its ID"
	return nil, &refused
}

// ApprovalGone refuses an answer of the user's to a request that was answered or closed since they saw it.
func ApprovalGone(request Approval) Diagnostic {
	return Diagnostic{
		Severity: SeverityError, Reason: ReasonNotFound,
		Summary: "The request to " + request.Asked() + " does not wait for you any more, so ng changed nothing",
		Fix:     "ng ls",
	}
}

// Decided says what the user's answer to the request did, in one sentence.
func (a Approval) Decided(yes bool) string {
	if yes {
		return "You let orchestrator " + a.Orchestrator + " " + a.Asked() + ". ng run carries it out, and tells the orchestrator."
	}
	return "You did not let orchestrator " + a.Orchestrator + " " + a.Asked() + ". ng told the orchestrator."
}

// NoRunForYes warns the user that what they said yes to waits for an ng run, which the yes does not outlast for long.
func NoRunForYes() Diagnostic {
	return Diagnostic{
		Severity: SeverityWarning, Reason: ReasonNotRunning,
		Summary: "ng run is not running, so nothing is done until it is. Your yes holds for " + inMinutes(MostHubCall),
		Fix:     "ng setup",
	}
}

// DecideCancelled says the user's answer was cancelled before ng knew whether the hub kept it.
func (a Approval) DecideCancelled() Diagnostic {
	return cancelled("Your answer to the request to "+a.Asked()+" was cancelled, so it may still wait for you", "ng ls")
}

// AwaitsUser is why a request the user is asked about is not done yet.
func AwaitsUser(request HubRequest) Diagnostic {
	waits := Diagnostic{
		Severity: SeverityError, Reason: ReasonWaitsForUser,
		Summary: "The user has to say yes to it first, and was asked, so nothing is done yet",
		Fix:     "go on with other work: a message from " + HubSender + " in your ng_inbox tells you what came of it",
	}
	if request.Approval == ApprovalGiven {
		waits.Summary = "The user said yes to it, and ng is doing it"
	}
	return waits
}

// Declined is the answer to a request the user said no to.
func Declined() RequestAnswer {
	return RequestAnswer{Problems: []Diagnostic{{
		Severity: SeverityError, Reason: ReasonDeclined, Summary: "The user said no, so nothing was done",
		Fix: "do not ask for the same again unless the user tells you to, or something changed",
	}}}
}

//go:embed request_closed.txt
var requestClosedText string

// Closed tells the orchestrator what came of a request the user was asked about. Only ng's own words are in it: a Detail may hold what a worker's sandbox showed.
func (r HubRequest) Closed(answer RequestAnswer) (HubNote, error) {
	var said []string
	if answer.Said != "" {
		said = append(said, answer.Said)
	}
	for _, problem := range answer.Problems {
		if answer.Lost != nil && problem.Severity == SeverityError {
			problem.Fix = "make the same call again to be told what it would throw away"
		}
		said = append(said, problem.Summary+".")
		if problem.Fix != "" {
			said = append(said, "What to do: "+problem.Fix+".")
		}
	}
	text, err := fill("request_closed.txt", requestClosedText, map[string]any{"Approved": r.Approval == ApprovalGiven, "Asked": r.Asked(), "Said": said}, nil)
	if err != nil {
		return HubNote{}, fmt.Errorf("say what came of a request: %w", err)
	}
	return HubNote{To: r.Orchestrator, Text: strings.TrimSpace(text)}, nil
}
