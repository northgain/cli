package ng

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// MostOpenRequests is how many requests of one orchestrator may wait for an answer at once.
	MostOpenRequests = 32
	// mostOpenReads is how many requests that only read one orchestrator may have waiting, beside MostOpenRequests, so reads never keep it from stopping a worker.
	mostOpenReads = 8
	// mostInstruction is how many bytes a first instruction may take. A request keeps it as JSON, where escaping can make it six times as long.
	mostInstruction = 8 << 10
	// mostRequestRepos is how many repos a request may name.
	mostRequestRepos = 50
	// mostRepoName is how many bytes the name of a repo in a request may take.
	mostRepoName = 200
	// UntakenFor is how long a request waits for an ng run to take it before the hub withdraws it.
	UntakenFor = 90 * time.Second
	// AnswerKeptFor is how long an answer that no call heard is given to the same call made again.
	AnswerKeptFor = 2 * time.Minute
)

// RequestAction is what an orchestrator asks ng to do to one of its workers.
type RequestAction string

// The actions an orchestrator can request.
const (
	RequestStart   RequestAction = "start"
	RequestStop    RequestAction = "stop"
	RequestRestart RequestAction = "restart"
	RequestRemove  RequestAction = "remove"
)

// The reads an orchestrator can request. They change nothing, so each is carried out beside whatever else is asked of its worker.
const (
	// RequestWorkers reads how all its workers are doing.
	RequestWorkers RequestAction = "workers"
	RequestLogs    RequestAction = "logs"
	RequestDiff    RequestAction = "diff"
	// RequestChildren reads what is under the orchestrator's own ticket.
	RequestChildren RequestAction = "children"
)

// Known reports whether the action is one an orchestrator may request.
func (a RequestAction) Known() bool {
	switch a {
	case RequestStart, RequestStop, RequestRestart, RequestRemove:
		return true
	}
	return a.Reads()
}

// Reads reports whether the action only reads, so it waits for no other request and can be done twice.
func (a RequestAction) Reads() bool {
	switch a {
	case RequestWorkers, RequestLogs, RequestDiff, RequestChildren:
		return true
	}
	return false
}

// AboutAsker reports whether the action is about the orchestrator that asks, and not one of its workers.
func (a RequestAction) AboutAsker() bool {
	return a == RequestWorkers || a == RequestChildren
}

// MostOpen is how many requests like this one, a read or not, one orchestrator may have waiting.
func (a RequestAction) MostOpen() int {
	if a.Reads() {
		return mostOpenReads
	}
	return MostOpenRequests
}

// RequestState is how far a request got.
type RequestState string

// The states of a request. Only a waiting one is withdrawn, and only a taken one is carried out and answered.
const (
	RequestWaiting   RequestState = "waiting"
	RequestTaken     RequestState = "taken"
	RequestAnswered  RequestState = "answered"
	RequestWithdrawn RequestState = "withdrawn"
)

// HubRequest is what an orchestrator asked ng to do, and ng's answer.
// Its JSON is what the hidden ng hub request take prints for the ng on the Mac.
type HubRequest struct {
	// Key names the request for good. It is random, and labels the worker the request makes.
	Key          string `json:"key"`
	Orchestrator string `json:"orchestrator"`
	// OrchestratorToken is the hash of the token it was asked with, so an orchestrator made again under the same name does not inherit it.
	OrchestratorToken TokenHash `json:"orchestrator_token"`
	// Worker is the agent the request is about.
	Worker string        `json:"worker"`
	Action RequestAction `json:"action"`
	// Details is a start's StartDetails, a removal's RemoveDetails or a log's LogDetails as JSON, and empty for any other action.
	Details string `json:"details,omitempty"`
	// UserAgreed means the orchestrator says the user agreed to start a worker they had stopped.
	UserAgreed bool `json:"user_agreed,omitempty"`
	// MadeAt is when it was last asked for, since the same call made again joins it.
	MadeAt time.Time `json:"made_at"`
	// AskedAt is when it was first asked for, which the same call made again does not move: it is no new agreement of the user's.
	AskedAt time.Time    `json:"asked_at"`
	State   RequestState `json:"state"`
	// Begun means ng began to carry it out.
	Begun bool `json:"begun,omitempty"`
	// Approval is whether the user was asked about it, and said yes.
	Approval ApprovalState `json:"approval,omitempty"`
	// Answer is a RequestAnswer as JSON.
	Answer string `json:"answer,omitempty"`
}

