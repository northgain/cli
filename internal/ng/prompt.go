package ng

import (
	"fmt"
	"reflect"
	"strings"
)

// PromptName is the file in a kind's folder that holds its prompt.
const PromptName = "prompt.md"

// repoKindsDir holds one folder for each kind in a repo's .ng, in its root and in each app's.
const repoKindsDir = ".ng/agents"

// KindPrompt is the text of a kind's prompt, and where it came from, named for the user.
type KindPrompt struct {
	Text  string
	Where string
}

// BuiltInPrompt is the prompt of kind built into ng, whose text is text.
func BuiltInPrompt(kind, text string) KindPrompt {
	return KindPrompt{Text: text, Where: "the " + kind + " prompt built into ng"}
}

// PromptPaths is where in the repo the agent cloned its kind's prompt may be, nearest first:
// the app whose tracker file defines its ticket's prefix, when that file is in the same repo, then the repo's root.
// An agent on a name has no repo, so it has none.
func (a Agent) PromptPaths(tracker TrackerFile) []string {
	if a.Checkout == (Checkout{}) {
		return nil
	}
	inRoot := repoKindsDir + "/" + a.Kind + "/" + PromptName
	if tracker.App == "" || !tracker.Repo.Is(a.Checkout.Repo) {
		return []string{inRoot}
	}
	return []string{tracker.App + inRoot, inRoot}
}

// PromptsFound is every prompt of a kind a start found for an agent.
type PromptsFound struct {
	// Repo is the repo the agent cloned, Paths where in it to look, nearest first, and Read the files read from them.
	Repo  Repo
	Paths []string
	Read  []RepoFile
	// Mac and BuiltIn are nil when this Mac, or ng, has no prompt of the kind.
	Mac     *KindPrompt
	BuiltIn *KindPrompt
}

// Nearest is the prompt the agent is handed: the first of Paths the repo holds, else this Mac's, else the one built into ng.
// It reports false when there is none.
func (f PromptsFound) Nearest() (KindPrompt, bool) {
	for _, path := range f.Paths {
		for _, file := range f.Read {
			if file.Path == path {
				return KindPrompt{Text: string(file.Data), Where: Printable(f.Repo.Name + "/" + path)}, true
			}
		}
	}
	for _, prompt := range []*KindPrompt{f.Mac, f.BuiltIn} {
		if prompt != nil {
			return *prompt, true
		}
	}
	return KindPrompt{}, false
}

// promptData is what a kind's prompt may name, in Go's template syntax, such as {{.Ticket.Title}}.
// Its fields are the placeholders the shipped prompt lists at its top, so a field renamed here breaks a user's prompt.
type promptData struct {
	// Ticket is nil for an agent started on a name.
	Ticket *promptTicket
}

type promptTicket struct {
	// ID is the ticket as the user typed it, such as api-42.
	ID    string
	Title string
	Body  string
	// Repo is the repo the agent cloned, named by its host and path.
	Repo    string
	Branch  string
	Closing string
}

// Prompt is the agent's kind's prompt with its placeholders filled: for an agent on a ticket, from the agent and what its tracker said of the ticket.
// The ticket's text is data and is never read as a placeholder. A prompt ng cannot fill is refused, naming where it came from.
// It panics when an agent on a ticket is given no ticket, since its prompt would quietly lack it.
func (a Agent) Prompt(prompt KindPrompt, ticket *TicketDetails) (string, *Diagnostic) {
	var data promptData
	if id, on := a.Ticket(); on {
		if ticket == nil {
			panic(fmt.Sprintf("ng: the prompt of %s was filled with no ticket", a.Named()))
		}
		data.Ticket = &promptTicket{
			ID:      id.String(),
			Title:   ticket.Title,
			Body:    ticket.Body,
			Repo:    a.Checkout.Repo.Name,
			Branch:  a.Checkout.Branch,
			Closing: ticket.Closing,
		}
	}
	filled, err := fill(a.Kind+"/"+PromptName, prompt.Text, data)
	if err != nil {
		return "", unusablePrompt(prompt.Where, err)
	}
	return filled, nil
}

func unusablePrompt(where string, err error) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot fill the placeholders of " + where,
		Detail:   Printable(err.Error()),
		Fix:      "use only " + placeholders() + ", each inside {{if .Ticket}} ... {{end}}",
	}
}

// placeholders lists every placeholder a prompt may name, read from what fills them so the list cannot fall behind.
func placeholders() string {
	ticket := reflect.TypeFor[promptTicket]()
	names := make([]string, 0, ticket.NumField())
	for field := range ticket.Fields() {
		names = append(names, "{{.Ticket."+field.Name+"}}")
	}
	return strings.Join(names, ", ")
}
