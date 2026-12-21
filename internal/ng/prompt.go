package ng

import "fmt"

// PromptName is the file in a kind's folder that holds its prompt.
const PromptName = "prompt.md"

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
// The ticket's text is data and is never read as a placeholder. A prompt ng cannot fill is refused, naming the file.
// It panics when an agent on a ticket is given no ticket, since its prompt would quietly lack it.
func (a Agent) Prompt(prompt string, ticket *TicketDetails) (string, *Diagnostic) {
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
	name := a.Kind + "/" + PromptName
	filled, err := fill(name, prompt, data)
	if err != nil {
		return "", unusablePrompt(name, err)
	}
	return filled, nil
}

func unusablePrompt(name string, err error) *Diagnostic {
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonUnusable,
		Summary:  "ng cannot fill the placeholders of " + name,
		Detail:   Printable(err.Error()),
		Fix:      "use only the placeholders listed at the top of the " + PromptName + " ng ships",
	}
}