// HubWork is what the hub holds that an ng on the Mac acts on or shows: the agents with messages they have not read, the messages neither closed nor reported, the key of each request it has not answered, oldest first, and whose each worker is.
// Its JSON is what the hidden ng hub watch prints for the ng on the Mac.
type HubWork struct {
	Pending  []PendingMessages `json:"pending"`
	Unclosed []UnclosedMessage `json:"unclosed"`
	Requests []string          `json:"requests"`
	// Workers is each worker that has an orchestrator.
	Workers []HubWorker `json:"workers"`
	// Approvals is each of the requests that waits for the user's yes, oldest first.
	Approvals []Approval `json:"approvals"`
}

var requestKeyPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// IsRequestKey reports whether key has the shape of a request's key, which becomes an argument and a label.
func IsRequestKey(key string) bool {
	return requestKeyPattern.MatchString(key)
}

// Check refuses a request whose parts ng cannot use, since what comes out of the hub's container is checked again on the Mac.
func (r HubRequest) Check() error {
	switch {
	case !IsRequestKey(r.Key):
		return errors.New("the request has no key ng can use")
	case !IsAgentTarget(r.Orchestrator) || !IsAgentTarget(r.Worker):
		return errors.New("the request names an agent ng cannot use")
	case !r.Action.Known():
		return errors.New("the request asks for an action ng does not know")
	}
	return nil
}

// StartDetails is what a start request may choose, as the screen's new-agent form does, and the worker's first instruction.
type StartDetails struct {
	Harness string `json:"harness,omitempty"`
	Model   string `json:"model,omitempty"`
	// Repos is nil to leave them to default_repos, and empty for none. AllRepos means every listed repo, and then Repos is nil.
	Repos       *[]string `json:"repos,omitempty"`
	AllRepos    bool      `json:"all_repos,omitempty"`
	Main        string    `json:"main,omitempty"`
	Instruction string    `json:"instruction,omitempty"`
}

// Check refuses a worker's name or a choice that ng cannot use, as if a stranger typed it.
func (d StartDetails) Check(worker string) *Diagnostic {
	if refused := (StartRequest{Target: worker, Kind: WorkerKind, Model: d.Model}).Check(); refused != nil {
		return refused
	}
	var repos []string
	if d.Repos != nil {
		repos = *d.Repos
	}
	refused := Diagnostic{Severity: SeverityError, Reason: ReasonUnusable}
	switch {
	case d.Harness != "" && !IsHarnessID(d.Harness):
		refused.Summary = "The harness's name cannot be used"
	case d.AllRepos && d.Repos != nil:
		refused.Summary = "A request names repos or asks for all of them, not both"
	case len(repos) > mostRequestRepos:
		refused.Summary = "A request names at most " + strconv.Itoa(mostRequestRepos) + " repos"
	case slices.ContainsFunc(append(slices.Clone(repos), d.Main), unusableRepoName):
		refused.Summary, refused.Detail = "A repo's name cannot be used", "a repo is named as in northgain/cli"
	case len(d.Instruction) > mostInstruction:
		refused.Summary = "The first instruction is too long"
		refused.Detail = "it takes at most " + strconv.Itoa(mostInstruction) + " bytes"
		refused.Fix = "put the detail in the ticket, or send it with ng_message once the worker runs"
	case HasNUL(d.Instruction):
		refused.Summary = "The first instruction holds a character ng cannot pass on"
	default:
		return nil
	}
	return &refused
}

func unusableRepoName(name string) bool {
	return len(name) > mostRepoName || strings.HasPrefix(name, "-") || strings.ContainsFunc(name, actsOnTerminal)
}

// Encode is the details as a request keeps them.
func (d StartDetails) Encode() string {
	return encoded(d)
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
	if discard == "" || shortIDPattern.MatchString(discard) {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError, Reason: ReasonUnusable, Summary: "discard is not an ID that ng gave",
		Fix: "call ng_request_remove without it first, and take the ID from its answer",
	}
}

// StartRequest is the start the request asks for, always of a worker, or why ng cannot use its choices. A restart has none.
func (r HubRequest) StartRequest() (StartRequest, *Diagnostic) {
	var details StartDetails
	if r.Action == RequestStart {
		if err := decodeReply([]byte(r.Details), &details); err != nil {
			return StartRequest{}, unreadableChoices()
		}
	}
	if refused := details.Check(r.Worker); refused != nil {
		return StartRequest{}, refused
	}
	asked := StartRequest{
		Target: r.Worker, Kind: WorkerKind, Harness: details.Harness, Model: details.Model, Main: details.Main, For: &r, Instruction: details.Instruction,
	}
	switch {
	case details.AllRepos:
		asked.Repos.Pick = ReposAll
	case details.Repos == nil:
	case len(*details.Repos) == 0:
		asked.Repos.Pick = ReposNone
	default:
		asked.Repos = RepoChoice{Pick: ReposNamed, Names: *details.Repos}
	}
	return asked, nil
}

func unreadableChoices() *Diagnostic {
	return &Diagnostic{Severity: SeverityError, Reason: ReasonUnusable, Summary: "ng cannot read the request's choices"}
}

// WorkerRun is how a request finds its worker as it is begun: when its container last started, zero for one that never did, and whether it runs.
type WorkerRun struct {
	Started time.Time
	Running bool
}

// RequestStanding is what the hub says of a request just before it is carried out, and of when it was first begun.
// Its JSON is what the hidden ng hub request begin prints for the ng on the Mac.
type RequestStanding struct {
	// LastRun is when the worker's container had last started as the request was first begun, and zero when it never had or there was none.
	LastRun time.Time `json:"last_run,omitzero"`
	// WasRunning means the worker ran as the request was first begun.
	WasRunning bool `json:"was_running,omitempty"`
	// Stands means the orchestrator that asked is still known, by the token it asked with.
	Stands bool `json:"stands"`
	// Owner is the worker's orchestrator, and WorkerToken the hash of the worker's own token, as the hub knows them.
	Owner       string    `json:"owner,omitempty"`
	WorkerToken TokenHash `json:"worker_token"`
	// Expired means it was never begun, and was last asked for, or said yes to, longer ago than a harness waits, or than the user has to say yes.
	Expired bool `json:"expired,omitempty"`
	// NeedsYes means the user has to say yes and did not yet, so it may not be carried out.
	NeedsYes bool `json:"needs_yes,omitempty"`
	// Shown is the ApprovalDetails the user said yes to, as JSON, and is empty when they said yes to nothing.
	Shown string `json:"shown,omitempty"`
	// Closed means it has its answer already, such as the refusal the hub gives it when the user moves its worker. Nothing else is then known.
	Closed bool `json:"closed,omitempty"`
}

// askerGone is false for a closed request, whose orchestrator no one looked for.
func (s RequestStanding) askerGone() bool { return !s.Closed && !s.Stands }

// Refused says why request may not be carried out on the worker found, and is nil when it may.
func (s RequestStanding) Refused(request HubRequest, found Agent, exists bool) *Diagnostic {
	refused := Diagnostic{Severity: SeverityError, Reason: ReasonNotFound}
	switch {
	case s.Closed:
		refused.Reason = ReasonUnusable
		refused.Summary = "The request was closed already, so ng did nothing more"
	case s.askerGone():
		return orchestratorGone(request)
	case s.Expired:
		refused.Reason = ReasonUnusable
		refused.Summary = "The request waited too long, so ng did nothing"
		refused.Fix = "ask again"
		if s.NeedsYes {
			refused.Summary = "The user did not answer in " + strconv.Itoa(int(UserAnswersWithin.Hours())) + " hours, so ng did nothing"
			refused.Fix = "ask again if it is still wanted"
		}
	case request.Action.AboutAsker(), !exists && request.Action == RequestStart, exists && s.owns(request, found):
		return nil
	case !exists && request.Action == RequestRemove && (s.Owner == request.Orchestrator || !s.LastRun.IsZero()):
		// It is gone already, perhaps by this very request before an ng run that ended could say so.
		return nil
	case request.Action == RequestStart:
		refused.Reason = ReasonAlreadyExists
		refused.Summary = "An agent named " + request.Worker + " exists, and it is not your worker"
		refused.Fix = "pick another name, or ask the user"
	default:
		return NotYourWorker(request.Worker)
	}
	return &refused
}

func orchestratorGone(request HubRequest) *Diagnostic {
	return &Diagnostic{Severity: SeverityError, Reason: ReasonNotFound, Summary: "The orchestrator " + request.Orchestrator + " that asked is gone"}
}

// OwnTicket is the ticket that who asked was started on, as found, the agent of its name, says by its container, or why it has none.
// It compares tokens, so an agent made again under the orchestrator's name is not taken for it.
func (r HubRequest) OwnTicket(found Agent) (Ticket, *Diagnostic) {
	if !found.HasHubToken() || found.HubToken != r.OrchestratorToken {
		return Ticket{}, orchestratorGone(r)
	}
	ticket, on := found.Ticket()
	if !on {
		return Ticket{}, &Diagnostic{
			Severity: SeverityError, Reason: ReasonNotFound, Summary: "You were started on a name, so you have no ticket and no children to list",
			Fix: "ng_workers lists your workers, and the user can tell you which tickets the work has",
		}
	}
	return ticket, nil
}

// refusedEnd is Refused for a stop or a removal, which also never ends a run the request was not about.
func (s RequestStanding) refusedEnd(request HubRequest, found Agent, container AgentContainer) *Diagnostic {
	if refused := s.Refused(request, found, container.State != ContainerMissing); refused != nil {
		return refused
	}
	if container.State == ContainerRunning && s.ranSince(container.Started) {
		return changedSince(found, "was started again since you asked, so ng left it running")
	}
	return nil
}

// NotYourWorker refuses a stop, a restart, a removal or a read of an agent that is not the caller's worker, in the same words whether there is one or not.
func NotYourWorker(name string) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  "You have no worker named " + name,
		Fix:      "ng_siblings lists your workers",
	}
}

// WorkerRemoved closes a request that waited for the user when its worker was removed, so their yes never falls on another made under the name.
func WorkerRemoved(name string) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotFound,
		Summary:  "Worker " + name + " was removed meanwhile, so nothing was done",
		Fix:      "ng_siblings lists your workers",
	}
}

// Untaken is why nothing was done for a request that no ng run took.
func Untaken() Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotRunning,
		Summary:  "No ng run took the request in " + strconv.Itoa(int(UntakenFor.Seconds())) + " seconds, so nothing was done",
		Detail:   "ng run is the part of ng on the user's Mac that carries requests out.",
		Fix:      "ask the user to run ng setup, which keeps ng run going, then ask again",
	}
}

// AnsweredBefore warns of an answer that came before the call that now gets it, since the worker can have changed in between.
func AnsweredBefore(worker string) Diagnostic {
	return Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonAlreadyExists,
		Summary:  "This answers the same call you made a moment ago, which ended before the answer came, and " + worker + " may have changed since",
		Fix:      "make the call again if it is not as you want it",
	}
}

// RequestFailed is all the orchestrator is told of a failure whose cause is on the user's Mac, which an agent is not shown.
func RequestFailed(request HubRequest) Diagnostic {
	failed := string(request.Action) + " " + request.Worker
	switch {
	case request.Action == RequestWorkers:
		failed = "read your workers"
	case request.Action == RequestChildren:
		failed = "read the children of your ticket"
	case request.Action.Reads():
		failed = "read " + request.Worker
	}
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotRunning,
		Summary:  "ng could not " + failed + ", for a reason on the user's Mac",
		Fix:      "ask again, and if it fails again tell the user that the log of ng run says why",
	}
}

// ReadProblem is what the orchestrator is told of a problem that a read of its worker met. What was found on the user's Mac, and a command only the user has, are left out.
func ReadProblem(problem Diagnostic) Diagnostic {
	told := Diagnostic{Severity: problem.Severity, Reason: problem.Reason, Summary: problem.Summary}
	switch problem.Reason {
	case ReasonNotFound:
		// It is worded for the orchestrator already.
		return problem
	case ReasonNotRunning:
	case ReasonTooLarge:
		told.Fix = "start it with ng_request_start, then ask again"
	case ReasonOutdated:
		told.Fix = "tell the user, and do not remove the worker to read it: one made again loses its conversation"
	case ReasonCheckFailed, ReasonListFailed, ReasonAlreadyExists:
		told.Fix = "tell the user that the log of ng run says why"
	default:
		told.Fix = "ask again later, and tell the user if it still cannot be read"
	}
	return told
}

// owns compares tokens, so an agent the user made again under the name of a worker is not taken for it.
func (s RequestStanding) owns(request HubRequest, found Agent) bool {
	// The worker this very request made is its orchestrator's before the hub is told so, whatever the hub remembers of one removed before it.
	if found.Request == request.Key && (s.Owner == "" || s.WorkerToken != found.HubToken) {
		return true
	}
	return s.links(request, found)
}

// leftUnrun reports whether the container found is one this request made and never ran, so no one else will remove it when the request is refused.
func (r HubRequest) leftUnrun(found Agent, lastRun time.Time) bool {
	return found.Request == r.Key && lastRun.IsZero()
}

// links reports whether the hub knows this very container as the worker of who asked. A new one's token is never the one the hub knows.
func (s RequestStanding) links(request HubRequest, worker Agent) bool {
	return s.Owner == request.Orchestrator && worker.HasHubToken() && worker.HubToken == s.WorkerToken
}

// ranSince reports whether the worker's container started after the request was first begun, for this request or for someone else, given when it last started.
func (s RequestStanding) ranSince(lastRun time.Time) bool {
	return !s.LastRun.Equal(lastRun)
}

// LinkAnswer is the JSON that the hidden ng hub request link prints. A hub that refuses the link is an answer, not a failure.
type LinkAnswer struct {
	Linked bool `json:"linked"`
}

// EncodeRun is when a container last started as text that keeps every digit Docker gave, since it is compared. One that never did is empty.
func EncodeRun(lastRun time.Time) string {
	if lastRun.IsZero() {
		return ""
	}
	return lastRun.UTC().Format(time.RFC3339Nano)
}

// ParseRun reads what EncodeRun writes.
func ParseRun(text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, text) //nolint:wrapcheck // each caller says whose it was reading
}

// RequestAnswer is what ng tells the orchestrator that asked.
type RequestAnswer struct {
	// Said is what happened, in a sentence, and is empty when Problems say why nothing did.
	Said string `json:"said,omitempty"`
	// Lost is what a removal threw away, or would have.
	Lost *Lost `json:"lost,omitempty"`
	// Team, Log, Changes and Children are what a read found, and nil when Problems say why it could not.
	Team     *TeamShown     `json:"team,omitempty"`
	Log      *LogPage       `json:"log,omitempty"`
	Changes  *WorkerChanges `json:"changes,omitempty"`
	Children *ChildrenShown `json:"children,omitempty"`
	Problems []Diagnostic   `json:"problems,omitempty"`
}

// Each part of an answer is cut to so many characters, far more than ng's own words take.
const (
	mostAnswerLine     = 300
	mostAnswerDetail   = 4000
	mostAnswerProblems = 10
)

// Encode is the answer as JSON that the hub keeps whole: each part is cut, and the last problems are left out until the rest fits.
// Errors go before warnings, so one that failed is never left out and the answer never reads as done.
func (a RequestAnswer) Encode() string {
	// A page of a log was cut when it was made, as it says where the next begins.
	bounded := RequestAnswer{Said: CutLine(a.Said, mostAnswerLine), Log: a.Log}
	isError := func(d Diagnostic) bool { return d.Severity == SeverityError }
	problems := slices.Concat(slices.DeleteFunc(slices.Clone(a.Problems), func(d Diagnostic) bool { return !isError(d) }), slices.DeleteFunc(slices.Clone(a.Problems), isError))
	for _, problem := range problems[:min(len(problems), mostAnswerProblems)] {
		problem.Summary, problem.Fix = CutLine(problem.Summary, mostAnswerLine), CutLine(problem.Fix, mostAnswerLine)
		problem.Detail = cutTo(Printable(problem.Detail), mostAnswerDetail)
		bounded.Problems = append(bounded.Problems, problem)
	}
	if a.Lost != nil {
		lost := a.Lost.short()
		bounded.Lost = &lost
	}
	if a.Team != nil {
		team := a.Team.short()
		bounded.Team = &team
	}
	if a.Changes != nil {
		changes := a.Changes.short()
		bounded.Changes = &changes
	}
	if a.Children != nil {
		children := a.Children.short()
		bounded.Children = &children
	}
	text := encoded(bounded)
	for len(text) > MostHubText && len(bounded.Problems) > 0 {
		bounded.Problems = bounded.Problems[:len(bounded.Problems)-1]
		text = encoded(bounded)
	}
	return text
}

// ParseRequestAnswer reads what Encode writes.
func ParseRequestAnswer(text string) (RequestAnswer, error) {
	var answer RequestAnswer
	if err := decodeReply([]byte(text), &answer); err != nil {
		return RequestAnswer{}, fmt.Errorf("the answer %w", err)
	}
	return answer, nil
}

// encoded is value, which holds only text, numbers and lists of them, as JSON on one line.
func encoded(value any) string {
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		panic(fmt.Sprintf("ng: encode %T: %v", value, err))
	}
	return strings.TrimSpace(text.String())
}

//go:embed instruction.md
var instructionHeading string

// WithInstruction is a filled prompt with its orchestrator's first instruction after it, as it was given.
func WithInstruction(prompt, instruction string) string {
	return strings.TrimRight(prompt, "\n") + instructionHeading + instruction + "\n"
}
